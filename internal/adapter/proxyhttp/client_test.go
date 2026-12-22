package proxyhttp_test

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/ogas1024/markhub/internal/adapter/proxyhttp"
	"github.com/ogas1024/markhub/internal/domain"
)

func TestSSRFBlockingMatrix(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	client := proxyhttp.New(proxyhttp.Options{
		LookupIP: func(_ context.Context, host string) ([]netip.Addr, error) {
			switch host {
			case "rebind-private.example":
				return []netip.Addr{netip.MustParseAddr("127.0.0.1")}, nil
			case "dual-homed.example":
				return []netip.Addr{netip.MustParseAddr("93.184.216.34"), netip.MustParseAddr("10.0.0.5")}, nil
			case "public.example":
				return []netip.Addr{netip.MustParseAddr("93.184.216.34")}, nil
			default:
				return nil, errors.New("unexpected lookup")
			}
		},
	})

	blockedURLs := []string{
		"http://127.0.0.1/secret",
		"http://127.12.34.56/secret",
		"http://[::1]/secret",
		"http://[::ffff:127.0.0.1]/secret",
		"http://localhost/secret",
		"http://app.localhost/secret",
		"http://printer.local/status",
		"http://service.internal/metrics",
		"http://metadata.google.internal/computeMetadata/v1/",
		"http://10.0.0.1/admin",
		"http://172.16.0.1/admin",
		"http://192.168.1.1/admin",
		"http://169.254.169.254/latest/meta-data/",
		"http://100.64.0.1/tailscale",
		"http://0.0.0.0/",
		"http://224.0.0.1/",
		"http://[fc00::1]/",
		"http://[fd12:3456::1]/",
		"http://[fe80::1]/",
		"http://2130706433/",
		"http://0x7f000001/",
		"http://0177.0.0.1/",
		"http://127.1/",
		"file:///etc/passwd",
		"ftp://example.com/file",
		"gopher://127.0.0.1:6379/_INFO",
		"http://rebind-private.example/",
		"http://dual-homed.example/",
	}

	for _, raw := range blockedURLs {
		for _, viaProxy := range []bool{false, true} {
			err := client.ValidateURL(ctx, raw, viaProxy)
			if !errors.Is(err, proxyhttp.ErrSSRFBlocked) {
				t.Errorf("ValidateURL(%q, viaProxy=%v): got %v, want ErrSSRFBlocked", raw, viaProxy, err)
			}
		}
	}

	if err := client.ValidateURL(ctx, "https://public.example/cover.jpg", false); err != nil {
		t.Fatalf("expected public.example to pass validation, got %v", err)
	}
}

func TestSSRFBlocksRedirectAndDNSRebindingAndEnforcesCaps(t *testing.T) {
	t.Parallel()

	ctx := context.Background()

	// Local test server simulating a public origin by mapping public.example -> 93.184.216.34
	// in LookupIP and dialing the httptest listener in DialContext.
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/ok":
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte("hello-public"))
		case "/big":
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write(bytes.Repeat([]byte("A"), 2048))
		case "/redir-ssrf":
			http.Redirect(w, r, "http://169.254.169.254/latest/meta-data/", http.StatusFound)
		case "/redir-loop":
			http.Redirect(w, r, "http://public.example/redir-loop", http.StatusFound)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	srvAddr := srv.Listener.Addr().String()
	baseDial := func(ctx context.Context, network, _ string) (net.Conn, error) {
		var d net.Dialer
		return d.DialContext(ctx, network, srvAddr)
	}

	client := proxyhttp.New(proxyhttp.Options{
		MaxRedirects: 2,
		LookupIP: func(_ context.Context, host string) ([]netip.Addr, error) {
			if host == "public.example" {
				return []netip.Addr{netip.MustParseAddr("93.184.216.34")}, nil
			}
			return nil, errors.New("unknown host")
		},
		DialContext: baseDial,
	})
	defer client.CloseIdleConnections()

	// 1. Allowed public fetch succeeds and honors ReadBodyLimited.
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, "http://public.example/ok", nil)
	resp, err := client.Do(ctx, domain.ScopeThumbnail, req)
	if err != nil {
		t.Fatalf("Do /ok: %v", err)
	}
	body, err := client.ReadBodyLimited(resp.Body, 1024)
	_ = resp.Body.Close()
	if err != nil || string(body) != "hello-public" {
		t.Fatalf("ReadBodyLimited /ok: body=%q err=%v", string(body), err)
	}

	// 2. Oversized body rejected by ReadBodyLimited.
	bigReq, _ := http.NewRequestWithContext(ctx, http.MethodGet, "http://public.example/big", nil)
	bigResp, err := client.Do(ctx, domain.ScopeThumbnail, bigReq)
	if err != nil {
		t.Fatalf("Do /big: %v", err)
	}
	_, err = client.ReadBodyLimited(bigResp.Body, 512)
	_ = bigResp.Body.Close()
	if !errors.Is(err, proxyhttp.ErrResponseTooLarge) {
		t.Fatalf("expected ErrResponseTooLarge, got %v", err)
	}

	// 3. Redirect to cloud metadata IP must be blocked by CheckRedirect SSRF check.
	redirReq, _ := http.NewRequestWithContext(ctx, http.MethodGet, "http://public.example/redir-ssrf", nil)
	if r, err := client.Do(ctx, domain.ScopeThumbnail, redirReq); err == nil {
		_ = r.Body.Close()
		t.Fatalf("expected SSRF block on redirect to 169.254.169.254")
	} else if !errors.Is(err, proxyhttp.ErrSSRFBlocked) {
		t.Fatalf("expected ErrSSRFBlocked on metadata redirect, got %v", err)
	}

	// 4. Redirect loop capped by MaxRedirects.
	loopReq, _ := http.NewRequestWithContext(ctx, http.MethodGet, "http://public.example/redir-loop", nil)
	if r, err := client.Do(ctx, domain.ScopeThumbnail, loopReq); err == nil {
		_ = r.Body.Close()
		t.Fatalf("expected ErrTooManyRedirects on redirect loop")
	} else if !errors.Is(err, proxyhttp.ErrTooManyRedirects) {
		t.Fatalf("expected ErrTooManyRedirects, got %v", err)
	}

	// 5. DNS rebinding defense: ValidateURL sees public IP, safeDialContext sees 127.0.0.1 -> blocked!
	var lookupCount atomic.Int32
	rebindClient := proxyhttp.New(proxyhttp.Options{
		LookupIP: func(_ context.Context, _ string) ([]netip.Addr, error) {
			if lookupCount.Add(1) == 1 {
				return []netip.Addr{netip.MustParseAddr("93.184.216.34")}, nil
			}
			return []netip.Addr{netip.MustParseAddr("127.0.0.1")}, nil
		},
		DialContext: baseDial,
	})
	defer rebindClient.CloseIdleConnections()

	rebindReq, _ := http.NewRequestWithContext(ctx, http.MethodGet, "http://rebind.example/ok", nil)
	if r, err := rebindClient.Do(ctx, domain.ScopeThumbnail, rebindReq); err == nil {
		_ = r.Body.Close()
		t.Fatalf("expected DNS rebinding attack to be blocked during dial")
	} else if !errors.Is(err, proxyhttp.ErrSSRFBlocked) {
		t.Fatalf("expected ErrSSRFBlocked on DNS rebind, got %v", err)
	}
}

func TestGlobalPerScopeHTTPAndSOCKS5ProxyRouting(t *testing.T) {
	t.Parallel()

	ctx := context.Background()

	// Mock HTTP proxy that returns which proxy handled the request.
	var defaultProxyHits, thumbProxyHits atomic.Int32
	defaultProxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		defaultProxyHits.Add(1)
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("via-default-proxy"))
	}))
	defer defaultProxy.Close()

	thumbProxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		thumbProxyHits.Add(1)
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("via-thumb-proxy"))
	}))
	defer thumbProxy.Close()

	directOrigin := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("via-direct"))
	}))
	defer directOrigin.Close()

	cfg := domain.ProxyConfig{
		DefaultURL: defaultProxy.URL,
		Scopes: map[string]string{
			string(domain.ScopeThumbnail): thumbProxy.URL,
			string(domain.ScopeGitHub):    "direct",
		},
		NoProxy: []string{"hdslb.com"},
	}

	client := proxyhttp.New(proxyhttp.Options{
		StaticConfig: &cfg,
		LookupIP: func(_ context.Context, _ string) ([]netip.Addr, error) {
			return []netip.Addr{netip.MustParseAddr("93.184.216.34")}, nil
		},
		DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
			var d net.Dialer
			// Proxy connects to local mock proxy servers directly; direct hits go to directOrigin.
			if addr == defaultProxy.Listener.Addr().String() || addr == thumbProxy.Listener.Addr().String() {
				return d.DialContext(ctx, network, addr)
			}
			return d.DialContext(ctx, network, directOrigin.Listener.Addr().String())
		},
	})
	defer client.CloseIdleConnections()

	doGet := func(scope domain.OutboundScope, rawURL string) string {
		t.Helper()
		req, _ := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
		resp, err := client.Do(ctx, scope, req)
		if err != nil {
			t.Fatalf("Do(%s, %s): %v", scope, rawURL, err)
		}
		defer func() { _ = resp.Body.Close() }()
		b, err := io.ReadAll(resp.Body)
		if err != nil {
			t.Fatalf("read body: %v", err)
		}
		return string(b)
	}

	// Default scope uses DefaultURL proxy.
	if got := doGet(domain.ScopeDefault, "http://example.com/a"); got != "via-default-proxy" {
		t.Fatalf("default scope got %q, want via-default-proxy", got)
	}
	// Thumbnail scope uses per-scope override proxy.
	if got := doGet(domain.ScopeThumbnail, "http://i.ytimg.com/cover.jpg"); got != "via-thumb-proxy" {
		t.Fatalf("thumbnail scope got %q, want via-thumb-proxy", got)
	}
	// GitHub scope explicitly configured as "direct".
	if got := doGet(domain.ScopeGitHub, "http://api.github.com/graphql"); got != "via-direct" {
		t.Fatalf("github direct override got %q, want via-direct", got)
	}
	// NoProxy suffix bypasses thumbnail proxy for Bilibili CDN.
	if got := doGet(domain.ScopeThumbnail, "http://i0.hdslb.com/bfs/archive/cover.jpg"); got != "via-direct" {
		t.Fatalf("no_proxy hdslb.com got %q, want via-direct", got)
	}
	if defaultProxyHits.Load() != 1 || thumbProxyHits.Load() != 1 {
		t.Fatalf("unexpected proxy hit counts: default=%d thumb=%d", defaultProxyHits.Load(), thumbProxyHits.Load())
	}

	// Test real SOCKS5 proxy tunneling (socks5://) using a minimal local SOCKS5 relay.
	socksAddr, stopSocks := startTestSOCKS5Proxy(t, directOrigin.Listener.Addr().String())
	defer stopSocks()

	socksCfg := domain.ProxyConfig{
		DefaultURL: "socks5://" + socksAddr,
	}
	socksClient := proxyhttp.New(proxyhttp.Options{
		StaticConfig: &socksCfg,
		LookupIP: func(_ context.Context, _ string) ([]netip.Addr, error) {
			return []netip.Addr{netip.MustParseAddr("93.184.216.34")}, nil
		},
	})
	defer socksClient.CloseIdleConnections()

	sReq, _ := http.NewRequestWithContext(ctx, http.MethodGet, "http://example.com/via-socks", nil)
	sResp, err := socksClient.Do(ctx, domain.ScopeDefault, sReq)
	if err != nil {
		t.Fatalf("SOCKS5 Do failed: %v", err)
	}
	sBody, _ := io.ReadAll(sResp.Body)
	_ = sResp.Body.Close()
	if string(sBody) != "via-direct" {
		t.Fatalf("SOCKS5 body got %q, want via-direct", string(sBody))
	}

	// Verify DoWithFallback falls back to direct when configured proxy is down.
	badProxyCfg := domain.ProxyConfig{
		DefaultURL: "http://127.0.0.1:1",
	}
	fallbackClient := proxyhttp.New(proxyhttp.Options{
		StaticConfig: &badProxyCfg,
		Timeout:      2 * time.Second,
		LookupIP: func(_ context.Context, _ string) ([]netip.Addr, error) {
			return []netip.Addr{netip.MustParseAddr("93.184.216.34")}, nil
		},
		DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
			var d net.Dialer
			if strings.HasSuffix(addr, ":1") {
				return nil, errors.New("proxy refused")
			}
			return d.DialContext(ctx, network, directOrigin.Listener.Addr().String())
		},
	})
	defer fallbackClient.CloseIdleConnections()

	fbReq, _ := http.NewRequestWithContext(ctx, http.MethodGet, "http://example.com/fallback", nil)
	fbResp, err := fallbackClient.DoWithFallback(ctx, domain.ScopeGitHub, fbReq, true)
	if err != nil {
		t.Fatalf("DoWithFallback failed: %v", err)
	}
	fbBody, _ := io.ReadAll(fbResp.Body)
	_ = fbResp.Body.Close()
	if string(fbBody) != "via-direct" {
		t.Fatalf("DoWithFallback body got %q, want via-direct", string(fbBody))
	}
}

// startTestSOCKS5Proxy spins up a minimal RFC 1928 no-auth SOCKS5 relay forwarding CONNECT to targetAddr.
func startTestSOCKS5Proxy(t *testing.T, targetAddr string) (string, func()) {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen socks5: %v", err)
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			go handleTestSOCKS5Conn(conn, targetAddr)
		}
	}()
	return ln.Addr().String(), func() {
		_ = ln.Close()
		<-done
	}
}

func handleTestSOCKS5Conn(c net.Conn, targetAddr string) {
	defer func() { _ = c.Close() }()
	// Greeting: VER(1) NMETHODS(1) METHODS(N)
	hdr := make([]byte, 2)
	if _, err := io.ReadFull(c, hdr); err != nil || hdr[0] != 5 {
		return
	}
	methods := make([]byte, hdr[1])
	if _, err := io.ReadFull(c, methods); err != nil {
		return
	}
	if _, err := c.Write([]byte{5, 0}); err != nil {
		return
	}
	// Request: VER(1) CMD(1) RSV(1) ATYP(1) DST.ADDR DST.PORT(2)
	req := make([]byte, 4)
	if _, err := io.ReadFull(c, req); err != nil || req[0] != 5 || req[1] != 1 {
		return
	}
	switch req[3] {
	case 1: // IPv4
		if _, err := io.ReadFull(c, make([]byte, 4)); err != nil {
			return
		}
	case 3: // Domain
		var l [1]byte
		if _, err := io.ReadFull(c, l[:]); err != nil {
			return
		}
		if _, err := io.ReadFull(c, make([]byte, l[0])); err != nil {
			return
		}
	case 4: // IPv6
		if _, err := io.ReadFull(c, make([]byte, 16)); err != nil {
			return
		}
	default:
		return
	}
	var portBuf [2]byte
	if _, err := io.ReadFull(c, portBuf[:]); err != nil {
		return
	}
	_ = binary.BigEndian.Uint16(portBuf[:])

	up, err := net.DialTimeout("tcp", targetAddr, 2*time.Second)
	if err != nil {
		return
	}
	defer func() { _ = up.Close() }()

	// Reply success with 0.0.0.0:0
	if _, err := c.Write([]byte{5, 0, 0, 1, 0, 0, 0, 0, 0, 0}); err != nil {
		return
	}
	go func() { _, _ = io.Copy(up, c) }()
	_, _ = io.Copy(c, up)
}
