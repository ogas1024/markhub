package thumbnail_test

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"testing"

	"github.com/deepteams/webp"
	"github.com/ogas1024/markhub/internal/adapter/proxyhttp"
	"github.com/ogas1024/markhub/internal/adapter/thumbnail"
	"github.com/ogas1024/markhub/internal/domain"
)

func makeSamplePNG(t *testing.T, w, h int) []byte {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			img.SetNRGBA(x, y, color.NRGBA{
				R: uint8((x * 255) / max(1, w)),
				G: uint8((y * 255) / max(1, h)),
				B: 160,
				A: 255,
			})
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatalf("encode png: %v", err)
	}
	return buf.Bytes()
}

func TestThumbnailFetchResizeWebPRefererSSRFAndETag(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	pngBytes := makeSamplePNG(t, 1280, 720)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/bili-cover.png":
			if r.Header.Get("Referer") != "https://www.bilibili.com/" {
				http.Error(w, "hotlink forbidden", http.StatusForbidden)
				return
			}
			w.Header().Set("Content-Type", "image/png")
			_, _ = w.Write(pngBytes)
		case "/not-found.png":
			http.NotFound(w, r)
		case "/retry-503.png":
			http.Error(w, "busy", http.StatusServiceUnavailable)
		case "/corrupt.png":
			w.Header().Set("Content-Type", "image/png")
			_, _ = w.Write([]byte("not an image"))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	httpClient := proxyhttp.New(proxyhttp.Options{
		LookupIP: func(_ context.Context, _ string) ([]netip.Addr, error) {
			return []netip.Addr{netip.MustParseAddr("93.184.216.34")}, nil
		},
		DialContext: func(ctx context.Context, network, _ string) (net.Conn, error) {
			var d net.Dialer
			return d.DialContext(ctx, network, srv.Listener.Addr().String())
		},
	})
	defer httpClient.CloseIdleConnections()

	svc, err := thumbnail.New(thumbnail.Options{
		Dir:       t.TempDir(),
		HTTP:      httpClient,
		MaxWidth:  640,
		MaxHeight: 640,
		Quality:   78,
	})
	if err != nil {
		t.Fatalf("thumbnail.New: %v", err)
	}

	// 1. Bilibili CDN host gets Referer automatically, image resized 1280x720 -> 640x360 and encoded as valid WebP.
	relPath, err := svc.FetchAndStore(ctx, "itm_01JTESTBILI001", "http://i0.hdslb.com/bili-cover.png", "bilibili")
	if err != nil {
		t.Fatalf("FetchAndStore bilibili cover: %v", err)
	}
	if relPath == "" {
		t.Fatalf("expected non-empty relative path")
	}

	td, err := svc.Read(ctx, relPath)
	if err != nil {
		t.Fatalf("Read thumbnail: %v", err)
	}
	if td.ContentType != "image/webp" || td.ETag == "" {
		t.Fatalf("unexpected thumbnail metadata: type=%q etag=%q", td.ContentType, td.ETag)
	}
	// Verify valid RIFF/WEBP container and resized dimensions!
	if len(td.Data) < 12 || string(td.Data[:4]) != "RIFF" || string(td.Data[8:12]) != "WEBP" {
		t.Fatalf("stored thumbnail is not a valid WebP file (len=%d)", len(td.Data))
	}
	decoded, err := webp.Decode(bytes.NewReader(td.Data))
	if err != nil {
		t.Fatalf("webp.Decode stored thumbnail: %v", err)
	}
	b := decoded.Bounds()
	if b.Dx() != 640 || b.Dy() != 360 {
		t.Fatalf("expected resized 640x360 WebP, got %dx%d", b.Dx(), b.Dy())
	}

	// 2. Path traversal attempts on Read must fail with ErrNotFound.
	for _, badPath := range []string{"../escape.webp", "/etc/passwd", "../../go.mod", ""} {
		if _, err := svc.Read(ctx, badPath); !errors.Is(err, domain.ErrNotFound) {
			t.Errorf("Read(%q): got %v, want ErrNotFound", badPath, err)
		}
	}

	// 3. Delete removes cached WebP cleanly.
	if err := svc.Delete(ctx, relPath); err != nil {
		t.Fatalf("Delete thumbnail: %v", err)
	}
	if _, err := svc.Read(ctx, relPath); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("expected ErrNotFound after Delete, got %v", err)
	}

	// 4. SSRF-blocked target URL fails permanently without retrying.
	if _, err := svc.FetchAndStore(ctx, "itm_01JSSRF", "http://127.0.0.1/secret.png", "web"); !errors.Is(err, domain.ErrPermanent) {
		t.Fatalf("expected permanent error for SSRF target, got %v", err)
	}

	// 5. HTTP 404 and corrupt payloads are permanent failures; HTTP 503 is retryable (NOT permanent).
	if _, err := svc.FetchAndStore(ctx, "itm_01J404", "http://cdn.example.com/not-found.png", "web"); !errors.Is(err, domain.ErrPermanent) {
		t.Fatalf("expected permanent error for 404, got %v", err)
	}
	if _, err := svc.FetchAndStore(ctx, "itm_01JCORRUPT", "http://cdn.example.com/corrupt.png", "web"); !errors.Is(err, domain.ErrPermanent) {
		t.Fatalf("expected permanent error for corrupt image, got %v", err)
	}
	if _, err := svc.FetchAndStore(ctx, "itm_01J503", "http://cdn.example.com/retry-503.png", "web"); err == nil || errors.Is(err, domain.ErrPermanent) {
		t.Fatalf("expected retryable non-permanent error for 503, got %v", err)
	}

	// 6. SaveBytes supports JPEG and WebP inputs cleanly and keeps small images unscaled.
	smallImg := image.NewNRGBA(image.Rect(0, 0, 200, 100))
	var jpgBuf bytes.Buffer
	if err := jpeg.Encode(&jpgBuf, smallImg, &jpeg.Options{Quality: 85}); err != nil {
		t.Fatalf("encode jpeg: %v", err)
	}
	jpgRel, err := svc.SaveBytes(ctx, "itm_01JJPEG", jpgBuf.Bytes())
	if err != nil {
		t.Fatalf("SaveBytes jpeg: %v", err)
	}
	jpgData, err := svc.Read(ctx, jpgRel)
	if err != nil {
		t.Fatalf("Read jpeg-converted webp: %v", err)
	}
	// Feed the generated WebP right back into SaveBytes to verify WebP decode -> encode roundtrip.
	webpRel, err := svc.SaveBytes(ctx, "itm_01JWEBP", jpgData.Data)
	if err != nil {
		t.Fatalf("SaveBytes webp roundtrip: %v", err)
	}
	webpData, err := svc.Read(ctx, webpRel)
	if err != nil {
		t.Fatalf("Read webp roundtrip: %v", err)
	}
	rtImg, err := webp.Decode(bytes.NewReader(webpData.Data))
	if err != nil || rtImg.Bounds().Dx() != 200 || rtImg.Bounds().Dy() != 100 {
		t.Fatalf("unexpected webp roundtrip image: err=%v bounds=%v", err, rtImg.Bounds())
	}
}
