package main

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/ogas1024/markhub/internal/urlnorm"
)

// shortLinkResolver resolves configured short-link hosts (e.g. b23.tv) by inspecting
// a single HTTP 3xx Location header without following arbitrary private-network redirects.
type shortLinkResolver struct {
	norm   *urlnorm.Normalizer
	client *http.Client
}

func newShortLinkResolver(norm *urlnorm.Normalizer) *shortLinkResolver {
	return &shortLinkResolver{
		norm: norm,
		client: &http.Client{
			Timeout: 5 * time.Second,
			CheckRedirect: func(_ *http.Request, _ []*http.Request) error {
				return http.ErrUseLastResponse
			},
		},
	}
}

func (r *shortLinkResolver) Resolve(ctx context.Context, rawURL string) (string, error) {
	if !r.norm.IsShortLinkHost(rawURL) {
		return rawURL, nil
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodHead, rawURL, nil)
	if err != nil {
		return "", fmt.Errorf("build short-link head request: %w", err)
	}
	resp, err := r.client.Do(req)
	if err != nil {
		return "", err
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode < 300 || resp.StatusCode >= 400 {
		return rawURL, nil
	}
	loc := strings.TrimSpace(resp.Header.Get("Location"))
	if loc == "" {
		return rawURL, nil
	}
	target, err := url.Parse(loc)
	if err != nil {
		return rawURL, nil
	}
	if !target.IsAbs() {
		base, err := url.Parse(rawURL)
		if err != nil {
			return rawURL, nil
		}
		target = base.ResolveReference(target)
	}
	scheme := strings.ToLower(target.Scheme)
	if scheme != "http" && scheme != "https" {
		return rawURL, nil
	}
	return target.String(), nil
}
