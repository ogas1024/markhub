package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/modelcontextprotocol/go-sdk/jsonrpc"
	sdkmcp "github.com/modelcontextprotocol/go-sdk/mcp"
)

const defaultBridgeHTTPTimeout = 60 * time.Second

// BridgeConfig configures the local stdio-to-Streamable-HTTP MCP transport bridge.
type BridgeConfig struct {
	BaseURL    string
	Token      string
	HTTPClient *http.Client
	UserAgent  string
}

// ResolveEndpoint validates BaseURL and returns the remote /mcp Streamable HTTP endpoint URL.
func ResolveEndpoint(rawURL string) (string, error) {
	trimmed := strings.TrimSpace(rawURL)
	if trimmed == "" {
		return "", errors.New("MARKHUB_URL is required (set MARKHUB_URL or pass --url)")
	}
	parsed, err := url.Parse(trimmed)
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" {
		return "", fmt.Errorf("invalid MARKHUB_URL %q: must be an http:// or https:// URL", trimmed)
	}
	base := strings.TrimRight(trimmed, "/")
	if strings.HasSuffix(base, "/mcp") {
		return base, nil
	}
	return base + "/mcp", nil
}

// RunStdioBridge bridges local MCP stdio (stdin/stdout) directly to the remote MarkHub /mcp endpoint.
// Tool definitions, schemas, permissions, and execution live solely on the remote server.
func RunStdioBridge(ctx context.Context, cfg BridgeConfig) error {
	return BridgeTransports(ctx, &sdkmcp.StdioTransport{}, cfg)
}

// BridgeTransports forwards JSON-RPC messages between a local MCP transport and a remote /mcp endpoint.
func BridgeTransports(ctx context.Context, local sdkmcp.Transport, cfg BridgeConfig) error {
	endpoint, err := ResolveEndpoint(cfg.BaseURL)
	if err != nil {
		return err
	}
	token := strings.TrimSpace(cfg.Token)
	if token == "" {
		return errors.New("MARKHUB_TOKEN is required (set MARKHUB_TOKEN or pass --token)")
	}

	ua := strings.TrimSpace(cfg.UserAgent)
	if ua == "" {
		ua = "markhub-mcp-stdio"
	}

	var negotiatedProtocol atomic.Value
	rt := &bridgeRoundTripper{
		base:      roundTripperFromClient(cfg.HTTPClient),
		token:     token,
		userAgent: ua,
		protocol:  &negotiatedProtocol,
	}
	timeout := defaultBridgeHTTPTimeout
	if cfg.HTTPClient != nil && cfg.HTTPClient.Timeout > 0 {
		timeout = cfg.HTTPClient.Timeout
	}
	httpClient := &http.Client{
		Transport: rt,
		Timeout:   timeout,
	}

	remoteTransport := &sdkmcp.StreamableClientTransport{
		Endpoint:             endpoint,
		HTTPClient:           httpClient,
		MaxRetries:           -1,
		DisableStandaloneSSE: true,
	}

	localConn, err := local.Connect(ctx)
	if err != nil {
		return fmt.Errorf("connect local MCP transport: %w", err)
	}
	remoteConn, err := remoteTransport.Connect(ctx)
	if err != nil {
		_ = localConn.Close()
		return fmt.Errorf("connect remote MCP transport: %w", err)
	}

	bridgeCtx, cancel := context.WithCancel(ctx)
	defer cancel()

	var closeOnce sync.Once
	closeBoth := func() {
		closeOnce.Do(func() {
			_ = localConn.Close()
			_ = remoteConn.Close()
		})
	}
	defer closeBoth()

	// Unblock blocking Read calls when bridgeCtx cancels.
	go func() {
		<-bridgeCtx.Done()
		closeBoth()
	}()

	var (
		localWriteMu sync.Mutex
		initReqIDs   sync.Map // jsonrpc.ID -> struct{}
	)
	writeLocal := func(wctx context.Context, msg jsonrpc.Message) error {
		localWriteMu.Lock()
		defer localWriteMu.Unlock()
		return localConn.Write(wctx, msg)
	}

	errCh := make(chan error, 2)

	// Pump local -> remote.
	go func() {
		for {
			msg, rerr := localConn.Read(bridgeCtx)
			if rerr != nil {
				if errors.Is(rerr, io.EOF) || errors.Is(rerr, context.Canceled) || bridgeCtx.Err() != nil {
					cancel()
					errCh <- nil
					return
				}
				cancel()
				errCh <- fmt.Errorf("read local MCP message: %w", rerr)
				return
			}

			var callReq *jsonrpc.Request
			if req, ok := msg.(*jsonrpc.Request); ok && req.IsCall() {
				callReq = req
				if req.Method == "initialize" {
					initReqIDs.Store(req.ID, struct{}{})
				}
			}

			if werr := remoteConn.Write(bridgeCtx, msg); werr != nil {
				if bridgeCtx.Err() != nil {
					errCh <- nil
					return
				}
				// Surface transport/auth failures (e.g. HTTP 401) as a JSON-RPC error response
				// so the local MCP client fails fast with a clear message instead of timing out.
				if callReq != nil {
					_ = writeLocal(bridgeCtx, &jsonrpc.Response{
						ID: callReq.ID,
						Error: &jsonrpc.Error{
							Code:    jsonrpc.CodeInternalError,
							Message: werr.Error(),
						},
					})
				}
				cancel()
				errCh <- fmt.Errorf("forward MCP message to %s: %w", endpoint, werr)
				return
			}
		}
	}()

	// Pump remote -> local.
	go func() {
		for {
			msg, rerr := remoteConn.Read(bridgeCtx)
			if rerr != nil {
				if errors.Is(rerr, io.EOF) || errors.Is(rerr, context.Canceled) || bridgeCtx.Err() != nil {
					cancel()
					errCh <- nil
					return
				}
				cancel()
				errCh <- fmt.Errorf("read remote MCP message: %w", rerr)
				return
			}

			if resp, ok := msg.(*jsonrpc.Response); ok {
				if _, wasInit := initReqIDs.LoadAndDelete(resp.ID); wasInit && resp.Error == nil && len(resp.Result) > 0 {
					var initRes struct {
						ProtocolVersion string `json:"protocolVersion"`
					}
					if json.Unmarshal(resp.Result, &initRes) == nil && initRes.ProtocolVersion != "" {
						negotiatedProtocol.Store(initRes.ProtocolVersion)
					}
				}
			}

			if werr := writeLocal(bridgeCtx, msg); werr != nil {
				if errors.Is(werr, io.EOF) || errors.Is(werr, context.Canceled) || bridgeCtx.Err() != nil {
					cancel()
					errCh <- nil
					return
				}
				cancel()
				errCh <- fmt.Errorf("write local MCP message: %w", werr)
				return
			}
		}
	}()

	err1 := <-errCh
	err2 := <-errCh
	if err1 != nil {
		return err1
	}
	return err2
}

type bridgeRoundTripper struct {
	base      http.RoundTripper
	token     string
	userAgent string
	protocol  *atomic.Value
}

func (b *bridgeRoundTripper) RoundTrip(req *http.Request) (*http.Response, error) {
	clone := req.Clone(req.Context())
	clone.Header.Set("Authorization", "Bearer "+b.token)
	clone.Header.Set("User-Agent", b.userAgent)
	if clone.Header.Get("MCP-Protocol-Version") == "" && b.protocol != nil {
		if pv, ok := b.protocol.Load().(string); ok && pv != "" {
			clone.Header.Set("MCP-Protocol-Version", pv)
		}
	}
	return b.base.RoundTrip(clone)
}

func roundTripperFromClient(hc *http.Client) http.RoundTripper {
	if hc != nil && hc.Transport != nil {
		return hc.Transport
	}
	return http.DefaultTransport
}
