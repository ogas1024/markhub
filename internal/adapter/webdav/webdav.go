package webdav

import (
	"bytes"
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path"
	"strings"
	"time"

	"github.com/ogas1024/markhub/internal/adapter/proxyhttp"
	"github.com/ogas1024/markhub/internal/domain"
)

const (
	defaultTimeout      = 2 * time.Minute
	maxPropfindBodySize = 4 << 20 // 4 MiB XML response cap
	propfindRequestBody = `<?xml version="1.0" encoding="utf-8"?>` +
		`<d:propfind xmlns:d="DAV:"><d:prop>` +
		`<d:getcontentlength/><d:getlastmodified/><d:resourcetype/>` +
		`</d:prop></d:propfind>`
)

// Options configures the WebDAV adapter.
type Options struct {
	HTTP      *proxyhttp.Client
	UserAgent string
}

// Client implements RFC 4918 WebDAV operations (MKCOL, PUT, PROPFIND, DELETE)
// tailored for Jianguoyun and standard WebDAV servers over MarkHub's SSRF-safe proxyhttp client.
type Client struct {
	httpClient *proxyhttp.Client
	userAgent  string
}

// New creates a WebDAV adapter backed by proxyhttp.Client (ScopeWebDAV).
func New(opts Options) *Client {
	hc := opts.HTTP
	if hc == nil {
		hc = proxyhttp.New(proxyhttp.Options{Timeout: defaultTimeout})
	}
	ua := strings.TrimSpace(opts.UserAgent)
	if ua == "" {
		ua = "MarkHub-WebDAV/1.0"
	}
	return &Client{
		httpClient: hc,
		userAgent:  ua,
	}
}

// EnsureDir creates each nested directory segment of cfg.RemotePath under cfg.URL via MKCOL.
// Existing directories (HTTP 405 Method Not Allowed or 2xx) are treated as success.
func (c *Client) EnsureDir(ctx context.Context, cfg domain.WebDAVConfig) error {
	base, segments, err := parseWebDAVTarget(cfg)
	if err != nil {
		return err
	}
	if len(segments) == 0 {
		return nil
	}

	curPath := strings.TrimSuffix(base.Path, "/")
	for _, seg := range segments {
		curPath = curPath + "/" + url.PathEscape(seg)
		u := *base
		u.Path = curPath + "/"
		u.RawPath = ""

		req, err := http.NewRequestWithContext(ctx, "MKCOL", u.String(), nil)
		if err != nil {
			return fmt.Errorf("%w: build MKCOL request: %w", domain.ErrPermanent, err)
		}
		c.applyHeaders(req, cfg)

		resp, err := c.httpClient.Do(ctx, domain.ScopeWebDAV, req)
		if err != nil {
			return wrapTransportErr("webdav MKCOL", err)
		}
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
		_ = resp.Body.Close()

		switch resp.StatusCode {
		case http.StatusOK, http.StatusCreated, http.StatusNoContent, http.StatusMethodNotAllowed:
			// Created or already exists (RFC 4918 §9.3.1 returns 405 when collection exists).
		case http.StatusUnauthorized, http.StatusForbidden:
			return fmt.Errorf("%w: webdav authentication failed during MKCOL (%d)", domain.ErrPermanent, resp.StatusCode)
		case http.StatusMovedPermanently, http.StatusFound:
			// Some WebDAV servers redirect existing collections without trailing slash.
		default:
			if resp.StatusCode >= 400 && resp.StatusCode < 500 && resp.StatusCode != http.StatusTooManyRequests {
				return fmt.Errorf("%w: webdav MKCOL %s failed with status %d", domain.ErrPermanent, seg, resp.StatusCode)
			}
			return fmt.Errorf("webdav MKCOL %s failed with status %d", seg, resp.StatusCode)
		}
	}
	return nil
}

// UploadFile streams a local file at filePath to <cfg.URL>/<cfg.RemotePath>/<filename> via PUT.
func (c *Client) UploadFile(ctx context.Context, cfg domain.WebDAVConfig, filename, filePath string) error {
	targetURL, err := buildFileURL(cfg, filename)
	if err != nil {
		return err
	}
	f, err := os.Open(filePath) //nolint:gosec // filePath is created inside a MarkHub-controlled temp directory.
	if err != nil {
		return fmt.Errorf("open backup archive for upload: %w", err)
	}
	defer func() { _ = f.Close() }()

	fi, err := f.Stat()
	if err != nil {
		return fmt.Errorf("stat backup archive: %w", err)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPut, targetURL, f)
	if err != nil {
		return fmt.Errorf("%w: build PUT request: %w", domain.ErrPermanent, err)
	}
	req.ContentLength = fi.Size()
	req.GetBody = func() (io.ReadCloser, error) {
		return os.Open(filePath) //nolint:gosec // filePath is created inside a MarkHub-controlled temp directory.
	}
	c.applyHeaders(req, cfg)
	req.Header.Set("Content-Type", "application/gzip")

	resp, err := c.httpClient.Do(ctx, domain.ScopeWebDAV, req)
	if err != nil {
		return wrapTransportErr("webdav PUT", err)
	}
	defer func() { _ = resp.Body.Close() }()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))

	switch resp.StatusCode {
	case http.StatusOK, http.StatusCreated, http.StatusNoContent:
		return nil
	case http.StatusUnauthorized, http.StatusForbidden:
		return fmt.Errorf("%w: webdav authentication failed during PUT (%d)", domain.ErrPermanent, resp.StatusCode)
	default:
		if resp.StatusCode >= 400 && resp.StatusCode < 500 && resp.StatusCode != http.StatusTooManyRequests {
			return fmt.Errorf("%w: webdav PUT %s failed with status %d", domain.ErrPermanent, filename, resp.StatusCode)
		}
		return fmt.Errorf("webdav PUT %s failed with status %d", filename, resp.StatusCode)
	}
}

// List performs a Depth: 1 PROPFIND against the target backup directory and returns non-collection files.
func (c *Client) List(ctx context.Context, cfg domain.WebDAVConfig) ([]domain.WebDAVFile, error) {
	dirURL, err := buildDirURL(cfg)
	if err != nil {
		return nil, err
	}
	parsedDir, err := url.Parse(dirURL)
	if err != nil {
		return nil, fmt.Errorf("%w: invalid directory URL: %w", domain.ErrPermanent, err)
	}

	req, err := http.NewRequestWithContext(ctx, "PROPFIND", dirURL, strings.NewReader(propfindRequestBody))
	if err != nil {
		return nil, fmt.Errorf("%w: build PROPFIND request: %w", domain.ErrPermanent, err)
	}
	c.applyHeaders(req, cfg)
	req.Header.Set("Depth", "1")
	req.Header.Set("Content-Type", "application/xml; charset=utf-8")

	resp, err := c.httpClient.Do(ctx, domain.ScopeWebDAV, req)
	if err != nil {
		return nil, wrapTransportErr("webdav PROPFIND", err)
	}
	defer func() { _ = resp.Body.Close() }()

	body, err := proxyhttp.ReadBodyLimited(resp.Body, maxPropfindBodySize)
	if err != nil {
		return nil, fmt.Errorf("read webdav PROPFIND response: %w", err)
	}

	switch resp.StatusCode {
	case http.StatusMultiStatus, http.StatusOK:
	case http.StatusNotFound:
		return []domain.WebDAVFile{}, nil
	case http.StatusUnauthorized, http.StatusForbidden:
		return nil, fmt.Errorf("%w: webdav authentication failed during PROPFIND (%d)", domain.ErrPermanent, resp.StatusCode)
	default:
		if resp.StatusCode >= 400 && resp.StatusCode < 500 && resp.StatusCode != http.StatusTooManyRequests {
			return nil, fmt.Errorf("%w: webdav PROPFIND failed with status %d", domain.ErrPermanent, resp.StatusCode)
		}
		return nil, fmt.Errorf("webdav PROPFIND failed with status %d", resp.StatusCode)
	}

	return parsePropfindResponse(body, parsedDir.Path)
}

// Delete removes a single remote file from the configured backup directory.
// HTTP 404 Not Found is treated as already deleted.
func (c *Client) Delete(ctx context.Context, cfg domain.WebDAVConfig, filename string) error {
	targetURL, err := buildFileURL(cfg, filename)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodDelete, targetURL, nil)
	if err != nil {
		return fmt.Errorf("%w: build DELETE request: %w", domain.ErrPermanent, err)
	}
	c.applyHeaders(req, cfg)

	resp, err := c.httpClient.Do(ctx, domain.ScopeWebDAV, req)
	if err != nil {
		return wrapTransportErr("webdav DELETE", err)
	}
	defer func() { _ = resp.Body.Close() }()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))

	switch resp.StatusCode {
	case http.StatusOK, http.StatusAccepted, http.StatusNoContent, http.StatusNotFound:
		return nil
	case http.StatusUnauthorized, http.StatusForbidden:
		return fmt.Errorf("%w: webdav authentication failed during DELETE (%d)", domain.ErrPermanent, resp.StatusCode)
	default:
		if resp.StatusCode >= 400 && resp.StatusCode < 500 && resp.StatusCode != http.StatusTooManyRequests {
			return fmt.Errorf("%w: webdav DELETE %s failed with status %d", domain.ErrPermanent, filename, resp.StatusCode)
		}
		return fmt.Errorf("webdav DELETE %s failed with status %d", filename, resp.StatusCode)
	}
}

func (c *Client) applyHeaders(req *http.Request, cfg domain.WebDAVConfig) {
	req.Header.Set("User-Agent", c.userAgent)
	if cfg.Username != "" || cfg.Password != "" {
		req.SetBasicAuth(cfg.Username, cfg.Password)
	}
}

func wrapTransportErr(op string, err error) error {
	if errors.Is(err, proxyhttp.ErrSSRFBlocked) || errors.Is(err, proxyhttp.ErrInvalidProxy) {
		return fmt.Errorf("%w: %s: %w", domain.ErrPermanent, op, err)
	}
	return fmt.Errorf("%s: %w", op, err)
}

func parseWebDAVTarget(cfg domain.WebDAVConfig) (*url.URL, []string, error) {
	rawURL := strings.TrimSpace(cfg.URL)
	if rawURL == "" {
		return nil, nil, fmt.Errorf("%w: webdav url is required", domain.ErrPermanent)
	}
	u, err := url.Parse(rawURL)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return nil, nil, fmt.Errorf("%w: invalid webdav url %q", domain.ErrPermanent, rawURL)
	}
	u.User = nil
	u.RawQuery = ""
	u.Fragment = ""

	var segments []string
	for _, seg := range strings.Split(strings.TrimSpace(cfg.RemotePath), "/") {
		seg = strings.TrimSpace(seg)
		if seg == "" || seg == "." {
			continue
		}
		if seg == ".." {
			return nil, nil, fmt.Errorf("%w: webdav remote_path must not contain '..'", domain.ErrPermanent)
		}
		segments = append(segments, seg)
	}
	return u, segments, nil
}

func buildDirURL(cfg domain.WebDAVConfig) (string, error) {
	base, segments, err := parseWebDAVTarget(cfg)
	if err != nil {
		return "", err
	}
	cur := strings.TrimSuffix(base.Path, "/")
	for _, seg := range segments {
		cur = cur + "/" + url.PathEscape(seg)
	}
	u := *base
	u.Path = cur + "/"
	u.RawPath = ""
	return u.String(), nil
}

func buildFileURL(cfg domain.WebDAVConfig, filename string) (string, error) {
	cleanName := strings.TrimSpace(filename)
	if cleanName == "" || strings.Contains(cleanName, "/") || strings.Contains(cleanName, "\\") || cleanName == "." || cleanName == ".." {
		return "", fmt.Errorf("%w: invalid webdav filename %q", domain.ErrPermanent, filename)
	}
	dirURL, err := buildDirURL(cfg)
	if err != nil {
		return "", err
	}
	return dirURL + url.PathEscape(cleanName), nil
}

// XML structs without namespace prefixes match any DAV namespace prefix (d:, D:, or default xmlns="DAV:").
type multistatusXML struct {
	Responses []responseXML `xml:"response"`
}

type responseXML struct {
	Href      string        `xml:"href"`
	PropStats []propstatXML `xml:"propstat"`
}

type propstatXML struct {
	Status string  `xml:"status"`
	Prop   propXML `xml:"prop"`
}

type propXML struct {
	ContentLength int64           `xml:"getcontentlength"`
	LastModified  string          `xml:"getlastmodified"`
	ResourceType  resourceTypeXML `xml:"resourcetype"`
}

type resourceTypeXML struct {
	Collection *struct{} `xml:"collection"`
}

func parsePropfindResponse(body []byte, dirPath string) ([]domain.WebDAVFile, error) {
	if len(bytes.TrimSpace(body)) == 0 {
		return []domain.WebDAVFile{}, nil
	}
	var ms multistatusXML
	if err := xml.Unmarshal(body, &ms); err != nil {
		return nil, fmt.Errorf("decode webdav PROPFIND XML: %w", err)
	}

	normDir := strings.TrimSuffix(path.Clean("/"+strings.TrimSpace(dirPath)), "/")
	files := make([]domain.WebDAVFile, 0, len(ms.Responses))
	seen := make(map[string]struct{}, len(ms.Responses))

	for _, r := range ms.Responses {
		rawHref := strings.TrimSpace(r.Href)
		if rawHref == "" {
			continue
		}
		hrefPath := rawHref
		if parsed, err := url.Parse(rawHref); err == nil && parsed.Path != "" {
			hrefPath = parsed.Path
		}
		if unescaped, err := url.PathUnescape(hrefPath); err == nil {
			hrefPath = unescaped
		}
		isTrailingSlash := strings.HasSuffix(hrefPath, "/")
		normHref := strings.TrimSuffix(path.Clean("/"+hrefPath), "/")
		if normHref == normDir || isTrailingSlash {
			continue
		}

		isCollection := false
		var size int64
		var modTime time.Time
		for _, ps := range r.PropStats {
			if ps.Status != "" && !strings.Contains(ps.Status, " 200 ") && !strings.HasSuffix(ps.Status, " 200") {
				continue
			}
			if ps.Prop.ResourceType.Collection != nil {
				isCollection = true
			}
			if ps.Prop.ContentLength > 0 {
				size = ps.Prop.ContentLength
			}
			if lm := strings.TrimSpace(ps.Prop.LastModified); lm != "" {
				if t, err := parseWebDAVTime(lm); err == nil {
					modTime = t
				}
			}
		}
		if isCollection {
			continue
		}

		name := path.Base(normHref)
		if name == "" || name == "." || name == "/" {
			continue
		}
		if _, dup := seen[name]; dup {
			continue
		}
		seen[name] = struct{}{}
		files = append(files, domain.WebDAVFile{
			Name:    name,
			Size:    size,
			ModTime: modTime,
		})
	}
	return files, nil
}

func parseWebDAVTime(raw string) (time.Time, error) {
	for _, layout := range []string{
		http.TimeFormat,
		time.RFC1123Z,
		time.RFC1123,
		time.RFC3339,
		time.RFC850,
	} {
		if t, err := time.Parse(layout, raw); err == nil {
			return t.UTC(), nil
		}
	}
	return time.Time{}, fmt.Errorf("unrecognized webdav timestamp %q", raw)
}
