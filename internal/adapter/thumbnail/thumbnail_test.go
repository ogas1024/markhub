package thumbnail_test

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/deepteams/webp"
	"github.com/ogas1024/markhub/internal/adapter/proxyhttp"
	"github.com/ogas1024/markhub/internal/adapter/thumbnail"
	"github.com/ogas1024/markhub/internal/domain"
)

func makeSamplePNG(t *testing.T, w, h int) []byte {
	t.Helper()
	return makeSamplePNGColor(t, w, h, color.NRGBA{R: 40, G: 120, B: 200, A: 255})
}

func makeSamplePNGColor(t *testing.T, w, h int, base color.NRGBA) []byte {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			img.SetNRGBA(x, y, color.NRGBA{
				R: uint8((int(base.R) + (x*255)/max(1, w)) / 2),
				G: uint8((int(base.G) + (y*255)/max(1, h)) / 2),
				B: base.B,
				A: base.A,
			})
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatalf("encode png: %v", err)
	}
	return buf.Bytes()
}

func makeSampleWebP(t *testing.T, w, h int, lossless bool) []byte {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			img.SetNRGBA(x, y, color.NRGBA{
				R: uint8((x * 255) / max(1, w)),
				G: 140,
				B: uint8((y * 255) / max(1, h)),
				A: 255,
			})
		}
	}
	var buf bytes.Buffer
	opts := webp.DefaultOptions()
	opts.Lossless = lossless
	opts.Quality = 80
	if err := webp.Encode(&buf, img, opts); err != nil {
		t.Fatalf("encode webp: %v", err)
	}
	return buf.Bytes()
}

func makePNGICO(t *testing.T, sizes ...int) []byte {
	t.Helper()
	type entry struct {
		dim  int
		data []byte
	}
	entries := make([]entry, 0, len(sizes))
	for _, dim := range sizes {
		entries = append(entries, entry{dim: dim, data: makeSamplePNG(t, dim, dim)})
	}

	var buf bytes.Buffer
	// ICONDIR
	_ = binary.Write(&buf, binary.LittleEndian, uint16(0))
	_ = binary.Write(&buf, binary.LittleEndian, uint16(1))
	_ = binary.Write(&buf, binary.LittleEndian, uint16(len(entries)))

	offset := uint32(6 + len(entries)*16)
	for _, e := range entries {
		dimByte := byte(e.dim)
		if e.dim >= 256 {
			dimByte = 0
		}
		buf.WriteByte(dimByte)
		buf.WriteByte(dimByte)
		buf.WriteByte(0) // color count
		buf.WriteByte(0) // reserved
		_ = binary.Write(&buf, binary.LittleEndian, uint16(1))
		_ = binary.Write(&buf, binary.LittleEndian, uint16(32))
		_ = binary.Write(&buf, binary.LittleEndian, uint32(len(e.data)))
		_ = binary.Write(&buf, binary.LittleEndian, offset)
		offset += uint32(len(e.data))
	}
	for _, e := range entries {
		buf.Write(e.data)
	}
	return buf.Bytes()
}

func makeBMPICO(t *testing.T, w, h, bpp int) []byte {
	t.Helper()
	xorStride := ((w*bpp + 31) / 32) * 4
	andStride := ((w + 31) / 32) * 4
	xorBytes := make([]byte, xorStride*h)
	andBytes := make([]byte, andStride*h)

	for row := range h {
		for x := range w {
			switch bpp {
			case 32:
				off := row*xorStride + x*4
				xorBytes[off+0] = 220 // B
				xorBytes[off+1] = 120 // G
				xorBytes[off+2] = 40  // R
				xorBytes[off+3] = 255 // A
			case 24:
				off := row*xorStride + x*3
				xorBytes[off+0] = 50
				xorBytes[off+1] = 180
				xorBytes[off+2] = 240
			}
		}
	}
	// Mark top-left pixel transparent via AND mask for 24-bit test.
	andBytes[(h-1)*andStride] = 0x80

	var dib bytes.Buffer
	_ = binary.Write(&dib, binary.LittleEndian, uint32(40))
	_ = binary.Write(&dib, binary.LittleEndian, int32(w))
	_ = binary.Write(&dib, binary.LittleEndian, int32(h*2))
	_ = binary.Write(&dib, binary.LittleEndian, uint16(1))
	_ = binary.Write(&dib, binary.LittleEndian, uint16(bpp))
	_ = binary.Write(&dib, binary.LittleEndian, uint32(0)) // BI_RGB
	_ = binary.Write(&dib, binary.LittleEndian, uint32(len(xorBytes)+len(andBytes)))
	_ = binary.Write(&dib, binary.LittleEndian, int32(0))
	_ = binary.Write(&dib, binary.LittleEndian, int32(0))
	_ = binary.Write(&dib, binary.LittleEndian, uint32(0))
	_ = binary.Write(&dib, binary.LittleEndian, uint32(0))
	dib.Write(xorBytes)
	dib.Write(andBytes)

	var ico bytes.Buffer
	_ = binary.Write(&ico, binary.LittleEndian, uint16(0))
	_ = binary.Write(&ico, binary.LittleEndian, uint16(1))
	_ = binary.Write(&ico, binary.LittleEndian, uint16(1))
	ico.WriteByte(byte(w))
	ico.WriteByte(byte(h))
	ico.WriteByte(0)
	ico.WriteByte(0)
	_ = binary.Write(&ico, binary.LittleEndian, uint16(1))
	_ = binary.Write(&ico, binary.LittleEndian, uint16(bpp))
	_ = binary.Write(&ico, binary.LittleEndian, uint32(dib.Len()))
	_ = binary.Write(&ico, binary.LittleEndian, uint32(6+16))
	ico.Write(dib.Bytes())
	return ico.Bytes()
}

func newTestThumbClient(t *testing.T, srv *httptest.Server) *proxyhttp.Client {
	t.Helper()
	c := proxyhttp.New(proxyhttp.Options{
		LookupIP: func(_ context.Context, _ string) ([]netip.Addr, error) {
			return []netip.Addr{netip.MustParseAddr("93.184.216.34")}, nil
		},
		DialContext: func(ctx context.Context, network, _ string) (net.Conn, error) {
			var d net.Dialer
			return d.DialContext(ctx, network, srv.Listener.Addr().String())
		},
	})
	t.Cleanup(c.CloseIdleConnections)
	return c
}

func TestThumbnailFetchResizeWebPRefererSSRFAndETag(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	pngBytes := makeSamplePNG(t, 1280, 720)
	webpLossyBytes := makeSampleWebP(t, 960, 540, false)
	webpLosslessBytes := makeSampleWebP(t, 400, 225, true)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/bili-cover.png":
			if r.Header.Get("Referer") != "https://www.bilibili.com/" {
				http.Error(w, "hotlink forbidden", http.StatusForbidden)
				return
			}
			w.Header().Set("Content-Type", "image/png")
			_, _ = w.Write(pngBytes)
		case "/remote-lossy.webp":
			w.Header().Set("Content-Type", "image/webp")
			_, _ = w.Write(webpLossyBytes)
		case "/remote-lossless.webp":
			w.Header().Set("Content-Type", "image/webp")
			_, _ = w.Write(webpLosslessBytes)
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

	thumbDir := t.TempDir()
	svc, err := thumbnail.New(thumbnail.Options{
		Dir:       thumbDir,
		HTTP:      newTestThumbClient(t, srv),
		MaxWidth:  640,
		MaxHeight: 640,
		Quality:   78,
	})
	if err != nil {
		t.Fatalf("thumbnail.New: %v", err)
	}

	// 1. Bilibili CDN host gets Referer automatically, image resized 1280x720 -> 640x360 and encoded as valid WebP.
	stored, err := svc.FetchAndStore(ctx, "itm_01JTESTBILI001", "http://i0.hdslb.com/bili-cover.png", "bilibili")
	if err != nil {
		t.Fatalf("FetchAndStore bilibili cover: %v", err)
	}
	if stored.RelPath == "" || stored.Kind != domain.ThumbnailKindCover || stored.Width != 640 || stored.Height != 360 {
		t.Fatalf("unexpected stored thumbnail: %+v", stored)
	}

	td, err := svc.Read(ctx, stored.RelPath)
	if err != nil {
		t.Fatalf("Read thumbnail: %v", err)
	}
	if td.ContentType != "image/webp" || td.ETag == "" {
		t.Fatalf("unexpected thumbnail metadata: type=%q etag=%q", td.ContentType, td.ETag)
	}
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

	// 2. Remote WebP (lossy + lossless) covers decode cleanly and resize to local WebP.
	lossyStored, err := svc.FetchAndStore(ctx, "itm_01JWEBPLOSSY", "http://cdn.example.com/remote-lossy.webp", "web")
	if err != nil {
		t.Fatalf("FetchAndStore remote lossy webp: %v", err)
	}
	if lossyStored.Kind != domain.ThumbnailKindCover || lossyStored.Width != 640 || lossyStored.Height != 360 {
		t.Fatalf("unexpected lossy webp stored metadata: %+v", lossyStored)
	}
	losslessStored, err := svc.FetchAndStore(ctx, "itm_01JWEBPLOSSLESS", "http://cdn.example.com/remote-lossless.webp", "web")
	if err != nil {
		t.Fatalf("FetchAndStore remote lossless webp: %v", err)
	}
	if losslessStored.Kind != domain.ThumbnailKindCover || losslessStored.Width != 400 || losslessStored.Height != 225 {
		t.Fatalf("unexpected lossless webp stored metadata: %+v", losslessStored)
	}

	// 3. Atomic overwrite leaves deterministic single path with no stray temp files.
	firstRead, err := svc.Read(ctx, lossyStored.RelPath)
	if err != nil {
		t.Fatalf("Read before overwrite: %v", err)
	}
	overwritten, err := svc.SaveBytes(ctx, "itm_01JWEBPLOSSY", makeSamplePNGColor(t, 320, 180, color.NRGBA{R: 250, G: 30, B: 30, A: 255}))
	if err != nil {
		t.Fatalf("overwrite SaveBytes: %v", err)
	}
	if overwritten.RelPath != lossyStored.RelPath {
		t.Fatalf("expected deterministic path %q, got %q", lossyStored.RelPath, overwritten.RelPath)
	}
	secondRead, err := svc.Read(ctx, overwritten.RelPath)
	if err != nil {
		t.Fatalf("Read after overwrite: %v", err)
	}
	if secondRead.ETag == firstRead.ETag {
		t.Fatalf("expected updated ETag after atomic overwrite")
	}
	entries, err := os.ReadDir(filepath.Dir(filepath.Join(thumbDir, overwritten.RelPath)))
	if err != nil {
		t.Fatalf("ReadDir shard: %v", err)
	}
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), ".thumb-") {
			t.Fatalf("found leftover temp thumbnail file %q", e.Name())
		}
	}

	// 4. Path traversal attempts on Read must fail with ErrNotFound.
	for _, badPath := range []string{"../escape.webp", "/etc/passwd", "../../go.mod", ""} {
		if _, err := svc.Read(ctx, badPath); !errors.Is(err, domain.ErrNotFound) {
			t.Errorf("Read(%q): got %v, want ErrNotFound", badPath, err)
		}
	}

	// 5. Delete removes cached WebP cleanly.
	if err := svc.Delete(ctx, stored.RelPath); err != nil {
		t.Fatalf("Delete thumbnail: %v", err)
	}
	if _, err := svc.Read(ctx, stored.RelPath); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("expected ErrNotFound after Delete, got %v", err)
	}

	// 6. SSRF-blocked target URL fails permanently without retrying.
	if _, err := svc.FetchAndStore(ctx, "itm_01JSSRF", "http://127.0.0.1/secret.png", "web"); !errors.Is(err, domain.ErrPermanent) {
		t.Fatalf("expected permanent error for SSRF target, got %v", err)
	}

	// 7. HTTP 404 and corrupt payloads are permanent failures; HTTP 503 is retryable (NOT permanent).
	if _, err := svc.FetchAndStore(ctx, "itm_01J404", "http://cdn.example.com/not-found.png", "web"); !errors.Is(err, domain.ErrPermanent) {
		t.Fatalf("expected permanent error for 404, got %v", err)
	}
	if _, err := svc.FetchAndStore(ctx, "itm_01JCORRUPT", "http://cdn.example.com/corrupt.png", "web"); !errors.Is(err, domain.ErrPermanent) {
		t.Fatalf("expected permanent error for corrupt image, got %v", err)
	}
	if _, err := svc.FetchAndStore(ctx, "itm_01J503", "http://cdn.example.com/retry-503.png", "web"); err == nil || errors.Is(err, domain.ErrPermanent) {
		t.Fatalf("expected retryable non-permanent error for 503, got %v", err)
	}

	// 8. SaveBytes supports JPEG, WebP, PNG-ICO, and BMP-ICO inputs cleanly.
	smallImg := image.NewNRGBA(image.Rect(0, 0, 200, 100))
	var jpgBuf bytes.Buffer
	if err := jpeg.Encode(&jpgBuf, smallImg, &jpeg.Options{Quality: 85}); err != nil {
		t.Fatalf("encode jpeg: %v", err)
	}
	jpgStored, err := svc.SaveBytes(ctx, "itm_01JJPEG", jpgBuf.Bytes())
	if err != nil {
		t.Fatalf("SaveBytes jpeg: %v", err)
	}
	if jpgStored.Kind != domain.ThumbnailKindCover {
		t.Fatalf("expected 200x100 landscape JPEG to classify as cover, got %q", jpgStored.Kind)
	}
	jpgData, err := svc.Read(ctx, jpgStored.RelPath)
	if err != nil {
		t.Fatalf("Read jpeg-converted webp: %v", err)
	}
	// Feed the generated WebP right back into SaveBytes to verify WebP decode -> encode roundtrip.
	webpStored, err := svc.SaveBytes(ctx, "itm_01JWEBP", jpgData.Data)
	if err != nil {
		t.Fatalf("SaveBytes webp roundtrip: %v", err)
	}
	webpData, err := svc.Read(ctx, webpStored.RelPath)
	if err != nil {
		t.Fatalf("Read webp roundtrip: %v", err)
	}
	rtImg, err := webp.Decode(bytes.NewReader(webpData.Data))
	if err != nil || rtImg.Bounds().Dx() != 200 || rtImg.Bounds().Dy() != 100 {
		t.Fatalf("unexpected webp roundtrip image: err=%v bounds=%v", err, rtImg.Bounds())
	}

	// Multi-size PNG ICO selects the largest entry (64x64) and classifies as icon.
	icoPNG := makePNGICO(t, 16, 64, 32)
	icoStored, err := svc.SaveBytes(ctx, "itm_01JICOPNG", icoPNG)
	if err != nil {
		t.Fatalf("SaveBytes PNG ICO: %v", err)
	}
	if icoStored.Width != 64 || icoStored.Height != 64 || icoStored.Kind != domain.ThumbnailKindIcon {
		t.Fatalf("unexpected PNG ICO stored result: %+v", icoStored)
	}

	// 32-bit and 24-bit BMP-embedded ICO decode cleanly.
	for _, tc := range []struct {
		id  string
		bpp int
	}{
		{"itm_01JICOBMP32", 32},
		{"itm_01JICOBMP24", 24},
	} {
		bmpICO := makeBMPICO(t, 32, 32, tc.bpp)
		res, err := svc.SaveBytes(ctx, tc.id, bmpICO)
		if err != nil {
			t.Fatalf("SaveBytes %d-bit BMP ICO: %v", tc.bpp, err)
		}
		if res.Width != 32 || res.Height != 32 || res.Kind != domain.ThumbnailKindIcon {
			t.Fatalf("unexpected %d-bit BMP ICO stored result: %+v", tc.bpp, res)
		}
	}
}

func TestThumbnailProbeHeadPriorityFallbackSSRFAndBounds(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	wideOGWebP := makeSampleWebP(t, 1200, 630, false)
	twitterPNG := makeSamplePNG(t, 800, 420)
	appleIcon180 := makeSamplePNG(t, 180, 180)
	icon192 := makeSamplePNG(t, 192, 192)
	icon16 := makeSamplePNG(t, 16, 16)
	smallSquareOG := makeSamplePNG(t, 128, 128)
	faviconICO := makeBMPICO(t, 32, 32, 32)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/redirect-start":
			http.Redirect(w, r, "http://blog.example.com/posts/hello", http.StatusFound)
		case "/posts/hello":
			// > 128 KiB HTML body with comments, script noise, <base>, HTML entity &amp;, and relative og:image.
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			head := `<!doctype html><html><head>
				<!-- <meta property="og:image" content="/fake-comment.png"> -->
				<script>var x = '<meta property="og:image" content="/fake-script.png">';</script>
				<meta name="twitter:image" content="/twitter.png">
				<meta property="og:image" content="../media/og.webp?w=1200&amp;q=80">
				<link rel="apple-touch-icon" sizes="180x180" href="/apple-180.png">
			</head><body>` + strings.Repeat("a", 180*1024) + `</body></html>`
			_, _ = w.Write([]byte(head))
		case "/media/og.webp":
			if r.URL.Query().Get("q") != "80" {
				http.Error(w, "missing unescaped query", http.StatusBadRequest)
				return
			}
			w.Header().Set("Content-Type", "image/webp")
			_, _ = w.Write(wideOGWebP)

		case "/fallback-twitter":
			w.Header().Set("Content-Type", "text/html")
			_, _ = w.Write([]byte(`<html><head>
				<meta property="og:image" content="http://127.0.0.1/ssrf.png">
				<meta name="twitter:image" content="/twitter.png">
			</head></html>`))
		case "/twitter.png":
			w.Header().Set("Content-Type", "image/png")
			_, _ = w.Write(twitterPNG)

		case "/fallback-apple":
			w.Header().Set("Content-Type", "text/html")
			_, _ = w.Write([]byte(`<html><head>
				<meta property="og:image" content="/404.png">
				<link rel="apple-touch-icon" sizes="60x60" href="/icon-16.png">
				<link rel="apple-touch-icon" sizes="180x180" href="/apple-180.png">
			</head></html>`))
		case "/apple-180.png":
			w.Header().Set("Content-Type", "image/png")
			_, _ = w.Write(appleIcon180)

		case "/fallback-icon":
			w.Header().Set("Content-Type", "text/html")
			_, _ = w.Write([]byte(`<html><head>
				<link rel="icon" type="image/svg+xml" href="/logo.svg">
				<link rel="icon" sizes="16x16" href="/icon-16.png">
				<link rel="shortcut icon" sizes="192x192" href="/icon-192.png">
			</head></html>`))
		case "/icon-16.png":
			w.Header().Set("Content-Type", "image/png")
			_, _ = w.Write(icon16)
		case "/icon-192.png":
			w.Header().Set("Content-Type", "image/png")
			_, _ = w.Write(icon192)
		case "/logo.svg":
			w.Header().Set("Content-Type", "image/svg+xml")
			_, _ = w.Write([]byte(`<svg xmlns="http://www.w3.org/2000/svg"></svg>`))

		case "/fallback-favicon":
			w.Header().Set("Content-Type", "text/html")
			_, _ = w.Write([]byte(`<html><head><title>Plain page</title></head><body>Hi</body></html>`))
		case "/favicon.ico":
			w.Header().Set("Content-Type", "image/x-icon")
			_, _ = w.Write(faviconICO)

		case "/small-square-og":
			w.Header().Set("Content-Type", "text/html")
			_, _ = w.Write([]byte(`<html><head><meta property="og:image" content="/square-128.png"></head></html>`))
		case "/square-128.png":
			w.Header().Set("Content-Type", "image/png")
			_, _ = w.Write(smallSquareOG)

		case "/base-tag":
			w.Header().Set("Content-Type", "text/html")
			_, _ = w.Write([]byte(`<html><head>
				<base href="http://cdn.example.com/assets/">
				<meta property="og:image" content="twitter.png">
			</head></html>`))
		case "/assets/twitter.png":
			w.Header().Set("Content-Type", "image/png")
			_, _ = w.Write(twitterPNG)

		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	svc, err := thumbnail.New(thumbnail.Options{
		Dir:  t.TempDir(),
		HTTP: newTestThumbClient(t, srv),
	})
	if err != nil {
		t.Fatalf("thumbnail.New: %v", err)
	}

	// 1. Redirect + >128KiB HTML + comment/script ignored + HTML entity unescaping + relative URL -> og:image WebP cover.
	res1, err := svc.ProbeAndStore(ctx, "itm_01JPROBEOG", "http://example.com/redirect-start", "web")
	if err != nil {
		t.Fatalf("ProbeAndStore og:image: %v", err)
	}
	if res1.Source != "og:image" || res1.Kind != domain.ThumbnailKindCover || res1.Width != 640 {
		t.Fatalf("unexpected og:image result: %+v", res1)
	}

	// 2. SSRF-blocked og:image candidate is skipped cleanly and falls back to twitter:image.
	res2, err := svc.ProbeAndStore(ctx, "itm_01JPROBETW", "http://example.com/fallback-twitter", "web")
	if err != nil {
		t.Fatalf("ProbeAndStore twitter fallback: %v", err)
	}
	if res2.Source != "twitter:image" || res2.Kind != domain.ThumbnailKindCover {
		t.Fatalf("unexpected twitter:image result: %+v", res2)
	}

	// 3. 404 og:image falls back to highest-res apple-touch-icon (180x180) classified as icon.
	res3, err := svc.ProbeAndStore(ctx, "itm_01JPROBEAPPLE", "http://example.com/fallback-apple", "web")
	if err != nil {
		t.Fatalf("ProbeAndStore apple-touch-icon fallback: %v", err)
	}
	if res3.Source != "apple-touch-icon" || res3.Kind != domain.ThumbnailKindIcon || res3.Width != 180 || res3.Height != 180 {
		t.Fatalf("unexpected apple-touch-icon result: %+v", res3)
	}

	// 4. Skips SVG icon and picks high-res 192x192 <link rel="icon"> over 16x16, classified as icon.
	res4, err := svc.ProbeAndStore(ctx, "itm_01JPROBEICON", "http://example.com/fallback-icon", "web")
	if err != nil {
		t.Fatalf("ProbeAndStore icon fallback: %v", err)
	}
	if res4.Source != "icon" || res4.Kind != domain.ThumbnailKindIcon || res4.Width != 192 || res4.Height != 192 {
		t.Fatalf("unexpected icon result: %+v", res4)
	}

	// 5. Plain page without meta/link tags falls back to /favicon.ico (BMP-embedded ICO), classified as icon.
	res5, err := svc.ProbeAndStore(ctx, "itm_01JPROBEFAV", "http://example.com/fallback-favicon", "web")
	if err != nil {
		t.Fatalf("ProbeAndStore favicon fallback: %v", err)
	}
	if res5.Source != "favicon" || res5.Kind != domain.ThumbnailKindIcon || res5.Width != 32 || res5.Height != 32 {
		t.Fatalf("unexpected favicon result: %+v", res5)
	}

	// 6. Small square 128x128 og:image is classified as icon so it won't stretch blurry across 16:9 frames.
	res6, err := svc.ProbeAndStore(ctx, "itm_01JPROBESQOG", "http://example.com/small-square-og", "web")
	if err != nil {
		t.Fatalf("ProbeAndStore small square og: %v", err)
	}
	if res6.Source != "og:image" || res6.Kind != domain.ThumbnailKindIcon || res6.Width != 128 || res6.Height != 128 {
		t.Fatalf("unexpected small square og result: %+v", res6)
	}

	// 7. <base href> resolves relative og:image accurately.
	res7, err := svc.ProbeAndStore(ctx, "itm_01JPROBEBASE", "http://example.com/base-tag", "web")
	if err != nil {
		t.Fatalf("ProbeAndStore base tag: %v", err)
	}
	if res7.Source != "og:image" || res7.Kind != domain.ThumbnailKindCover {
		t.Fatalf("unexpected base tag result: %+v", res7)
	}

	// 8. SSRF-blocked page URL fails immediately with ErrPermanent.
	if _, err := svc.ProbeAndStore(ctx, "itm_01JPROBESSRF", "http://127.0.0.1/admin", "web"); !errors.Is(err, domain.ErrPermanent) {
		t.Fatalf("expected permanent error for SSRF page URL, got %v", err)
	}
}

func TestProbeTitleExtractionProxySSRFAndDegradation(t *testing.T) {
	t.Parallel()

	ctx := context.Background()

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/og-priority":
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			// UTF-8 BOM + comment + script fake title + og:title + twitter:title + <title> + >128KiB body.
			body := "\xEF\xBB\xBF<!doctype html><html><head>" +
				"<!-- <meta property=\"og:title\" content=\"Comment Title\"> -->" +
				"<script>var t = '<title>Script Title</title>';</script>" +
				"<title>Fallback &amp; Plain Title</title>" +
				"<meta name=\"twitter:title\" content=\"Twitter Title\">" +
				"<meta property=\"og:title\" content=\"  MarkHub &amp; Go\n\t  书签管理  \">" +
				"</head><body>" + strings.Repeat("x", 180*1024) + "</body></html>"
			_, _ = w.Write([]byte(body))

		case "/twitter-fallback":
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			_, _ = w.Write([]byte(`<html><head>
				<meta name="twitter:title" content="Twitter&#39;s &quot;Clean&quot; Title">
				<title>Plain Title</title>
			</head></html>`))

		case "/title-only":
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			_, _ = w.Write([]byte(`<html><head>
				<title>
					Line 1 &amp;   Line 2
				</title>
			</head><body><title>Body Title Ignored</title></body></html>`))

		case "/latin1":
			w.Header().Set("Content-Type", "text/html; charset=iso-8859-1")
			// "Caf\xe9 & Resum\xe9" in ISO-8859-1.
			raw := append([]byte("<html><head><title>Caf"), 0xe9)
			raw = append(raw, []byte(" &amp; Resum")...)
			raw = append(raw, 0xe9)
			raw = append(raw, []byte("</title></head></html>")...)
			_, _ = w.Write(raw)

		case "/cloudflare-403":
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.WriteHeader(http.StatusForbidden)
			_, _ = w.Write([]byte(`<html><head><title>Just a moment...</title></head></html>`))

		case "/server-500":
			w.WriteHeader(http.StatusInternalServerError)
			_, _ = w.Write([]byte("internal error"))

		case "/pdf":
			w.Header().Set("Content-Type", "application/pdf")
			_, _ = w.Write([]byte("%PDF-1.4"))

		case "/no-title":
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			_, _ = w.Write([]byte(`<html><head><meta charset="utf-8"></head><body>hello</body></html>`))

		case "/slow":
			select {
			case <-time.After(2 * time.Second):
				w.Header().Set("Content-Type", "text/html")
				_, _ = w.Write([]byte(`<html><head><title>Slow</title></head></html>`))
			case <-r.Context().Done():
			}

		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	svc, err := thumbnail.New(thumbnail.Options{
		Dir:  t.TempDir(),
		HTTP: newTestThumbClient(t, srv),
	})
	if err != nil {
		t.Fatalf("thumbnail.New: %v", err)
	}

	// 1. og:title wins over twitter:title and <title>; strips BOM, unescapes entities, normalizes whitespace, bounds body.
	got1, err := svc.ProbeTitle(ctx, "http://example.com/og-priority")
	if err != nil {
		t.Fatalf("ProbeTitle og-priority: %v", err)
	}
	if got1.Title != "MarkHub & Go 书签管理" || got1.Source != "og:title" {
		t.Fatalf("unexpected og-priority result: %+v", got1)
	}

	// 2. twitter:title wins over <title>.
	got2, err := svc.ProbeTitle(ctx, "http://example.com/twitter-fallback")
	if err != nil {
		t.Fatalf("ProbeTitle twitter-fallback: %v", err)
	}
	if got2.Title != `Twitter's "Clean" Title` || got2.Source != "twitter:title" {
		t.Fatalf("unexpected twitter-fallback result: %+v", got2)
	}

	// 3. <title> fallback with whitespace normalization.
	got3, err := svc.ProbeTitle(ctx, "http://example.com/title-only")
	if err != nil {
		t.Fatalf("ProbeTitle title-only: %v", err)
	}
	if got3.Title != "Line 1 & Line 2" || got3.Source != "title" {
		t.Fatalf("unexpected title-only result: %+v", got3)
	}

	// 4. ISO-8859-1 charset decoding produces valid UTF-8.
	got4, err := svc.ProbeTitle(ctx, "http://example.com/latin1")
	if err != nil {
		t.Fatalf("ProbeTitle latin1: %v", err)
	}
	if got4.Title != "Café & Resumé" || got4.Source != "title" {
		t.Fatalf("unexpected latin1 result: %+v", got4)
	}

	// 5. Cloudflare 403 / 404 / PDF / no-title fail permanently (graceful degradation).
	for _, path := range []string{"/cloudflare-403", "/missing-404", "/pdf", "/no-title"} {
		if _, err := svc.ProbeTitle(ctx, "http://example.com"+path); !errors.Is(err, domain.ErrPermanent) {
			t.Fatalf("ProbeTitle %s: got %v, want ErrPermanent", path, err)
		}
	}

	// 6. 500 error is retryable (not ErrPermanent).
	if _, err := svc.ProbeTitle(ctx, "http://example.com/server-500"); err == nil || errors.Is(err, domain.ErrPermanent) {
		t.Fatalf("ProbeTitle /server-500: got %v, want retryable error", err)
	}

	// 7. Short context timeout cancels cleanly.
	shortCtx, cancel := context.WithTimeout(ctx, 80*time.Millisecond)
	defer cancel()
	if _, err := svc.ProbeTitle(shortCtx, "http://example.com/slow"); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("ProbeTitle /slow: got %v, want DeadlineExceeded", err)
	}

	// 8. SSRF / private IP is blocked permanently.
	if _, err := svc.ProbeTitle(ctx, "http://127.0.0.1/secret"); !errors.Is(err, domain.ErrPermanent) {
		t.Fatalf("ProbeTitle SSRF: got %v, want ErrPermanent", err)
	}

	// 9. Outbound proxy routing works when configured for thumbnail scope.
	var proxyHits atomic.Int32
	proxySrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		proxyHits.Add(1)
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write([]byte(`<html><head><title>Via Outbound Proxy</title></head></html>`))
	}))
	defer proxySrv.Close()

	proxyClient := proxyhttp.New(proxyhttp.Options{
		StaticConfig: &domain.ProxyConfig{
			DefaultURL: proxySrv.URL,
		},
		LookupIP: func(_ context.Context, _ string) ([]netip.Addr, error) {
			return []netip.Addr{netip.MustParseAddr("93.184.216.34")}, nil
		},
	})
	t.Cleanup(proxyClient.CloseIdleConnections)

	proxySvc, err := thumbnail.New(thumbnail.Options{
		Dir:  t.TempDir(),
		HTTP: proxyClient,
	})
	if err != nil {
		t.Fatalf("thumbnail.New (proxy): %v", err)
	}
	gotProxy, err := proxySvc.ProbeTitle(ctx, "http://example.com/proxied")
	if err != nil {
		t.Fatalf("ProbeTitle via proxy: %v", err)
	}
	if gotProxy.Title != "Via Outbound Proxy" || proxyHits.Load() == 0 {
		t.Fatalf("expected proxied title, got %+v (proxyHits=%d)", gotProxy, proxyHits.Load())
	}
}
