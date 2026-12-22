package proxyhttp

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/ogas1024/markhub/internal/domain"
)

const (
	defaultTimeout      = 20 * time.Second
	defaultDialTimeout  = 10 * time.Second
	defaultMaxRedirects = 5
	defaultMaxBodyBytes = 10 << 20 // 10 MiB
)

var (
	ErrSSRFBlocked      = errors.New("outbound request blocked by SSRF policy")
	ErrTooManyRedirects = errors.New("too many redirects")
	ErrResponseTooLarge = errors.New("response body exceeds maximum allowed size")
	ErrInvalidProxy     = errors.New("invalid outbound proxy configuration")
)

var blockedPrefixes = mustParsePrefixes(
	// IPv4 special-purpose ranges (RFC 6890 / RFC 6598)
	"0.0.0.0/8",       // "This network"
	"10.0.0.0/8",      // Private RFC 1918
	"100.64.0.0/10",   // Shared / CGNAT / Tailscale RFC 6598
	"127.0.0.0/8",     // Loopback
	"169.254.0.0/16",  // Link-local & cloud metadata (169.254.169.254)
	"172.16.0.0/12",   // Private RFC 1918
	"192.0.0.0/24",    // IETF protocol assignments
	"192.0.2.0/24",    // TEST-NET-1
	"192.168.0.0/16",  // Private RFC 1918
	"198.18.0.0/15",   // Benchmarking
	"198.51.100.0/24", // TEST-NET-2
	"203.0.113.0/24",  // TEST-NET-3
	"224.0.0.0/4",     // Multicast
	"240.0.0.0/4",     // Reserved & broadcast 255.255.255.255
	// IPv6 special-purpose ranges
	"::/128",         // Unspecified
	"::1/128",        // Loopback
	"64:ff9b::/96",   // IPv4-IPv6 NAT64 well-known prefix
	"64:ff9b:1::/48", // NAT64 local-use
	"100::/64",       // Discard-only
	"2001::/23",      // IETF protocol assignments (includes Teredo 2001::/32)
	"2001:db8::/32",  // Documentation
	"2002::/16",      // 6to4
	"fc00::/7",       // Unique local addresses (ULA)
	"fe80::/10",      // Link-local
	"ff00::/8",       // Multicast
)

// ConfigProvider dynamically supplies the active ProxyConfig (e.g., from SQLite app_settings).
type ConfigProvider func(ctx context.Context) (domain.ProxyConfig, error)

// Options configures a Client instance.
type Options struct {
	ConfigProvider      ConfigProvider
	StaticConfig        *domain.ProxyConfig
	Timeout             time.Duration
	DialTimeout         time.Duration
	MaxRedirects        int
	DefaultMaxBodyBytes int64
	LookupIP            func(ctx context.Context, host string) ([]netip.Addr, error)
	DialContext         func(ctx context.Context, network, addr string) (net.Conn, error)
	AllowPrivateTargets bool // Test-only opt-in; never enable in production.
}

// Client is MarkHub's unified outbound HTTP adapter supporting global/per-scope
// HTTP & SOCKS5 proxies, SSRF protection (including DNS-rebinding pinning and redirect checks),
// redirect caps, and bounded response reading.
type Client struct {
	cfgProvider         ConfigProvider
	staticCfg           *domain.ProxyConfig
	timeout             time.Duration
	dialTimeout         time.Duration
	maxRedirects        int
	defaultMaxBodyBytes int64
	lookupIP            func(ctx context.Context, host string) ([]netip.Addr, error)
	dialContext         func(ctx context.Context, network, addr string) (net.Conn, error)
	allowPrivateTargets bool

	mu         sync.RWMutex
	directTr   *http.Transport
	proxyTrMap map[string]*http.Transport
}

// New creates a configured outbound HTTP client with SSRF protection enabled by default.
func New(opts Options) *Client {
	timeout := opts.Timeout
	if timeout <= 0 {
		timeout = defaultTimeout
	}
	dialTimeout := opts.DialTimeout
	if dialTimeout <= 0 {
		dialTimeout = defaultDialTimeout
	}
	maxRedirects := opts.MaxRedirects
	if maxRedirects <= 0 {
		maxRedirects = defaultMaxRedirects
	}
	maxBody := opts.DefaultMaxBodyBytes
	if maxBody <= 0 {
		maxBody = defaultMaxBodyBytes
	}
	lookupIP := opts.LookupIP
	if lookupIP == nil {
		lookupIP = func(ctx context.Context, host string) ([]netip.Addr, error) {
			return net.DefaultResolver.LookupNetIP(ctx, "ip", host)
		}
	}
	dialFn := opts.DialContext
	if dialFn == nil {
		d := &net.Dialer{
			Timeout:   dialTimeout,
			KeepAlive: 30 * time.Second,
		}
		dialFn = d.DialContext
	}
	c := &Client{
		cfgProvider:         opts.ConfigProvider,
		staticCfg:           opts.StaticConfig,
		timeout:             timeout,
		dialTimeout:         dialTimeout,
		maxRedirects:        maxRedirects,
		defaultMaxBodyBytes: maxBody,
		lookupIP:            lookupIP,
		dialContext:         dialFn,
		allowPrivateTargets: opts.AllowPrivateTargets,
		proxyTrMap:          make(map[string]*http.Transport),
	}
	c.directTr = c.newDirectTransport()
	return c
}

// CloseIdleConnections releases idle sockets across direct and proxy transports.
func (c *Client) CloseIdleConnections() {
	c.mu.RLock()
	defer c.mu.RUnlock()
	if c.directTr != nil {
		c.directTr.CloseIdleConnections()
	}
	for _, tr := range c.proxyTrMap {
		tr.CloseIdleConnections()
	}
}

// Do executes req using the proxy configured for scope, enforcing SSRF validation
// on the initial URL and every redirect hop up to MaxRedirects.
func (c *Client) Do(ctx context.Context, scope domain.OutboundScope, req *http.Request) (*http.Response, error) {
	return c.do(ctx, scope, req, false, false)
}

// DoNoRedirect executes req without following HTTP 3xx redirects (e.g. for b23.tv short-link inspection).
func (c *Client) DoNoRedirect(ctx context.Context, scope domain.OutboundScope, req *http.Request) (*http.Response, error) {
	return c.do(ctx, scope, req, true, false)
}

// DoWithFallback attempts req via proxy (or direct first when preferProxy is false) and
// falls back to the alternate route if a proxy is configured and the primary transport fails.
// SSRF policy errors are never bypassed by fallback.
func (c *Client) DoWithFallback(ctx context.Context, scope domain.OutboundScope, req *http.Request, preferProxy bool) (*http.Response, error) {
	if req == nil || req.URL == nil {
		return nil, fmt.Errorf("%w: request URL is required", ErrSSRFBlocked)
	}
	proxyURL, err := c.ResolveProxyURL(ctx, scope, req.URL.Hostname())
	if err != nil {
		return nil, err
	}
	if proxyURL == nil {
		return c.do(ctx, scope, req, false, true)
	}
	canRetry := req.Body == nil || req.GetBody != nil
	if preferProxy {
		resp, err := c.do(ctx, scope, req, false, false)
		if err == nil || errors.Is(err, ErrSSRFBlocked) || errors.Is(err, ErrTooManyRedirects) || !canRetry || ctx.Err() != nil {
			return resp, err
		}
		retryReq, cloneErr := cloneRequestForRetry(ctx, req)
		if cloneErr != nil {
			return nil, err
		}
		return c.do(ctx, scope, retryReq, false, true)
	}

	resp, err := c.do(ctx, scope, req, false, true)
	if err == nil || errors.Is(err, ErrSSRFBlocked) || errors.Is(err, ErrTooManyRedirects) || !canRetry || ctx.Err() != nil {
		return resp, err
	}
	retryReq, cloneErr := cloneRequestForRetry(ctx, req)
	if cloneErr != nil {
		return nil, err
	}
	return c.do(ctx, scope, retryReq, false, false)
}

// HTTPClient constructs a standard *http.Client bound to scope's proxy/SSRF policy.
func (c *Client) HTTPClient(ctx context.Context, scope domain.OutboundScope, targetHost string) (*http.Client, error) {
	proxyURL, err := c.ResolveProxyURL(ctx, scope, targetHost)
	if err != nil {
		return nil, err
	}
	return c.buildHTTPClient(proxyURL, false)
}

// ReadBodyLimited reads up to maxBytes from r, returning ErrResponseTooLarge if the body exceeds the cap.
func (c *Client) ReadBodyLimited(r io.Reader, maxBytes int64) ([]byte, error) {
	if maxBytes <= 0 {
		maxBytes = c.defaultMaxBodyBytes
	}
	return ReadBodyLimited(r, maxBytes)
}

// ReadBodyLimited reads up to maxBytes from r, returning ErrResponseTooLarge if r yields more than maxBytes.
func ReadBodyLimited(r io.Reader, maxBytes int64) ([]byte, error) {
	if maxBytes <= 0 {
		maxBytes = defaultMaxBodyBytes
	}
	limited := io.LimitReader(r, maxBytes+1)
	data, err := io.ReadAll(limited)
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > maxBytes {
		return nil, fmt.Errorf("%w: limit %d bytes", ErrResponseTooLarge, maxBytes)
	}
	return data, nil
}

// ResolveProxyURL returns the effective proxy URL for scope and targetHost, or nil for direct access.
func (c *Client) ResolveProxyURL(ctx context.Context, scope domain.OutboundScope, targetHost string) (*url.URL, error) {
	cfg, err := c.loadConfig(ctx)
	if err != nil {
		return nil, err
	}
	if matchesNoProxy(targetHost, cfg.NoProxy) {
		return nil, nil
	}

	raw := ""
	if scope != "" && cfg.Scopes != nil {
		if v, ok := cfg.Scopes[string(scope)]; ok {
			raw = strings.TrimSpace(v)
			if strings.EqualFold(raw, "direct") {
				return nil, nil
			}
		}
	}
	if raw == "" {
		raw = strings.TrimSpace(cfg.DefaultURL)
	}
	if raw == "" || strings.EqualFold(raw, "direct") {
		return nil, nil
	}
	return parseProxyURL(raw)
}

// ValidateURL checks scheme, hostname, IP literal/obfuscation, and DNS resolution against SSRF rules.
func (c *Client) ValidateURL(ctx context.Context, rawURL string, viaProxy bool) error {
	u, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil {
		return fmt.Errorf("%w: invalid URL: %w", ErrSSRFBlocked, err)
	}
	return c.validateParsedURL(ctx, u, viaProxy)
}

func (c *Client) do(ctx context.Context, scope domain.OutboundScope, req *http.Request, noRedirect bool, forceDirect bool) (*http.Response, error) {
	if req == nil || req.URL == nil {
		return nil, fmt.Errorf("%w: request URL is required", ErrSSRFBlocked)
	}
	var (
		proxyURL *url.URL
		err      error
	)
	if !forceDirect {
		proxyURL, err = c.ResolveProxyURL(ctx, scope, req.URL.Hostname())
		if err != nil {
			return nil, err
		}
	}
	if err := c.validateParsedURL(ctx, req.URL, proxyURL != nil); err != nil {
		return nil, err
	}
	httpClient, err := c.buildHTTPClient(proxyURL, noRedirect)
	if err != nil {
		return nil, err
	}
	cloned := req.Clone(ctx)
	return httpClient.Do(cloned) //nolint:gosec // Outbound URL, DNS resolution, pinned dial IP, and redirect hops are SSRF-validated above.
}

func (c *Client) buildHTTPClient(proxyURL *url.URL, noRedirect bool) (*http.Client, error) {
	var tr *http.Transport
	viaProxy := proxyURL != nil
	if viaProxy {
		var err error
		tr, err = c.getProxyTransport(proxyURL)
		if err != nil {
			return nil, err
		}
	} else {
		tr = c.directTr
	}

	checkRedirect := func(req *http.Request, via []*http.Request) error {
		if len(via) >= c.maxRedirects {
			return fmt.Errorf("%w: exceeded %d redirects", ErrTooManyRedirects, c.maxRedirects)
		}
		if err := c.validateParsedURL(req.Context(), req.URL, viaProxy); err != nil {
			return err
		}
		return nil
	}
	if noRedirect {
		checkRedirect = func(_ *http.Request, _ []*http.Request) error {
			return http.ErrUseLastResponse
		}
	}

	return &http.Client{
		Transport:     tr,
		Timeout:       c.timeout,
		CheckRedirect: checkRedirect,
	}, nil
}

func (c *Client) validateParsedURL(ctx context.Context, u *url.URL, viaProxy bool) error {
	if u == nil {
		return fmt.Errorf("%w: nil URL", ErrSSRFBlocked)
	}
	scheme := strings.ToLower(strings.TrimSpace(u.Scheme))
	if scheme != "http" && scheme != "https" {
		return fmt.Errorf("%w: unsupported scheme %q", ErrSSRFBlocked, u.Scheme)
	}
	host := strings.TrimSpace(u.Hostname())
	if host == "" {
		return fmt.Errorf("%w: missing host", ErrSSRFBlocked)
	}
	if c.allowPrivateTargets {
		return nil
	}
	if IsBlockedHost(host) {
		return fmt.Errorf("%w: host %q is not allowed", ErrSSRFBlocked, host)
	}
	if ip, err := netip.ParseAddr(host); err == nil {
		if IsBlockedIP(ip) {
			return fmt.Errorf("%w: IP %s is not public", ErrSSRFBlocked, ip)
		}
		return nil
	}
	if looksLikeObfuscatedIPv4(host) {
		return fmt.Errorf("%w: obfuscated IP host %q is not allowed", ErrSSRFBlocked, host)
	}

	// Resolve host and reject if any resolved address falls inside a non-public range.
	// In proxy mode, tolerate local DNS lookup failure (e.g. GFW-blocked domain resolved remotely by proxy)
	// while still blocking any domain that resolves locally to private/loopback/metadata IPs.
	addrs, err := c.lookupIP(ctx, host)
	if err != nil {
		if viaProxy {
			return nil
		}
		return fmt.Errorf("resolve host %q: %w", host, err)
	}
	if len(addrs) == 0 {
		if viaProxy {
			return nil
		}
		return fmt.Errorf("resolve host %q: no IP addresses returned", host)
	}
	for _, addr := range addrs {
		if IsBlockedIP(addr) {
			return fmt.Errorf("%w: host %q resolved to non-public IP %s", ErrSSRFBlocked, host, addr)
		}
	}
	return nil
}

func (c *Client) newDirectTransport() *http.Transport {
	return &http.Transport{
		Proxy:                 nil,
		DialContext:           c.safeDialContext,
		ForceAttemptHTTP2:     true,
		MaxIdleConns:          32,
		MaxIdleConnsPerHost:   8,
		IdleConnTimeout:       60 * time.Second,
		TLSHandshakeTimeout:   10 * time.Second,
		ExpectContinueTimeout: 1 * time.Second,
	}
}

func (c *Client) getProxyTransport(proxyURL *url.URL) (*http.Transport, error) {
	key := proxyURL.String()
	c.mu.RLock()
	tr, ok := c.proxyTrMap[key]
	c.mu.RUnlock()
	if ok {
		return tr, nil
	}

	cloned := *proxyURL
	newTr := &http.Transport{
		Proxy:                 http.ProxyURL(&cloned),
		DialContext:           c.dialContext,
		ForceAttemptHTTP2:     true,
		MaxIdleConns:          32,
		MaxIdleConnsPerHost:   8,
		IdleConnTimeout:       60 * time.Second,
		TLSHandshakeTimeout:   10 * time.Second,
		ExpectContinueTimeout: 1 * time.Second,
	}

	c.mu.Lock()
	defer c.mu.Unlock()
	if existing, exists := c.proxyTrMap[key]; exists {
		return existing, nil
	}
	// Bound cached proxy transports if user frequently edits settings.
	if len(c.proxyTrMap) >= 16 {
		for k, old := range c.proxyTrMap {
			old.CloseIdleConnections()
			delete(c.proxyTrMap, k)
		}
	}
	c.proxyTrMap[key] = newTr
	return newTr, nil
}

// safeDialContext validates DNS resolution immediately before opening the TCP socket
// and dials the verified IP directly to defeat DNS rebinding attacks.
func (c *Client) safeDialContext(ctx context.Context, network, addr string) (net.Conn, error) {
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		return nil, fmt.Errorf("%w: invalid dial address %q", ErrSSRFBlocked, addr)
	}
	if c.allowPrivateTargets {
		return c.dialContext(ctx, network, addr)
	}
	if IsBlockedHost(host) {
		return nil, fmt.Errorf("%w: host %q is not allowed", ErrSSRFBlocked, host)
	}

	var addrs []netip.Addr
	if ip, parseErr := netip.ParseAddr(host); parseErr == nil {
		if IsBlockedIP(ip) {
			return nil, fmt.Errorf("%w: IP %s is not public", ErrSSRFBlocked, ip)
		}
		addrs = []netip.Addr{ip.Unmap()}
	} else {
		if looksLikeObfuscatedIPv4(host) {
			return nil, fmt.Errorf("%w: obfuscated IP host %q is not allowed", ErrSSRFBlocked, host)
		}
		resolved, lookupErr := c.lookupIP(ctx, host)
		if lookupErr != nil {
			return nil, lookupErr
		}
		if len(resolved) == 0 {
			return nil, fmt.Errorf("resolve host %q: no addresses", host)
		}
		for _, ip := range resolved {
			if IsBlockedIP(ip) {
				return nil, fmt.Errorf("%w: host %q resolved to non-public IP %s", ErrSSRFBlocked, host, ip)
			}
			addrs = append(addrs, ip.Unmap())
		}
	}

	var lastErr error
	for _, ip := range addrs {
		conn, dialErr := c.dialContext(ctx, network, net.JoinHostPort(ip.String(), port))
		if dialErr == nil {
			return conn, nil
		}
		lastErr = dialErr
	}
	return nil, lastErr
}

func (c *Client) loadConfig(ctx context.Context) (domain.ProxyConfig, error) {
	var cfg domain.ProxyConfig
	if c.staticCfg != nil {
		cfg = *c.staticCfg
	} else if c.cfgProvider != nil {
		loaded, err := c.cfgProvider(ctx)
		if err != nil {
			return domain.ProxyConfig{}, err
		}
		cfg = loaded
	}
	if strings.TrimSpace(cfg.DefaultURL) == "" && c.staticCfg == nil {
		if envProxy := strings.TrimSpace(os.Getenv("MARKHUB_OUTBOUND_PROXY")); envProxy != "" {
			cfg.DefaultURL = envProxy
		}
	}
	return cfg, nil
}

// IsBlockedIP returns true if addr is invalid or falls into any non-public/internal IP range.
func IsBlockedIP(addr netip.Addr) bool {
	if !addr.IsValid() {
		return true
	}
	addr = addr.Unmap()
	if addr.IsLoopback() ||
		addr.IsPrivate() ||
		addr.IsLinkLocalUnicast() ||
		addr.IsLinkLocalMulticast() ||
		addr.IsInterfaceLocalMulticast() ||
		addr.IsMulticast() ||
		addr.IsUnspecified() {
		return true
	}
	for _, p := range blockedPrefixes {
		if p.Contains(addr) {
			return true
		}
	}
	return false
}

// IsBlockedHost rejects well-known loopback, local-network, and cloud metadata hostnames.
func IsBlockedHost(host string) bool {
	h := strings.TrimSuffix(strings.ToLower(strings.TrimSpace(host)), ".")
	if h == "" {
		return true
	}
	switch h {
	case "localhost", "localhost.localdomain", "ip6-localhost", "ip6-loopback",
		"metadata.google.internal", "metadata.goog", "metadata":
		return true
	}
	for _, suffix := range []string{".localhost", ".local", ".internal", ".home.arpa", ".localdomain"} {
		if strings.HasSuffix(h, suffix) {
			return true
		}
	}
	return false
}

// looksLikeObfuscatedIPv4 catches decimal (2130706433), hex (0x7f000001), octal (0177.0.0.1),
// or shortened (127.1) IPv4 literals whose final label is numeric/hex rather than a valid DNS TLD.
func looksLikeObfuscatedIPv4(host string) bool {
	h := strings.TrimSuffix(strings.ToLower(strings.TrimSpace(host)), ".")
	if h == "" {
		return false
	}
	parts := strings.Split(h, ".")
	last := parts[len(parts)-1]
	if last == "" {
		return true
	}
	if _, err := strconv.ParseUint(last, 0, 64); err == nil {
		return true
	}
	return false
}

func parseProxyURL(raw string) (*url.URL, error) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrInvalidProxy, err)
	}
	switch strings.ToLower(u.Scheme) {
	case "http", "https", "socks5", "socks5h":
	default:
		return nil, fmt.Errorf("%w: unsupported proxy scheme %q", ErrInvalidProxy, u.Scheme)
	}
	if u.Host == "" {
		return nil, fmt.Errorf("%w: proxy host is required", ErrInvalidProxy)
	}
	return u, nil
}

func matchesNoProxy(host string, patterns []string) bool {
	h := strings.TrimSuffix(strings.ToLower(strings.TrimSpace(host)), ".")
	if h == "" || len(patterns) == 0 {
		return false
	}
	for _, raw := range patterns {
		p := strings.TrimPrefix(strings.ToLower(strings.TrimSpace(raw)), ".")
		p = strings.TrimSuffix(p, ".")
		if p == "" {
			continue
		}
		if p == "*" || h == p || strings.HasSuffix(h, "."+p) {
			return true
		}
	}
	return false
}

func cloneRequestForRetry(ctx context.Context, req *http.Request) (*http.Request, error) {
	cloned := req.Clone(ctx)
	if req.GetBody != nil {
		body, err := req.GetBody()
		if err != nil {
			return nil, err
		}
		cloned.Body = body
	}
	return cloned, nil
}

func mustParsePrefixes(raw ...string) []netip.Prefix {
	out := make([]netip.Prefix, 0, len(raw))
	for _, r := range raw {
		out = append(out, netip.MustParsePrefix(r))
	}
	return out
}
