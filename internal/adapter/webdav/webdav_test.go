package webdav_test

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/ogas1024/markhub/internal/adapter/proxyhttp"
	"github.com/ogas1024/markhub/internal/adapter/webdav"
	"github.com/ogas1024/markhub/internal/domain"
)

type mockDAVFile struct {
	data    []byte
	modTime time.Time
}

type mockWebDAVServer struct {
	mu       sync.Mutex
	user     string
	pass     string
	dirs     map[string]bool
	files    map[string]mockDAVFile
	mkcolLog []string
}

func newMockWebDAVServer(user, pass string) *mockWebDAVServer {
	return &mockWebDAVServer{
		user:  user,
		pass:  pass,
		dirs:  map[string]bool{"/dav": true},
		files: make(map[string]mockDAVFile),
	}
}

func (m *mockWebDAVServer) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	u, p, ok := r.BasicAuth()
	if !ok || u != m.user || p != m.pass {
		w.Header().Set("WWW-Authenticate", `Basic realm="Jianguoyun"`)
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}

	clean := path.Clean("/" + strings.TrimPrefix(r.URL.Path, "/"))
	m.mu.Lock()
	defer m.mu.Unlock()

	switch r.Method {
	case "MKCOL":
		m.mkcolLog = append(m.mkcolLog, clean)
		if m.dirs[clean] {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		parent := path.Dir(clean)
		if !m.dirs[parent] {
			w.WriteHeader(http.StatusConflict)
			return
		}
		m.dirs[clean] = true
		w.WriteHeader(http.StatusCreated)

	case http.MethodPut:
		parent := path.Dir(clean)
		if !m.dirs[parent] {
			w.WriteHeader(http.StatusConflict)
			return
		}
		body, err := io.ReadAll(r.Body)
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		m.files[clean] = mockDAVFile{
			data:    body,
			modTime: time.Now().UTC(),
		}
		w.WriteHeader(http.StatusCreated)

	case "PROPFIND":
		if !m.dirs[clean] {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		var sb strings.Builder
		sb.WriteString(`<?xml version="1.0" encoding="utf-8"?><d:multistatus xmlns:d="DAV:">`)
		fmt.Fprintf(&sb, `<d:response><d:href>%s/</d:href><d:propstat><d:prop><d:resourcetype><d:collection/></d:resourcetype></d:prop><d:status>HTTP/1.1 200 OK</d:status></d:propstat></d:response>`, clean)

		var keys []string
		for k := range m.files {
			if path.Dir(k) == clean {
				keys = append(keys, k)
			}
		}
		sort.Strings(keys)
		for _, k := range keys {
			f := m.files[k]
			fmt.Fprintf(&sb,
				`<d:response><d:href>%s</d:href><d:propstat><d:prop><d:getcontentlength>%d</d:getcontentlength><d:getlastmodified>%s</d:getlastmodified><d:resourcetype/></d:prop><d:status>HTTP/1.1 200 OK</d:status></d:propstat></d:response>`,
				k, len(f.data), f.modTime.UTC().Format(http.TimeFormat),
			)
		}
		sb.WriteString(`</d:multistatus>`)
		w.Header().Set("Content-Type", "application/xml; charset=utf-8")
		w.WriteHeader(http.StatusMultiStatus)
		_, _ = io.WriteString(w, sb.String())

	case http.MethodDelete:
		if _, exists := m.files[clean]; !exists {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		delete(m.files, clean)
		w.WriteHeader(http.StatusNoContent)

	default:
		w.WriteHeader(http.StatusMethodNotAllowed)
	}
}

func TestWebDAVClientLifecycleAndAuth(t *testing.T) {
	t.Parallel()

	dav := newMockWebDAVServer("alice@example.com", "app-secret-123")
	srv := httptest.NewServer(dav)
	defer srv.Close()

	hc := proxyhttp.New(proxyhttp.Options{AllowPrivateTargets: true})
	client := webdav.New(webdav.Options{HTTP: hc})

	cfg := domain.WebDAVConfig{
		URL:        srv.URL + "/dav/",
		Username:   "alice@example.com",
		Password:   "app-secret-123",
		RemotePath: "/MarkHub/backups",
	}
	ctx := context.Background()

	// 1. EnsureDir creates nested segments and is idempotent (405 treated as success).
	if err := client.EnsureDir(ctx, cfg); err != nil {
		t.Fatalf("EnsureDir first pass: %v", err)
	}
	if err := client.EnsureDir(ctx, cfg); err != nil {
		t.Fatalf("EnsureDir idempotent second pass: %v", err)
	}

	// 2. Upload two files and verify PROPFIND listing.
	tmp := t.TempDir()
	f1 := filepath.Join(tmp, "a.tar.gz")
	f2 := filepath.Join(tmp, "b.tar.gz")
	if err := os.WriteFile(f1, []byte("archive-one"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(f2, []byte("archive-two-longer"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := client.UploadFile(ctx, cfg, "markhub-backup-20261223-010000.tar.gz", f1); err != nil {
		t.Fatalf("UploadFile 1: %v", err)
	}
	if err := client.UploadFile(ctx, cfg, "markhub-backup-20261223-020000.tar.gz", f2); err != nil {
		t.Fatalf("UploadFile 2: %v", err)
	}

	files, err := client.List(ctx, cfg)
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if len(files) != 2 {
		t.Fatalf("List got %d files, want 2: %+v", len(files), files)
	}
	if files[0].Name != "markhub-backup-20261223-010000.tar.gz" || files[0].Size != int64(len("archive-one")) {
		t.Fatalf("unexpected file[0]: %+v", files[0])
	}

	// 3. Delete one file and verify 404 on second delete is idempotent.
	if err := client.Delete(ctx, cfg, "markhub-backup-20261223-010000.tar.gz"); err != nil {
		t.Fatalf("Delete: %v", err)
	}
	if err := client.Delete(ctx, cfg, "markhub-backup-20261223-010000.tar.gz"); err != nil {
		t.Fatalf("Delete idempotent 404: %v", err)
	}
	files, err = client.List(ctx, cfg)
	if err != nil || len(files) != 1 {
		t.Fatalf("List after delete: len=%d err=%v", len(files), err)
	}

	// 4. Bad credentials return permanent error (no infinite retries).
	badCfg := cfg
	badCfg.Password = "wrong-pass"
	_, err = client.List(ctx, badCfg)
	if !errors.Is(err, domain.ErrPermanent) {
		t.Fatalf("expected permanent error for 401 auth failure, got: %v", err)
	}

	// 5. SSRF protection blocks loopback target by default when AllowPrivateTargets=false.
	safeClient := webdav.New(webdav.Options{HTTP: proxyhttp.New(proxyhttp.Options{})})
	_, err = safeClient.List(ctx, cfg)
	if !errors.Is(err, domain.ErrPermanent) {
		t.Fatalf("expected permanent SSRF error for loopback WebDAV URL, got: %v", err)
	}
}
