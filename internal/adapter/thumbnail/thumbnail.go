package thumbnail

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"math"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"

	"github.com/deepteams/webp"
	"github.com/ogas1024/markhub/internal/adapter/proxyhttp"
	"github.com/ogas1024/markhub/internal/domain"
	"golang.org/x/image/draw"
)

const (
	defaultMaxWidth          = 640
	defaultMaxHeight         = 640
	defaultQuality   float32 = 78
	defaultMaxBytes  int64   = 10 << 20 // 10 MiB download cap
	maxSourceDim             = 8192
	maxSourcePixels          = 40_000_000
	defaultUA                = "Mozilla/5.0 (compatible; MarkHub/0.1; +https://github.com/ogas1024/markhub)"
)

// Options configures the local WebP thumbnail service.
type Options struct {
	Dir              string
	HTTP             *proxyhttp.Client
	MaxWidth         int
	MaxHeight        int
	Quality          float32
	MaxDownloadBytes int64
}

// Service downloads remote cover images (with SSRF protection, optional proxy, and Bilibili Referer),
// transcodes and resizes them to compact pure-Go WebP files, and stores them under ./data/thumbnails/.
type Service struct {
	dir        string
	httpClient *proxyhttp.Client
	maxWidth   int
	maxHeight  int
	quality    float32
	maxBytes   int64
}

// New creates a thumbnail Service rooted at opts.Dir.
func New(opts Options) (*Service, error) {
	dir := strings.TrimSpace(opts.Dir)
	if dir == "" {
		return nil, errors.New("thumbnail directory is required")
	}
	absDir, err := filepath.Abs(dir)
	if err != nil {
		return nil, fmt.Errorf("resolve thumbnail directory: %w", err)
	}
	if err := os.MkdirAll(absDir, 0o750); err != nil {
		return nil, fmt.Errorf("create thumbnail directory: %w", err)
	}

	httpClient := opts.HTTP
	if httpClient == nil {
		httpClient = proxyhttp.New(proxyhttp.Options{})
	}
	maxW := opts.MaxWidth
	if maxW <= 0 {
		maxW = defaultMaxWidth
	}
	maxH := opts.MaxHeight
	if maxH <= 0 {
		maxH = defaultMaxHeight
	}
	quality := opts.Quality
	if quality <= 0 || quality > 100 {
		quality = defaultQuality
	}
	maxBytes := opts.MaxDownloadBytes
	if maxBytes <= 0 {
		maxBytes = defaultMaxBytes
	}

	return &Service{
		dir:        absDir,
		httpClient: httpClient,
		maxWidth:   maxW,
		maxHeight:  maxH,
		quality:    quality,
		maxBytes:   maxBytes,
	}, nil
}

// FetchAndStore downloads sourceURL, transcodes it to WebP, writes it atomically into the thumbnails
// directory, and returns the portable relative path (e.g. "a1/itm_01J....webp").
func (s *Service) FetchAndStore(ctx context.Context, itemID, sourceURL, platform string) (string, error) {
	if !isSafeItemID(itemID) {
		return "", fmt.Errorf("%w: invalid item id %q", domain.ErrPermanent, itemID)
	}
	parsed, err := url.Parse(strings.TrimSpace(sourceURL))
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" {
		return "", fmt.Errorf("%w: invalid thumbnail source URL %q", domain.ErrPermanent, sourceURL)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, parsed.String(), nil)
	if err != nil {
		return "", fmt.Errorf("%w: build thumbnail request: %w", domain.ErrPermanent, err)
	}
	req.Header.Set("User-Agent", defaultUA)
	req.Header.Set("Accept", "image/webp,image/jpeg,image/png,image/gif,*/*;q=0.8")

	biliHost := isBilibiliImageHost(parsed.Hostname())
	if biliHost || strings.EqualFold(platform, "bilibili") {
		req.Header.Set("Referer", "https://www.bilibili.com/")
	}

	// Bilibili CDNs work best directly inside mainland China (with proxy fallback);
	// overseas cover hosts prefer configured outbound proxy with direct fallback.
	preferProxy := !biliHost
	resp, err := s.httpClient.DoWithFallback(ctx, domain.ScopeThumbnail, req, preferProxy)
	if err != nil {
		if errors.Is(err, proxyhttp.ErrSSRFBlocked) || errors.Is(err, proxyhttp.ErrTooManyRedirects) {
			return "", fmt.Errorf("%w: %w", domain.ErrPermanent, err)
		}
		return "", fmt.Errorf("fetch thumbnail %s: %w", parsed.Host, err)
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode != http.StatusOK {
		if isPermanentHTTPStatus(resp.StatusCode) {
			return "", fmt.Errorf("%w: thumbnail fetch returned HTTP %d", domain.ErrPermanent, resp.StatusCode)
		}
		return "", fmt.Errorf("thumbnail fetch returned HTTP %d", resp.StatusCode)
	}

	raw, err := s.httpClient.ReadBodyLimited(resp.Body, s.maxBytes)
	if err != nil {
		if errors.Is(err, proxyhttp.ErrResponseTooLarge) {
			return "", fmt.Errorf("%w: %w", domain.ErrPermanent, err)
		}
		return "", fmt.Errorf("read thumbnail body: %w", err)
	}
	return s.SaveBytes(ctx, itemID, raw)
}

// SaveBytes decodes raw image bytes (JPEG/PNG/GIF/WebP), resizes within bounds,
// encodes to compact lossy WebP, and writes atomically to disk.
func (s *Service) SaveBytes(ctx context.Context, itemID string, raw []byte) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	if !isSafeItemID(itemID) {
		return "", fmt.Errorf("%w: invalid item id %q", domain.ErrPermanent, itemID)
	}
	if len(raw) == 0 {
		return "", fmt.Errorf("%w: empty thumbnail payload", domain.ErrPermanent)
	}

	cfg, _, err := image.DecodeConfig(bytes.NewReader(raw))
	if err != nil {
		return "", fmt.Errorf("%w: unsupported or corrupt image: %w", domain.ErrPermanent, err)
	}
	if cfg.Width <= 0 || cfg.Height <= 0 || cfg.Width > maxSourceDim || cfg.Height > maxSourceDim || int64(cfg.Width)*int64(cfg.Height) > maxSourcePixels {
		return "", fmt.Errorf("%w: image dimensions %dx%d exceed safety limits", domain.ErrPermanent, cfg.Width, cfg.Height)
	}

	img, _, err := image.Decode(bytes.NewReader(raw))
	if err != nil {
		return "", fmt.Errorf("%w: decode image: %w", domain.ErrPermanent, err)
	}
	resized := resizeToFit(img, s.maxWidth, s.maxHeight)

	var out bytes.Buffer
	encOpts := webp.DefaultOptions()
	encOpts.Quality = s.quality
	encOpts.Method = 4
	if err := webp.Encode(&out, resized, encOpts); err != nil {
		return "", fmt.Errorf("encode webp thumbnail: %w", err)
	}

	relPath := buildRelPath(itemID)
	absPath, err := s.resolveSafePath(relPath)
	if err != nil {
		return "", err
	}
	parentDir := filepath.Dir(absPath)
	if err := os.MkdirAll(parentDir, 0o750); err != nil {
		return "", fmt.Errorf("create thumbnail shard dir: %w", err)
	}

	tmp, err := os.CreateTemp(parentDir, ".thumb-*.tmp")
	if err != nil {
		return "", fmt.Errorf("create temp thumbnail file: %w", err)
	}
	tmpPath := tmp.Name()
	cleanupTmp := true
	defer func() {
		if cleanupTmp {
			_ = os.Remove(tmpPath)
		}
	}()

	if _, err := tmp.Write(out.Bytes()); err != nil {
		_ = tmp.Close()
		return "", fmt.Errorf("write temp thumbnail: %w", err)
	}
	if err := tmp.Chmod(0o640); err != nil {
		_ = tmp.Close()
		return "", fmt.Errorf("chmod temp thumbnail: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return "", fmt.Errorf("close temp thumbnail: %w", err)
	}
	if err := os.Rename(tmpPath, absPath); err != nil {
		return "", fmt.Errorf("commit thumbnail file: %w", err)
	}
	cleanupTmp = false
	return relPath, nil
}

// Read loads a cached WebP thumbnail from disk and computes a strong content ETag.
func (s *Service) Read(ctx context.Context, relPath string) (domain.ThumbnailData, error) {
	if err := ctx.Err(); err != nil {
		return domain.ThumbnailData{}, err
	}
	absPath, err := s.resolveSafePath(relPath)
	if err != nil {
		return domain.ThumbnailData{}, domain.ErrNotFound
	}
	info, err := os.Stat(absPath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return domain.ThumbnailData{}, domain.ErrNotFound
		}
		return domain.ThumbnailData{}, fmt.Errorf("stat thumbnail: %w", err)
	}
	if info.IsDir() {
		return domain.ThumbnailData{}, domain.ErrNotFound
	}
	data, err := os.ReadFile(absPath) //nolint:gosec // absPath is strictly validated to reside inside s.dir.
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return domain.ThumbnailData{}, domain.ErrNotFound
		}
		return domain.ThumbnailData{}, fmt.Errorf("read thumbnail: %w", err)
	}
	sum := sha256.Sum256(data)
	etag := `"` + hex.EncodeToString(sum[:16]) + `"`
	return domain.ThumbnailData{
		Data:        data,
		ContentType: "image/webp",
		ETag:        etag,
		ModTime:     info.ModTime().UTC(),
	}, nil
}

// Delete removes a cached thumbnail file if it exists.
func (s *Service) Delete(ctx context.Context, relPath string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if strings.TrimSpace(relPath) == "" {
		return nil
	}
	absPath, err := s.resolveSafePath(relPath)
	if err != nil {
		return fmt.Errorf("delete thumbnail: %w", err)
	}
	if err := os.Remove(absPath); err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("delete thumbnail: %w", err)
	}
	return nil
}

func (s *Service) resolveSafePath(relPath string) (string, error) {
	cleaned := filepath.Clean(filepath.FromSlash(strings.TrimSpace(relPath)))
	if cleaned == "" || cleaned == "." || filepath.IsAbs(cleaned) || strings.HasPrefix(cleaned, "..") {
		return "", errors.New("invalid relative thumbnail path")
	}
	joined := filepath.Join(s.dir, cleaned)
	rel, err := filepath.Rel(s.dir, joined)
	if err != nil || rel == "." || strings.HasPrefix(rel, "..") || filepath.IsAbs(rel) {
		return "", errors.New("thumbnail path escapes root directory")
	}
	return joined, nil
}

func buildRelPath(itemID string) string {
	sum := sha256.Sum256([]byte(itemID))
	shard := hex.EncodeToString(sum[:1])
	return shard + "/" + itemID + ".webp"
}

func resizeToFit(src image.Image, maxW, maxH int) image.Image {
	b := src.Bounds()
	w, h := b.Dx(), b.Dy()
	if w <= maxW && h <= maxH {
		return src
	}
	scaleW := float64(maxW) / float64(w)
	scaleH := float64(maxH) / float64(h)
	scale := math.Min(scaleW, scaleH)
	dstW := max(1, int(math.Round(float64(w)*scale)))
	dstH := max(1, int(math.Round(float64(h)*scale)))

	dst := image.NewNRGBA(image.Rect(0, 0, dstW, dstH))
	draw.BiLinear.Scale(dst, dst.Bounds(), src, b, draw.Over, nil)
	return dst
}

func isBilibiliImageHost(host string) bool {
	h := strings.ToLower(strings.TrimSuffix(strings.TrimSpace(host), "."))
	return h == "hdslb.com" ||
		strings.HasSuffix(h, ".hdslb.com") ||
		h == "bilibili.com" ||
		strings.HasSuffix(h, ".bilibili.com")
}

func isSafeItemID(id string) bool {
	if id == "" || len(id) > 128 {
		return false
	}
	for _, r := range id {
		isAlpha := (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z')
		isDigit := r >= '0' && r <= '9'
		if !isAlpha && !isDigit && r != '_' && r != '-' {
			return false
		}
	}
	return true
}

func isPermanentHTTPStatus(code int) bool {
	switch code {
	case http.StatusBadRequest,
		http.StatusUnauthorized,
		http.StatusForbidden,
		http.StatusNotFound,
		http.StatusMethodNotAllowed,
		http.StatusGone,
		http.StatusUnavailableForLegalReasons:
		return true
	default:
		return false
	}
}
