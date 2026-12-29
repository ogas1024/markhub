package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/ogas1024/markhub/internal/adapter/bilibili"
	"github.com/ogas1024/markhub/internal/adapter/crypto"
	"github.com/ogas1024/markhub/internal/adapter/forum"
	ghadapter "github.com/ogas1024/markhub/internal/adapter/github"
	"github.com/ogas1024/markhub/internal/adapter/llm"
	"github.com/ogas1024/markhub/internal/adapter/proxyhttp"
	"github.com/ogas1024/markhub/internal/adapter/raindrop"
	"github.com/ogas1024/markhub/internal/adapter/telegram"
	"github.com/ogas1024/markhub/internal/adapter/thumbnail"
	"github.com/ogas1024/markhub/internal/adapter/webdav"
	"github.com/ogas1024/markhub/internal/adapter/ximport"
	"github.com/ogas1024/markhub/internal/adapter/youtube"
	"github.com/ogas1024/markhub/internal/core"
	"github.com/ogas1024/markhub/internal/domain"
	"github.com/ogas1024/markhub/internal/store"
	"github.com/ogas1024/markhub/internal/transport/cli"
	"github.com/ogas1024/markhub/internal/transport/httpapi"
	mcptransport "github.com/ogas1024/markhub/internal/transport/mcp"
	"github.com/ogas1024/markhub/internal/urlnorm"
	"github.com/ogas1024/markhub/internal/worker"
)

var version = "dev"

func main() {
	if len(os.Args) < 2 {
		printUsage()
		os.Exit(2)
	}

	var err error
	switch os.Args[1] {
	case "serve":
		err = runServe(os.Args[2:])
	case "mcp":
		err = runMCP(os.Args[2:])
	case "openapi":
		err = runOpenAPI()
	case "admin":
		err = runAdmin(os.Args[2:])
	case "version":
		fmt.Println(version)
	case "-h", "--help", "help":
		printUsage()
		return
	default:
		if cli.IsRemoteCommand(os.Args[1]) || strings.HasPrefix(os.Args[1], "--url") || strings.HasPrefix(os.Args[1], "--token") {
			ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
			defer stop()
			runner := cli.NewRunner(cli.Runner{Version: version})
			err = runner.Run(ctx, os.Args[1:])
		} else {
			printUsage()
			os.Exit(2)
		}
	}
	if err != nil {
		fmt.Fprintf(os.Stderr, "error: %v\n", err)
		os.Exit(1)
	}
}

func printUsage() {
	fmt.Fprintln(os.Stderr, `Usage:
  markhub serve [--data-dir DIR] [--listen ADDR] [--public-url URL] [--trust-proxy]
  markhub mcp --stdio [--url URL] [--token TOKEN]
  markhub admin <update-account|reset-password|reclassify|reindex> [flags]
  markhub openapi
  markhub version`)
	fmt.Fprintln(os.Stderr)
	cli.NewRunner(cli.Runner{Version: version}).PrintUsage()
}

func runServe(args []string) error {
	fs := flag.NewFlagSet("serve", flag.ContinueOnError)
	dataDir := fs.String("data-dir", envOr("MARKHUB_DATA_DIR", "./data"), "Directory for SQLite database and thumbnails")
	listen := fs.String("listen", envOr("MARKHUB_LISTEN", "127.0.0.1:8080"), "HTTP listen address")
	publicURL := fs.String("public-url", envOr("MARKHUB_PUBLIC_URL", ""), "Public HTTPS URL (controls Secure cookie flag)")
	trustProxy := fs.Bool("trust-proxy", strings.EqualFold(os.Getenv("MARKHUB_TRUST_PROXY"), "true"), "Trust X-Forwarded-For / X-Real-IP from reverse proxy")
	if err := fs.Parse(args); err != nil {
		return err
	}

	logger := slog.New(slog.NewTextHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelInfo}))
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	box, err := loadSecretBox(logger)
	if err != nil {
		return err
	}

	dbPath := filepath.Join(*dataDir, "markhub.db")
	st, err := store.Open(ctx, dbPath)
	if err != nil {
		return fmt.Errorf("open store: %w", err)
	}
	defer func() { _ = st.Close() }()

	outboundHTTP := proxyhttp.New(proxyhttp.Options{
		ConfigProvider: st.GetProxyConfig,
	})
	defer outboundHTTP.CloseIdleConnections()

	webdavHTTP := proxyhttp.New(proxyhttp.Options{
		ConfigProvider: st.GetProxyConfig,
		Timeout:        2 * time.Minute,
	})
	defer webdavHTTP.CloseIdleConnections()

	llmHTTP := proxyhttp.New(proxyhttp.Options{
		ConfigProvider: st.GetProxyConfig,
		Timeout:        45 * time.Second,
	})
	defer llmHTTP.CloseIdleConnections()

	telegramHTTP := proxyhttp.New(proxyhttp.Options{
		ConfigProvider: st.GetProxyConfig,
		Timeout:        65 * time.Second,
	})
	defer telegramHTTP.CloseIdleConnections()

	thumbSvc, err := thumbnail.New(thumbnail.Options{
		Dir:  filepath.Join(*dataDir, "thumbnails"),
		HTTP: outboundHTTP,
	})
	if err != nil {
		return fmt.Errorf("init thumbnail service: %w", err)
	}

	jobWorker := worker.New(st, worker.Options{
		Logger: logger,
	})

	auth := core.NewAuth(st, box, core.AuthOptions{})
	norm := urlnorm.MustDefault()
	shortLinkResolver := newShortLinkResolver(norm, outboundHTTP)
	aiSvc := core.NewAI(st, core.AIOptions{
		Normalizer: norm,
		Cipher:     box,
		LLM:        llm.New(llm.Options{HTTP: llmHTTP}),
		Jobs:       jobWorker,
	})
	lib := core.NewLibrary(st, core.LibraryOptions{
		Normalizer:       norm,
		RedirectResolver: shortLinkResolver,
		Thumbnails:       thumbSvc,
		TitleProber:      thumbSvc,
		Jobs:             jobWorker,
		AIEnrich:         aiSvc,
	})
	imp := core.NewImporter(st, core.ImporterOptions{
		Normalizer:       norm,
		RedirectResolver: shortLinkResolver,
		Cipher:           box,
		Jobs:             jobWorker,
		AIEnrich:         aiSvc,
		Raindrop:         raindrop.New(raindrop.Options{HTTP: outboundHTTP}),
		GitHub:           ghadapter.New(ghadapter.Options{HTTP: outboundHTTP}),
		Bilibili:         bilibili.New(),
		YouTube:          youtube.New(youtube.Options{HTTP: outboundHTTP}),
		X:                ximport.New(),
		Forum:            forum.New(forum.Options{HTTP: outboundHTTP}),
	})
	tgSvc := core.NewTelegram(st, core.TelegramOptions{
		Cipher:  box,
		Client:  telegram.New(telegram.Options{HTTP: telegramHTTP}),
		Library: lib,
		AI:      aiSvc,
		Logger:  logger,
	})
	structSvc := core.NewStructure(st, core.StructureOptions{})
	startPageSvc := core.NewStartPage(st, core.StartPageOptions{
		SmartLists: lib,
	})
	backupSvc := core.NewBackup(st, core.BackupOptions{
		Cipher:           box,
		WebDAV:           webdav.New(webdav.Options{HTTP: webdavHTTP}),
		Jobs:             jobWorker,
		Scheduler:        jobWorker,
		AIResumer:        aiSvc,
		TelegramReloader: tgSvc,
	})

	jobWorker.Register(domain.JobKindFetchThumbnail, func(jobCtx context.Context, job domain.Job) (string, error) {
		var payload domain.FetchThumbnailPayload
		if err := json.Unmarshal([]byte(job.PayloadJSON), &payload); err != nil {
			return "", worker.Permanent(fmt.Errorf("decode fetch_thumbnail payload: %w", err))
		}
		return lib.ProcessThumbnailJob(jobCtx, payload)
	})
	jobWorker.Register(domain.JobKindFetchTitle, func(jobCtx context.Context, job domain.Job) (string, error) {
		var payload domain.FetchTitlePayload
		if err := json.Unmarshal([]byte(job.PayloadJSON), &payload); err != nil {
			return "", worker.Permanent(fmt.Errorf("decode fetch_title payload: %w", err))
		}
		return lib.ProcessTitleJob(jobCtx, payload)
	})
	for _, importKind := range []string{
		domain.JobKindImportRaindrop,
		domain.JobKindImportGitHub,
		domain.JobKindImportBilibili,
		domain.JobKindImportYouTube,
		domain.JobKindImportX,
		domain.JobKindImportForum,
	} {
		jobWorker.Register(importKind, imp.ProcessImportJob)
	}
	jobWorker.Register(domain.JobKindBackupWebDAV, backupSvc.ProcessWebDAVBackupJob)
	jobWorker.Register(domain.JobKindAIEnrich, aiSvc.ProcessEnrichJob)
	jobWorker.RegisterCron("webdav_backup", backupSvc.WebDAVCronSpec, func(cronCtx context.Context, scheduledAt time.Time) error {
		_, err := backupSvc.EnqueueScheduledWebDAVBackup(cronCtx, scheduledAt)
		return err
	})
	if err := jobWorker.Start(ctx); err != nil {
		return fmt.Errorf("start background worker: %w", err)
	}
	if err := tgSvc.Start(ctx); err != nil {
		return fmt.Errorf("start telegram bot runner: %w", err)
	}

	initUser := os.Getenv("MARKHUB_INIT_USER")
	initPass := os.Getenv("MARKHUB_INIT_PASS")
	if initUser != "" || initPass != "" {
		created, err := auth.EnsureInitialAdmin(ctx, initUser, initPass)
		if err != nil {
			return fmt.Errorf("initialize admin user: %w", err)
		}
		if created {
			logger.Info("initialized single admin account", "username", initUser)
		}
	}

	secureCookie := strings.HasPrefix(strings.ToLower(*publicURL), "https://")
	mcpHandler := mcptransport.NewHTTPHandler(auth, lib, structSvc, mcptransport.HTTPOptions{
		PublicURL:  *publicURL,
		TrustProxy: *trustProxy,
		Version:    version,
		Logger:     logger,
	})
	apiSrv := httpapi.NewServer(auth, lib, httpapi.Config{
		Version:      version,
		SecureCookie: secureCookie,
		TrustProxy:   *trustProxy,
		Importer:     imp,
		Structure:    structSvc,
		Backup:       backupSvc,
		AI:           aiSvc,
		Telegram:     tgSvc,
		StartPage:    startPageSvc,
		MCPHandler:   mcpHandler,
	})

	httpSrv := &http.Server{
		Addr:              *listen,
		Handler:           apiSrv.Handler(),
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      60 * time.Second,
		IdleTimeout:       120 * time.Second,
	}

	errCh := make(chan error, 1)
	go func() {
		logger.Info("markhub server listening", "addr", *listen, "secure_cookie", secureCookie)
		if err := httpSrv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errCh <- err
		}
		close(errCh)
	}()

	select {
	case <-ctx.Done():
		logger.Info("shutting down markhub server")
		shutCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		httpErr := httpSrv.Shutdown(shutCtx)
		tgErr := tgSvc.Stop(shutCtx)
		workerErr := jobWorker.Stop(shutCtx)
		return errors.Join(httpErr, tgErr, workerErr)
	case err := <-errCh:
		shutCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = tgSvc.Stop(shutCtx)
		_ = jobWorker.Stop(shutCtx)
		return err
	}
}

func runMCP(args []string) error {
	fs := flag.NewFlagSet("mcp", flag.ContinueOnError)
	stdio := fs.Bool("stdio", true, "Bridge local MCP stdio directly to remote MarkHub /mcp endpoint")
	rawURL := fs.String("url", envOr("MARKHUB_URL", ""), "MarkHub server URL (defaults to MARKHUB_URL)")
	token := fs.String("token", envOr("MARKHUB_TOKEN", ""), "MarkHub Bearer API Token (defaults to MARKHUB_TOKEN)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if !*stdio {
		return errors.New("only --stdio transport is supported for local MCP bridge (VPS Streamable HTTP is served at /mcp by `markhub serve`)")
	}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	return mcptransport.RunStdioBridge(ctx, mcptransport.BridgeConfig{
		BaseURL:   *rawURL,
		Token:     *token,
		UserAgent: "markhub-mcp-stdio/" + version,
	})
}

func runOpenAPI() error {
	srv := httpapi.NewServer(nil, nil, httpapi.Config{})
	raw, err := srv.OpenAPIJSON()
	if err != nil {
		return fmt.Errorf("marshal openapi: %w", err)
	}
	var pretty json.RawMessage = raw
	indented, err := json.MarshalIndent(pretty, "", "  ")
	if err != nil {
		return fmt.Errorf("indent openapi: %w", err)
	}
	fmt.Println(string(indented))
	return nil
}

func runAdmin(args []string) error {
	if len(args) < 1 {
		return errors.New("usage: markhub admin <update-account|reset-password|reclassify|reindex> [flags]")
	}
	switch args[0] {
	case "update-account":
		return runAdminUpdateAccount(args[1:])
	case "reset-password":
		return runAdminResetPassword(args[1:])
	case "reclassify":
		return runAdminReclassify(args[1:])
	case "reindex":
		return runAdminReindex(args[1:])
	default:
		return errors.New("usage: markhub admin <update-account|reset-password|reclassify|reindex> [flags]")
	}
}

func runAdminUpdateAccount(args []string) error {
	fs := flag.NewFlagSet("admin update-account", flag.ContinueOnError)
	dataDir := fs.String("data-dir", envOr("MARKHUB_DATA_DIR", "./data"), "Data directory")
	username := fs.String("user", "", "Current admin username (optional if only one admin exists)")
	newUser := fs.String("new-user", "", "New admin username (1..64 chars, no whitespace)")
	password := fs.String("password", "", "New password (min 8 chars)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *newUser == "" && *password == "" {
		return errors.New("at least one of --new-user or --password is required")
	}

	ctx := context.Background()
	st, err := store.Open(ctx, filepath.Join(*dataDir, "markhub.db"))
	if err != nil {
		return err
	}
	defer func() { _ = st.Close() }()

	// Cipher is unused during account updates; pass nil safely.
	auth := core.NewAuth(st, nil, core.AuthOptions{})
	updated, err := auth.UpdateAdminAccount(ctx, core.UpdateAdminAccountInput{
		CurrentUsername: *username,
		NewUsername:     *newUser,
		NewPassword:     *password,
	})
	if err != nil {
		return err
	}
	fmt.Printf("admin account updated (username=%s) and all active sessions revoked\n", updated.Username)
	return nil
}

func runAdminResetPassword(args []string) error {
	fs := flag.NewFlagSet("admin reset-password", flag.ContinueOnError)
	dataDir := fs.String("data-dir", envOr("MARKHUB_DATA_DIR", "./data"), "Data directory")
	username := fs.String("user", "", "Current admin username (optional if only one admin exists)")
	newUser := fs.String("new-user", "", "Optional new admin username (1..64 chars, no whitespace)")
	password := fs.String("password", "", "New password (min 8 chars)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *password == "" {
		return errors.New("--password is required")
	}

	ctx := context.Background()
	st, err := store.Open(ctx, filepath.Join(*dataDir, "markhub.db"))
	if err != nil {
		return err
	}
	defer func() { _ = st.Close() }()

	// Cipher is unused during password/account reset; pass nil safely.
	auth := core.NewAuth(st, nil, core.AuthOptions{})
	if *newUser != "" {
		updated, err := auth.UpdateAdminAccount(ctx, core.UpdateAdminAccountInput{
			CurrentUsername: *username,
			NewUsername:     *newUser,
			NewPassword:     *password,
		})
		if err != nil {
			return err
		}
		fmt.Printf("admin account updated (username=%s) and all active sessions revoked\n", updated.Username)
		return nil
	}
	if err := auth.ResetAdminPassword(ctx, *username, *password); err != nil {
		return err
	}
	fmt.Println("admin password updated and all active sessions revoked")
	return nil
}

func runAdminReclassify(args []string) error {
	fs := flag.NewFlagSet("admin reclassify", flag.ContinueOnError)
	dataDir := fs.String("data-dir", envOr("MARKHUB_DATA_DIR", "./data"), "Data directory")
	dryRun := fs.Bool("dry-run", false, "Preview classification changes without writing to SQLite")
	if err := fs.Parse(args); err != nil {
		return err
	}

	ctx := context.Background()
	st, err := store.Open(ctx, filepath.Join(*dataDir, "markhub.db"))
	if err != nil {
		return err
	}
	defer func() { _ = st.Close() }()

	lib := core.NewLibrary(st, core.LibraryOptions{Normalizer: urlnorm.MustDefault()})
	report, err := lib.ReclassifyAll(ctx, *dryRun)
	if err != nil {
		return err
	}
	fmt.Printf("reclassify complete (dry_run=%v): scanned=%d updated=%d unchanged=%d conflicts=%d\n",
		report.DryRun, report.Scanned, report.Updated, report.Unchanged, len(report.Conflicts))
	for _, c := range report.Conflicts {
		fmt.Printf("  conflict item=%s url=%s key=%s reason=%s\n", c.ItemID, c.URL, c.NewCanonicalKey, c.Reason)
	}
	return nil
}

func runAdminReindex(args []string) error {
	fs := flag.NewFlagSet("admin reindex", flag.ContinueOnError)
	dataDir := fs.String("data-dir", envOr("MARKHUB_DATA_DIR", "./data"), "Data directory")
	if err := fs.Parse(args); err != nil {
		return err
	}

	ctx := context.Background()
	st, err := store.Open(ctx, filepath.Join(*dataDir, "markhub.db"))
	if err != nil {
		return err
	}
	defer func() { _ = st.Close() }()

	lib := core.NewLibrary(st, core.LibraryOptions{Normalizer: urlnorm.MustDefault()})
	count, err := lib.ReindexSearch(ctx)
	if err != nil {
		return err
	}
	fmt.Printf("search reindex complete: indexed=%d items\n", count)
	return nil
}

func loadSecretBox(logger *slog.Logger) (*crypto.SecretBox, error) {
	raw := strings.TrimSpace(os.Getenv("MARKHUB_SECRET_KEY"))
	if raw == "" {
		if strings.HasPrefix(strings.ToLower(os.Getenv("MARKHUB_PUBLIC_URL")), "https://") {
			return nil, errors.New("MARKHUB_SECRET_KEY is required when MARKHUB_PUBLIC_URL uses HTTPS")
		}
		logger.Warn("MARKHUB_SECRET_KEY not set; generating ephemeral key for local development only")
		gen, err := crypto.GenerateKeyHex()
		if err != nil {
			return nil, err
		}
		raw = gen
	}
	key, err := crypto.ParseKey(raw)
	if err != nil {
		return nil, fmt.Errorf("parse MARKHUB_SECRET_KEY: %w", err)
	}
	return crypto.NewSecretBox(key)
}

func envOr(key, fallback string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return fallback
}
