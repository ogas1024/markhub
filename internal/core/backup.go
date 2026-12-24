package core

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"encoding/base64"
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/ogas1024/markhub/internal/domain"
)

const (
	proxyConfigSettingKey = "proxy_config"
	webdavConfigEncKey    = "webdav_config_enc"
	uiPrefsSettingKey     = "ui_prefs"

	backupFilenamePrefix    = "markhub-backup-"
	backupFilenameSuffix    = ".tar.gz"
	maxSnapshotDecompressed = 64 << 20 // 64 MiB cap against gzip bombs during restore validation
	defaultBackupHistoryLim = 20
	maxBackupHistoryLim     = 200
	backupJobMaxAttempts    = 3
)

// BackupStore is the persistence seam required by the Backup core module.
type BackupStore interface {
	GetAppSettingRaw(ctx context.Context, key string) (valueJSON string, updatedAt time.Time, found bool, err error)
	UpsertAppSettingRaw(ctx context.Context, key, valueJSON string, updatedAt time.Time) error
	ExportFullData(ctx context.Context) (domain.FullExport, error)
	RestoreFullData(ctx context.Context, exp domain.FullExport, now time.Time) (domain.RestoreReport, error)
	VacuumInto(ctx context.Context, destPath string) error
	ListJobsByKind(ctx context.Context, kind string, limit, offset int) ([]domain.Job, int64, error)
	FindPendingJobByKind(ctx context.Context, kind string) (domain.Job, bool, error)
	GetJobByID(ctx context.Context, id string) (domain.Job, error)
}

// WebDAVClient is the outbound WebDAV adapter seam for uploading, listing, and pruning archives.
type WebDAVClient interface {
	EnsureDir(ctx context.Context, cfg domain.WebDAVConfig) error
	UploadFile(ctx context.Context, cfg domain.WebDAVConfig, filename, filePath string) error
	List(ctx context.Context, cfg domain.WebDAVConfig) ([]domain.WebDAVFile, error)
	Delete(ctx context.Context, cfg domain.WebDAVConfig, filename string) error
}

// BackupJobEnqueuer submits async WebDAV backup jobs to the in-process worker queue.
type BackupJobEnqueuer interface {
	Enqueue(ctx context.Context, kind string, payload any, maxAttempts int64) (domain.Job, error)
	EnqueueUnique(ctx context.Context, kind string, payload any, maxAttempts int64) (string, bool, error)
}

// ScheduleReloader notifies the in-process worker scheduler to re-read dynamic cron settings.
type ScheduleReloader interface {
	ReloadSchedules()
}

// AIEnrichResumer triggers continuation of pending AI enrichment jobs when unpaused via settings.
type AIEnrichResumer interface {
	OnAIEnrichResumed(ctx context.Context) error
}

// BackupOptions configures Backup dependencies and deterministic test clocks.
type BackupOptions struct {
	Now              func() time.Time
	CronLocation     *time.Location
	Cipher           SecretCipher
	WebDAV           WebDAVClient
	Jobs             BackupJobEnqueuer
	Scheduler        ScheduleReloader
	AIResumer        AIEnrichResumer
	TelegramReloader TelegramReloader
}

// Backup is the deep core module owning versioned full export/restore (JSON/HTML/CSV),
// online SQLite hot-backup archiving, Jianguoyun WebDAV upload/retention pruning,
// and encrypted system settings (outbound proxy, WebDAV, AI, Telegram Bot, UI preferences).
type Backup struct {
	store            BackupStore
	cipher           SecretCipher
	webdav           WebDAVClient
	jobs             BackupJobEnqueuer
	scheduler        ScheduleReloader
	aiResumer        AIEnrichResumer
	telegramReloader TelegramReloader
	now              func() time.Time
	cronLoc          *time.Location
}

// NewBackup constructs a Backup core module over storage, crypto, WebDAV, and worker ports.
func NewBackup(store BackupStore, opts BackupOptions) *Backup {
	nowFn := opts.Now
	if nowFn == nil {
		nowFn = func() time.Time { return time.Now().UTC() }
	}
	loc := opts.CronLocation
	if loc == nil {
		loc = time.Local
	}
	return &Backup{
		store:            store,
		cipher:           opts.Cipher,
		webdav:           opts.WebDAV,
		jobs:             opts.Jobs,
		scheduler:        opts.Scheduler,
		aiResumer:        opts.AIResumer,
		telegramReloader: opts.TelegramReloader,
		now:              nowFn,
		cronLoc:          loc,
	}
}

// ---------- Settings (Web Session only) ----------

// UpdateWebDAVSettingsInput updates Jianguoyun/WebDAV backup configuration.
// Omit Password (or leave empty) to preserve the existing stored password; set ClearPassword=true to remove it.
type UpdateWebDAVSettingsInput struct {
	Enabled        bool
	URL            string
	Username       string
	Password       *string
	ClearPassword  bool
	RemotePath     string
	Cron           string
	RetentionCount int
}

// UpdateSettingsInput selectively updates one or more application setting sections.
type UpdateSettingsInput struct {
	Proxy    *domain.ProxyConfig
	WebDAV   *UpdateWebDAVSettingsInput
	AI       *UpdateAISettingsInput
	Telegram *UpdateTelegramSettingsInput
	UI       *domain.UIPrefs
}

type encryptedSettingEnvelope struct {
	Version       int    `json:"v"`
	CiphertextB64 string `json:"enc"`
}

// GetSettings returns the masked application settings (Web Session only).
// Stored WebDAV passwords, AI API keys, and Telegram Bot tokens are never returned; only boolean *_set flags are exposed.
func (b *Backup) GetSettings(ctx context.Context, principal domain.Principal) (domain.AppSettings, error) {
	if !principal.IsWebSession() {
		return domain.AppSettings{}, domain.ErrForbidden
	}
	proxyCfg, err := b.loadProxyConfig(ctx)
	if err != nil {
		return domain.AppSettings{}, err
	}
	davCfg, err := b.loadWebDAVConfig(ctx)
	if err != nil {
		return domain.AppSettings{}, err
	}
	aiCfg, err := loadAIConfig(ctx, b.store, b.cipher)
	if err != nil {
		return domain.AppSettings{}, err
	}
	tgCfg, err := loadTelegramConfig(ctx, b.store, b.cipher)
	if err != nil {
		return domain.AppSettings{}, err
	}
	uiPrefs, err := b.loadUIPrefs(ctx)
	if err != nil {
		return domain.AppSettings{}, err
	}
	return domain.AppSettings{
		Proxy:    proxyCfg,
		WebDAV:   b.maskWebDAVConfig(davCfg),
		AI:       maskAIConfig(aiCfg),
		Telegram: maskTelegramConfig(tgCfg),
		UI:       uiPrefs,
	}, nil
}

// UpdateSettings validates and persists system settings (Web Session only).
// WebDAV credentials, AI API keys, and Telegram Bot tokens are encrypted at rest using AES-256-GCM (MARKHUB_SECRET_KEY).
func (b *Backup) UpdateSettings(ctx context.Context, principal domain.Principal, in UpdateSettingsInput) (domain.AppSettings, error) {
	if !principal.IsWebSession() {
		return domain.AppSettings{}, domain.ErrForbidden
	}
	if in.Proxy == nil && in.WebDAV == nil && in.AI == nil && in.Telegram == nil && in.UI == nil {
		return domain.AppSettings{}, fmt.Errorf("%w: at least one settings section (proxy, webdav, ai, telegram, ui) must be provided", domain.ErrInvalidInput)
	}

	now := b.now().UTC()
	reloadSchedule := false
	resumedAIEnrich := false
	reloadTelegram := false

	if in.Proxy != nil {
		normalized, err := validateAndNormalizeProxyConfig(*in.Proxy)
		if err != nil {
			return domain.AppSettings{}, err
		}
		raw, err := json.Marshal(normalized)
		if err != nil {
			return domain.AppSettings{}, fmt.Errorf("marshal proxy_config: %w", err)
		}
		if err := b.store.UpsertAppSettingRaw(ctx, proxyConfigSettingKey, string(raw), now); err != nil {
			return domain.AppSettings{}, err
		}
		reloadTelegram = true
	}

	if in.WebDAV != nil {
		existing, err := b.loadWebDAVConfig(ctx)
		if err != nil {
			return domain.AppSettings{}, err
		}
		nextCfg, err := validateAndMergeWebDAVConfig(existing, *in.WebDAV)
		if err != nil {
			return domain.AppSettings{}, err
		}
		if err := b.saveWebDAVConfig(ctx, nextCfg, now); err != nil {
			return domain.AppSettings{}, err
		}
		reloadSchedule = true
	}

	if in.AI != nil {
		existingAI, err := loadAIConfig(ctx, b.store, b.cipher)
		if err != nil {
			return domain.AppSettings{}, err
		}
		nextAI, err := validateAndMergeAIConfig(existingAI, *in.AI)
		if err != nil {
			return domain.AppSettings{}, err
		}
		if err := saveAIConfig(ctx, b.store, b.cipher, nextAI, now); err != nil {
			return domain.AppSettings{}, err
		}
		if existingAI.EnrichPaused && !nextAI.EnrichPaused && nextAI.Enabled && nextAI.EnrichEnabled && nextAI.Primary.Configured() {
			resumedAIEnrich = true
		}
	}

	if in.Telegram != nil {
		existingTG, err := loadTelegramConfig(ctx, b.store, b.cipher)
		if err != nil {
			return domain.AppSettings{}, err
		}
		nextTG, err := validateAndMergeTelegramConfig(existingTG, *in.Telegram)
		if err != nil {
			return domain.AppSettings{}, err
		}
		if err := saveTelegramConfig(ctx, b.store, b.cipher, nextTG, now); err != nil {
			return domain.AppSettings{}, err
		}
		reloadTelegram = true
	}

	if in.UI != nil {
		existingUI, err := b.loadUIPrefs(ctx)
		if err != nil {
			return domain.AppSettings{}, err
		}
		normalized, err := validateAndMergeUIPrefs(existingUI, *in.UI)
		if err != nil {
			return domain.AppSettings{}, err
		}
		raw, err := json.Marshal(normalized)
		if err != nil {
			return domain.AppSettings{}, fmt.Errorf("marshal ui_prefs: %w", err)
		}
		if err := b.store.UpsertAppSettingRaw(ctx, uiPrefsSettingKey, string(raw), now); err != nil {
			return domain.AppSettings{}, err
		}
	}

	if reloadSchedule && b.scheduler != nil {
		b.scheduler.ReloadSchedules()
	}
	if resumedAIEnrich && b.aiResumer != nil {
		_ = b.aiResumer.OnAIEnrichResumed(ctx)
	}
	if reloadTelegram && b.telegramReloader != nil {
		b.telegramReloader.Reload()
	}

	return b.GetSettings(ctx, principal)
}

// WebDAVCronSpec returns the current live WebDAV schedule state for the worker cron scheduler.
func (b *Backup) WebDAVCronSpec(ctx context.Context) (enabled bool, expr string, err error) {
	cfg, err := b.loadWebDAVConfig(ctx)
	if err != nil {
		return false, "", err
	}
	if !cfg.Enabled || strings.TrimSpace(cfg.URL) == "" || strings.TrimSpace(cfg.Username) == "" || cfg.Password == "" {
		return false, "", nil
	}
	cronExpr := strings.TrimSpace(cfg.Cron)
	if cronExpr == "" {
		cronExpr = domain.DefaultWebDAVCron
	}
	return true, cronExpr, nil
}

// ---------- Full Export (JSON / HTML / CSV) ----------

// FullExportArtifact carries rendered export bytes and download metadata.
type FullExportArtifact struct {
	Format      string
	ContentType string
	Filename    string
	Data        []byte
}

// ExportFull exports the library in the requested format ("json", "html", or "csv").
// All formats strictly exclude Sessions, API Tokens, admin credentials, and third-party secrets.
func (b *Backup) ExportFull(ctx context.Context, principal domain.Principal, format string) (FullExportArtifact, error) {
	if !principal.CanRead() {
		return FullExportArtifact{}, domain.ErrForbidden
	}
	fmtNorm := strings.ToLower(strings.TrimSpace(format))
	if fmtNorm == "" {
		fmtNorm = "json"
	}

	exp, err := b.store.ExportFullData(ctx)
	if err != nil {
		return FullExportArtifact{}, err
	}
	now := b.now().UTC()
	exp.ExportedAt = now
	tsTag := now.Format("20060102-150405")

	switch fmtNorm {
	case "json":
		raw, err := json.MarshalIndent(exp, "", "  ")
		if err != nil {
			return FullExportArtifact{}, fmt.Errorf("marshal full export json: %w", err)
		}
		raw = append(raw, '\n')
		return FullExportArtifact{
			Format:      "json",
			ContentType: "application/json; charset=utf-8",
			Filename:    "markhub-export-" + tsTag + ".json",
			Data:        raw,
		}, nil

	case "html":
		raw := renderNetscapeBookmarksHTML(exp)
		return FullExportArtifact{
			Format:      "html",
			ContentType: "text/html; charset=utf-8",
			Filename:    "markhub-bookmarks-" + tsTag + ".html",
			Data:        raw,
		}, nil

	case "csv":
		raw, err := renderBookmarksCSV(exp)
		if err != nil {
			return FullExportArtifact{}, err
		}
		return FullExportArtifact{
			Format:      "csv",
			ContentType: "text/csv; charset=utf-8",
			Filename:    "markhub-bookmarks-" + tsTag + ".csv",
			Data:        raw,
		}, nil

	default:
		return FullExportArtifact{}, fmt.Errorf("%w: unsupported export format %q (must be json, html, or csv)", domain.ErrInvalidInput, format)
	}
}

// ---------- Empty-DB Atomic Restore (Web Session only) ----------

// RestoreFullJSON validates a versioned FullExport JSON payload and atomically restores it
// into an empty library, rebuilding items_search and items_fts inside the same transaction.
func (b *Backup) RestoreFullJSON(ctx context.Context, principal domain.Principal, rawJSON []byte) (domain.RestoreReport, error) {
	if !principal.IsWebSession() {
		return domain.RestoreReport{}, domain.ErrForbidden
	}
	if len(bytes.TrimSpace(rawJSON)) == 0 {
		return domain.RestoreReport{}, fmt.Errorf("%w: restore payload is empty", domain.ErrInvalidInput)
	}

	var exp domain.FullExport
	if err := json.Unmarshal(rawJSON, &exp); err != nil {
		return domain.RestoreReport{}, fmt.Errorf("%w: invalid export JSON: %w", domain.ErrInvalidInput, err)
	}
	return b.RestoreFullExport(ctx, principal, exp)
}

// RestoreFullExport validates a parsed FullExport and restores it atomically into an empty library.
func (b *Backup) RestoreFullExport(ctx context.Context, principal domain.Principal, exp domain.FullExport) (domain.RestoreReport, error) {
	if !principal.IsWebSession() {
		return domain.RestoreReport{}, domain.ErrForbidden
	}
	now := b.now().UTC()
	validated, err := validateAndOrderFullExport(exp, now)
	if err != nil {
		return domain.RestoreReport{}, err
	}
	return b.store.RestoreFullData(ctx, validated, now)
}

// ---------- SQLite Hot Backup + tar.gz Archive ----------

// BuiltBackupArchive describes a generated .tar.gz archive on local temp disk.
type BuiltBackupArchive struct {
	Filename    string
	ArchivePath string
	SizeBytes   int64
	Manifest    domain.BackupArchiveManifest
}

// BuildBackupArchive creates an online SQLite snapshot via VACUUM INTO plus a secret-free
// versioned export.json and manifest.json, then packs them into markhub-backup-YYYYMMDD-HHMMSS.tar.gz
// inside tmpDir (explicitly excluding ./data/thumbnails/).
func (b *Backup) BuildBackupArchive(ctx context.Context, tmpDir string, at time.Time) (BuiltBackupArchive, error) {
	atUTC := at.UTC()
	filename := backupFilenamePrefix + atUTC.Format("20060102-150405") + backupFilenameSuffix

	dbPath := filepath.Join(tmpDir, "markhub.db")
	if err := b.store.VacuumInto(ctx, dbPath); err != nil {
		return BuiltBackupArchive{}, err
	}
	dbStat, err := os.Stat(dbPath)
	if err != nil {
		return BuiltBackupArchive{}, fmt.Errorf("stat vacuumed sqlite db: %w", err)
	}

	exp, err := b.store.ExportFullData(ctx)
	if err != nil {
		return BuiltBackupArchive{}, fmt.Errorf("export full data for archive: %w", err)
	}
	exp.ExportedAt = atUTC
	exportBytes, err := json.MarshalIndent(exp, "", "  ")
	if err != nil {
		return BuiltBackupArchive{}, fmt.Errorf("marshal archive export.json: %w", err)
	}
	exportBytes = append(exportBytes, '\n')

	manifest := domain.BackupArchiveManifest{
		SchemaVersion:       domain.FullExportSchemaVersion,
		CreatedAt:           atUTC,
		StructureVersion:    exp.StructureVersion,
		ItemCount:           len(exp.Items),
		FolderCount:         len(exp.Folders),
		TagCount:            len(exp.Tags),
		SmartListCount:      len(exp.SmartLists),
		SnapshotCount:       len(exp.StructureSnapshots),
		TombstoneCount:      len(exp.Tombstones),
		DBSizeBytes:         dbStat.Size(),
		ExportJSONSizeBytes: int64(len(exportBytes)),
		IncludesThumbnails:  false,
	}
	manifestBytes, err := json.MarshalIndent(manifest, "", "  ")
	if err != nil {
		return BuiltBackupArchive{}, fmt.Errorf("marshal archive manifest.json: %w", err)
	}
	manifestBytes = append(manifestBytes, '\n')

	archivePath := filepath.Join(tmpDir, filename)
	if err := writeBackupTarGz(archivePath, atUTC, manifestBytes, exportBytes, dbPath, dbStat.Size()); err != nil {
		return BuiltBackupArchive{}, err
	}
	archiveStat, err := os.Stat(archivePath)
	if err != nil {
		return BuiltBackupArchive{}, fmt.Errorf("stat backup archive: %w", err)
	}

	return BuiltBackupArchive{
		Filename:    filename,
		ArchivePath: archivePath,
		SizeBytes:   archiveStat.Size(),
		Manifest:    manifest,
	}, nil
}

// ---------- WebDAV Backup Orchestration & History ----------

// EnqueueManualWebDAVBackup validates WebDAV configuration and queues a manual backup_webdav job
// (Web Session only). If a backup job is already queued or running, returns that in-flight run.
func (b *Backup) EnqueueManualWebDAVBackup(ctx context.Context, principal domain.Principal) (domain.WebDAVBackupRun, error) {
	if !principal.IsWebSession() {
		return domain.WebDAVBackupRun{}, domain.ErrForbidden
	}
	if b.jobs == nil || b.webdav == nil {
		return domain.WebDAVBackupRun{}, fmt.Errorf("%w: webdav backup service is unavailable", domain.ErrConflict)
	}
	cfg, err := b.loadWebDAVConfig(ctx)
	if err != nil {
		return domain.WebDAVBackupRun{}, err
	}
	if err := requireWebDAVCredentials(cfg); err != nil {
		return domain.WebDAVBackupRun{}, err
	}

	if existing, found, err := b.store.FindPendingJobByKind(ctx, domain.JobKindBackupWebDAV); err != nil {
		return domain.WebDAVBackupRun{}, err
	} else if found {
		return mapBackupJobToRun(existing), nil
	}

	job, err := b.jobs.Enqueue(ctx, domain.JobKindBackupWebDAV, domain.WebDAVBackupPayload{
		Trigger: domain.BackupTriggerManual,
	}, backupJobMaxAttempts)
	if err != nil {
		return domain.WebDAVBackupRun{}, err
	}
	return mapBackupJobToRun(job), nil
}

// EnqueueScheduledWebDAVBackup enqueues a deduplicated scheduled backup_webdav job for scheduledAt.
func (b *Backup) EnqueueScheduledWebDAVBackup(ctx context.Context, scheduledAt time.Time) (string, error) {
	if b.jobs == nil || b.webdav == nil {
		return "", nil
	}
	cfg, err := b.loadWebDAVConfig(ctx)
	if err != nil {
		return "", err
	}
	if !cfg.Enabled || !hasWebDAVCredentials(cfg) {
		return "", nil
	}
	ts := scheduledAt.UTC()
	id, _, err := b.jobs.EnqueueUnique(ctx, domain.JobKindBackupWebDAV, domain.WebDAVBackupPayload{
		Trigger:     domain.BackupTriggerScheduled,
		ScheduledAt: &ts,
	}, backupJobMaxAttempts)
	return id, err
}

// ProcessWebDAVBackupJob is the worker handler for domain.JobKindBackupWebDAV.
func (b *Backup) ProcessWebDAVBackupJob(ctx context.Context, job domain.Job) (string, error) {
	var payload domain.WebDAVBackupPayload
	if strings.TrimSpace(job.PayloadJSON) != "" && strings.TrimSpace(job.PayloadJSON) != "{}" {
		if err := json.Unmarshal([]byte(job.PayloadJSON), &payload); err != nil {
			return "", fmt.Errorf("%w: decode webdav backup job payload: %w", domain.ErrPermanent, err)
		}
	}
	if payload.Trigger == "" {
		payload.Trigger = domain.BackupTriggerManual
	}
	res, err := b.RunWebDAVBackupNow(ctx, payload.Trigger)
	if err != nil {
		return "", err
	}
	raw, err := json.Marshal(res)
	if err != nil {
		return "", fmt.Errorf("marshal webdav backup result: %w", err)
	}
	return string(raw), nil
}

// RunWebDAVBackupNow builds a fresh .tar.gz archive, uploads it to the configured WebDAV folder,
// lists remote markhub-backup-*.tar.gz archives, and deletes excess archives beyond RetentionCount.
func (b *Backup) RunWebDAVBackupNow(ctx context.Context, trigger domain.BackupTrigger) (domain.WebDAVBackupResult, error) {
	if b.webdav == nil {
		return domain.WebDAVBackupResult{}, fmt.Errorf("%w: webdav adapter not configured", domain.ErrPermanent)
	}
	cfg, err := b.loadWebDAVConfig(ctx)
	if err != nil {
		return domain.WebDAVBackupResult{}, fmt.Errorf("%w: load webdav config: %w", domain.ErrPermanent, err)
	}
	if err := requireWebDAVCredentials(cfg); err != nil {
		return domain.WebDAVBackupResult{}, fmt.Errorf("%w: %w", domain.ErrPermanent, err)
	}
	if trigger == "" {
		trigger = domain.BackupTriggerManual
	}

	started := b.now().UTC()
	tmpDir, err := os.MkdirTemp("", "markhub-webdav-backup-*")
	if err != nil {
		return domain.WebDAVBackupResult{}, fmt.Errorf("create temp backup dir: %w", err)
	}
	defer func() { _ = os.RemoveAll(tmpDir) }()

	built, err := b.BuildBackupArchive(ctx, tmpDir, started)
	if err != nil {
		return domain.WebDAVBackupResult{}, err
	}

	if err := b.webdav.EnsureDir(ctx, cfg); err != nil {
		return domain.WebDAVBackupResult{}, err
	}
	if err := b.webdav.UploadFile(ctx, cfg, built.Filename, built.ArchivePath); err != nil {
		return domain.WebDAVBackupResult{}, err
	}

	// List remote backup archives and prune oldest beyond retention_count.
	remoteFiles, err := b.webdav.List(ctx, cfg)
	if err != nil {
		return domain.WebDAVBackupResult{}, fmt.Errorf("list remote backups for retention pruning: %w", err)
	}

	retention := cfg.RetentionCount
	if retention <= 0 {
		retention = domain.DefaultWebDAVRetentionCount
	}

	candidates := make([]domain.WebDAVFile, 0, len(remoteFiles)+1)
	seenUploaded := false
	for _, rf := range remoteFiles {
		if !isMarkHubBackupArchive(rf.Name) {
			continue
		}
		if rf.Name == built.Filename {
			seenUploaded = true
		}
		candidates = append(candidates, rf)
	}
	if !seenUploaded {
		candidates = append(candidates, domain.WebDAVFile{
			Name:    built.Filename,
			Size:    built.SizeBytes,
			ModTime: started,
		})
	}

	// Sort newest-first by canonical UTC timestamp filename (tie-break by ModTime descending).
	sort.Slice(candidates, func(i, j int) bool {
		if candidates[i].Name != candidates[j].Name {
			return candidates[i].Name > candidates[j].Name
		}
		return candidates[i].ModTime.After(candidates[j].ModTime)
	})

	var pruned []string
	retained := len(candidates)
	if len(candidates) > retention {
		for _, old := range candidates[retention:] {
			if old.Name == built.Filename {
				continue
			}
			if err := b.webdav.Delete(ctx, cfg, old.Name); err != nil {
				return domain.WebDAVBackupResult{}, fmt.Errorf("prune expired backup %s: %w", old.Name, err)
			}
			pruned = append(pruned, old.Name)
			retained--
		}
	}

	completed := b.now().UTC()
	durationMS := completed.Sub(started).Milliseconds()
	if durationMS < 0 {
		durationMS = 0
	}

	return domain.WebDAVBackupResult{
		Trigger:             trigger,
		Filename:            built.Filename,
		RemotePath:          cfg.RemotePath,
		SizeBytes:           built.SizeBytes,
		DBSizeBytes:         built.Manifest.DBSizeBytes,
		ExportJSONSizeBytes: built.Manifest.ExportJSONSizeBytes,
		ItemCount:           built.Manifest.ItemCount,
		FolderCount:         built.Manifest.FolderCount,
		TagCount:            built.Manifest.TagCount,
		SnapshotCount:       built.Manifest.SnapshotCount,
		TombstoneCount:      built.Manifest.TombstoneCount,
		PrunedFiles:         pruned,
		RetainedCount:       retained,
		DurationMS:          durationMS,
		CompletedAt:         &completed,
	}, nil
}

// ListWebDAVBackupHistory returns recent backup_webdav runs and live schedule status (Web Session only).
func (b *Backup) ListWebDAVBackupHistory(ctx context.Context, principal domain.Principal, limit, offset int) (domain.WebDAVBackupHistory, error) {
	if !principal.IsWebSession() {
		return domain.WebDAVBackupHistory{}, domain.ErrForbidden
	}
	if limit <= 0 {
		limit = defaultBackupHistoryLim
	}
	if limit > maxBackupHistoryLim {
		limit = maxBackupHistoryLim
	}
	if offset < 0 {
		offset = 0
	}

	jobs, total, err := b.store.ListJobsByKind(ctx, domain.JobKindBackupWebDAV, limit, offset)
	if err != nil {
		return domain.WebDAVBackupHistory{}, err
	}
	cfg, err := b.loadWebDAVConfig(ctx)
	if err != nil {
		return domain.WebDAVBackupHistory{}, err
	}
	masked := b.maskWebDAVConfig(cfg)

	runs := make([]domain.WebDAVBackupRun, 0, len(jobs))
	for _, j := range jobs {
		runs = append(runs, mapBackupJobToRun(j))
	}

	return domain.WebDAVBackupHistory{
		Runs:           runs,
		Total:          total,
		Limit:          limit,
		Offset:         offset,
		Enabled:        masked.Enabled,
		Cron:           masked.Cron,
		RetentionCount: masked.RetentionCount,
		NextRunAt:      masked.NextRunAt,
	}, nil
}

// ---------- Settings Helpers ----------

func (b *Backup) loadProxyConfig(ctx context.Context) (domain.ProxyConfig, error) {
	raw, _, found, err := b.store.GetAppSettingRaw(ctx, proxyConfigSettingKey)
	if err != nil {
		return domain.ProxyConfig{}, err
	}
	if !found || strings.TrimSpace(raw) == "" {
		return domain.ProxyConfig{}, nil
	}
	var cfg domain.ProxyConfig
	if err := json.Unmarshal([]byte(raw), &cfg); err != nil {
		return domain.ProxyConfig{}, fmt.Errorf("decode proxy_config: %w", err)
	}
	return cfg, nil
}

func (b *Backup) loadUIPrefs(ctx context.Context) (domain.UIPrefs, error) {
	prefs := domain.DefaultUIPrefs()
	raw, _, found, err := b.store.GetAppSettingRaw(ctx, uiPrefsSettingKey)
	if err != nil {
		return domain.UIPrefs{}, err
	}
	if !found || strings.TrimSpace(raw) == "" {
		return prefs, nil
	}
	if err := json.Unmarshal([]byte(raw), &prefs); err != nil {
		return domain.UIPrefs{}, fmt.Errorf("decode ui_prefs: %w", err)
	}
	if prefs.Language == "" {
		prefs.Language = "system"
	}
	if prefs.Theme == "" {
		prefs.Theme = "system"
	}
	return prefs, nil
}

func (b *Backup) loadWebDAVConfig(ctx context.Context) (domain.WebDAVConfig, error) {
	def := domain.WebDAVConfig{
		Cron:           domain.DefaultWebDAVCron,
		RetentionCount: domain.DefaultWebDAVRetentionCount,
	}
	raw, _, found, err := b.store.GetAppSettingRaw(ctx, webdavConfigEncKey)
	if err != nil {
		return domain.WebDAVConfig{}, err
	}
	if !found || strings.TrimSpace(raw) == "" {
		return def, nil
	}
	if b.cipher == nil {
		return domain.WebDAVConfig{}, errors.New("secret cipher not configured for webdav_config_enc")
	}
	var env encryptedSettingEnvelope
	if err := json.Unmarshal([]byte(raw), &env); err != nil {
		return domain.WebDAVConfig{}, fmt.Errorf("decode webdav_config_enc envelope: %w", err)
	}
	ciphertext, err := base64.StdEncoding.DecodeString(env.CiphertextB64)
	if err != nil {
		return domain.WebDAVConfig{}, fmt.Errorf("decode webdav_config_enc base64: %w", err)
	}
	plain, err := b.cipher.Decrypt(ciphertext)
	if err != nil {
		return domain.WebDAVConfig{}, fmt.Errorf("decrypt webdav_config_enc: %w", err)
	}
	var cfg domain.WebDAVConfig
	if err := json.Unmarshal(plain, &cfg); err != nil {
		return domain.WebDAVConfig{}, fmt.Errorf("unmarshal decrypted webdav config: %w", err)
	}
	if strings.TrimSpace(cfg.Cron) == "" {
		cfg.Cron = domain.DefaultWebDAVCron
	}
	if cfg.RetentionCount <= 0 {
		cfg.RetentionCount = domain.DefaultWebDAVRetentionCount
	}
	return cfg, nil
}

func (b *Backup) saveWebDAVConfig(ctx context.Context, cfg domain.WebDAVConfig, now time.Time) error {
	if b.cipher == nil {
		return errors.New("secret cipher not configured for webdav_config_enc")
	}
	plain, err := json.Marshal(cfg) //nolint:gosec // Plaintext WebDAV config is immediately AES-256-GCM encrypted before persistence.
	if err != nil {
		return fmt.Errorf("marshal webdav config: %w", err)
	}
	ciphertext, err := b.cipher.Encrypt(plain)
	if err != nil {
		return fmt.Errorf("encrypt webdav config: %w", err)
	}
	envBytes, err := json.Marshal(encryptedSettingEnvelope{
		Version:       1,
		CiphertextB64: base64.StdEncoding.EncodeToString(ciphertext),
	})
	if err != nil {
		return fmt.Errorf("marshal webdav_config_enc envelope: %w", err)
	}
	return b.store.UpsertAppSettingRaw(ctx, webdavConfigEncKey, string(envBytes), now)
}

func (b *Backup) maskWebDAVConfig(cfg domain.WebDAVConfig) domain.WebDAVSettingsView {
	cronExpr := strings.TrimSpace(cfg.Cron)
	if cronExpr == "" {
		cronExpr = domain.DefaultWebDAVCron
	}
	retention := cfg.RetentionCount
	if retention <= 0 {
		retention = domain.DefaultWebDAVRetentionCount
	}
	var nextRun *time.Time
	if cfg.Enabled && requireWebDAVCredentials(cfg) == nil {
		if sched, err := domain.ParseCron(cronExpr); err == nil {
			if next, ok := sched.Next(b.now().In(b.cronLoc)); ok {
				nextUTC := next.UTC()
				nextRun = &nextUTC
			}
		}
	}
	return domain.WebDAVSettingsView{
		Enabled:        cfg.Enabled,
		URL:            cfg.URL,
		Username:       cfg.Username,
		PasswordSet:    cfg.Password != "",
		RemotePath:     cfg.RemotePath,
		Cron:           cronExpr,
		RetentionCount: retention,
		NextRunAt:      nextRun,
	}
}

func validateAndNormalizeProxyConfig(in domain.ProxyConfig) (domain.ProxyConfig, error) {
	out := domain.ProxyConfig{
		DefaultURL: strings.TrimSpace(in.DefaultURL),
	}
	if err := validateProxyEndpoint(out.DefaultURL, "default_url"); err != nil {
		return domain.ProxyConfig{}, err
	}
	if len(in.Scopes) > 0 {
		scopes := make(map[string]string, len(in.Scopes))
		for k, v := range in.Scopes {
			scope := domain.OutboundScope(strings.TrimSpace(k))
			if !scope.Valid() {
				return domain.ProxyConfig{}, fmt.Errorf("%w: unsupported proxy scope %q", domain.ErrInvalidInput, k)
			}
			val := strings.TrimSpace(v)
			if val == "" {
				continue
			}
			if err := validateProxyEndpoint(val, "scopes."+string(scope)); err != nil {
				return domain.ProxyConfig{}, err
			}
			scopes[string(scope)] = val
		}
		if len(scopes) > 0 {
			out.Scopes = scopes
		}
	}
	if len(in.NoProxy) > 0 {
		seen := make(map[string]struct{}, len(in.NoProxy))
		for _, raw := range in.NoProxy {
			item := strings.TrimSpace(raw)
			if item == "" {
				continue
			}
			key := strings.ToLower(item)
			if _, dup := seen[key]; dup {
				continue
			}
			seen[key] = struct{}{}
			out.NoProxy = append(out.NoProxy, item)
		}
	}
	return out, nil
}

func validateProxyEndpoint(raw, field string) error {
	if raw == "" || strings.EqualFold(raw, "direct") {
		return nil
	}
	u, err := url.Parse(raw)
	if err != nil {
		return fmt.Errorf("%w: invalid %s: %w", domain.ErrInvalidInput, field, err)
	}
	switch strings.ToLower(u.Scheme) {
	case "http", "https", "socks5", "socks5h":
	default:
		return fmt.Errorf("%w: %s must use http, https, socks5, socks5h, or direct", domain.ErrInvalidInput, field)
	}
	if strings.TrimSpace(u.Host) == "" {
		return fmt.Errorf("%w: %s must include a host", domain.ErrInvalidInput, field)
	}
	return nil
}

func validateAndMergeWebDAVConfig(existing domain.WebDAVConfig, in UpdateWebDAVSettingsInput) (domain.WebDAVConfig, error) {
	rawURL := strings.TrimSpace(in.URL)
	if rawURL != "" {
		u, err := url.Parse(rawURL)
		if err != nil {
			return domain.WebDAVConfig{}, fmt.Errorf("%w: invalid webdav url: %w", domain.ErrInvalidInput, err)
		}
		scheme := strings.ToLower(u.Scheme)
		if (scheme != "http" && scheme != "https") || strings.TrimSpace(u.Host) == "" {
			return domain.WebDAVConfig{}, fmt.Errorf("%w: webdav url must be a valid http or https URL", domain.ErrInvalidInput)
		}
		if u.User != nil {
			return domain.WebDAVConfig{}, fmt.Errorf("%w: webdav url must not embed credentials; use username and password fields", domain.ErrInvalidInput)
		}
	}

	remotePath, err := normalizeWebDAVRemotePath(in.RemotePath)
	if err != nil {
		return domain.WebDAVConfig{}, err
	}

	cronExpr := strings.TrimSpace(in.Cron)
	if cronExpr == "" {
		if existing.Cron != "" {
			cronExpr = existing.Cron
		} else {
			cronExpr = domain.DefaultWebDAVCron
		}
	}
	if _, err := domain.ParseCron(cronExpr); err != nil {
		return domain.WebDAVConfig{}, err
	}

	retention := in.RetentionCount
	if retention < 0 || retention > domain.MaxWebDAVRetentionCount {
		return domain.WebDAVConfig{}, fmt.Errorf("%w: retention_count must be between 1 and %d", domain.ErrInvalidInput, domain.MaxWebDAVRetentionCount)
	}
	if retention == 0 {
		if existing.RetentionCount > 0 {
			retention = existing.RetentionCount
		} else {
			retention = domain.DefaultWebDAVRetentionCount
		}
	}

	password := existing.Password
	if in.ClearPassword {
		password = ""
	} else if in.Password != nil && *in.Password != "" {
		password = *in.Password
	}

	out := domain.WebDAVConfig{
		Enabled:        in.Enabled,
		URL:            rawURL,
		Username:       strings.TrimSpace(in.Username),
		Password:       password,
		RemotePath:     remotePath,
		Cron:           cronExpr,
		RetentionCount: retention,
	}
	if out.Enabled {
		if err := requireWebDAVCredentials(out); err != nil {
			return domain.WebDAVConfig{}, err
		}
	}
	return out, nil
}

func normalizeWebDAVRemotePath(raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" || trimmed == "/" {
		return "", nil
	}
	var segs []string
	for _, seg := range strings.Split(trimmed, "/") {
		seg = strings.TrimSpace(seg)
		if seg == "" || seg == "." {
			continue
		}
		if seg == ".." {
			return "", fmt.Errorf("%w: webdav remote_path must not contain '..'", domain.ErrInvalidInput)
		}
		segs = append(segs, seg)
	}
	if len(segs) == 0 {
		return "", nil
	}
	return "/" + strings.Join(segs, "/"), nil
}

func hasWebDAVCredentials(cfg domain.WebDAVConfig) bool {
	return strings.TrimSpace(cfg.URL) != "" && strings.TrimSpace(cfg.Username) != "" && cfg.Password != ""
}

func requireWebDAVCredentials(cfg domain.WebDAVConfig) error {
	if strings.TrimSpace(cfg.URL) == "" {
		return fmt.Errorf("%w: webdav url is required", domain.ErrInvalidInput)
	}
	if strings.TrimSpace(cfg.Username) == "" {
		return fmt.Errorf("%w: webdav username is required", domain.ErrInvalidInput)
	}
	if cfg.Password == "" {
		return fmt.Errorf("%w: webdav password is required", domain.ErrInvalidInput)
	}
	return nil
}

func validateAndMergeUIPrefs(existing, in domain.UIPrefs) (domain.UIPrefs, error) {
	lang := strings.TrimSpace(in.Language)
	if lang == "" {
		lang = existing.Language
	}
	if lang == "" {
		lang = "system"
	}
	switch lang {
	case "system", "zh-CN", "en":
	default:
		return domain.UIPrefs{}, fmt.Errorf("%w: ui.language must be one of system, zh-CN, en", domain.ErrInvalidInput)
	}

	theme := strings.TrimSpace(in.Theme)
	if theme == "" {
		theme = existing.Theme
	}
	if theme == "" {
		theme = "system"
	}
	switch theme {
	case "system", "light", "dark":
	default:
		return domain.UIPrefs{}, fmt.Errorf("%w: ui.theme must be one of system, light, dark", domain.ErrInvalidInput)
	}

	return domain.UIPrefs{
		Language: lang,
		Theme:    theme,
	}, nil
}

// ---------- Full Restore Validation & Topological Ordering ----------

func validateAndOrderFullExport(exp domain.FullExport, now time.Time) (domain.FullExport, error) {
	if exp.SchemaVersion != domain.FullExportSchemaVersion {
		return domain.FullExport{}, fmt.Errorf("%w: unsupported export schema_version %d (expected %d)",
			domain.ErrInvalidInput, exp.SchemaVersion, domain.FullExportSchemaVersion)
	}
	if exp.StructureVersion < 0 {
		return domain.FullExport{}, fmt.Errorf("%w: structure_version must be >= 0", domain.ErrInvalidInput)
	}
	if exp.StructureVersion == 0 {
		exp.StructureVersion = 1
	}

	orderedFolders, folderIDs, err := validateAndOrderFolders(exp.Folders, now)
	if err != nil {
		return domain.FullExport{}, err
	}
	orderedTags, tagIDs, err := validateAndOrderTags(exp.Tags, now)
	if err != nil {
		return domain.FullExport{}, err
	}
	orderedSmartLists, err := validateAndOrderSmartLists(exp.SmartLists, now)
	if err != nil {
		return domain.FullExport{}, err
	}
	validatedItems, err := validateExportItems(exp.Items, folderIDs, tagIDs, now)
	if err != nil {
		return domain.FullExport{}, err
	}
	validatedTombstones, err := validateExportTombstones(exp.Tombstones, now)
	if err != nil {
		return domain.FullExport{}, err
	}
	validatedSnapshots, err := validateExportSnapshots(exp.StructureSnapshots, now)
	if err != nil {
		return domain.FullExport{}, err
	}
	var validatedStartPage *domain.StartPageConfig
	if exp.StartPage != nil {
		normSP, err := ValidateAndNormalizeStartPageConfig(*exp.StartPage)
		if err != nil {
			return domain.FullExport{}, fmt.Errorf("%w: start_page: %w", domain.ErrInvalidInput, err)
		}
		validatedStartPage = &normSP
	}

	exp.Folders = orderedFolders
	exp.Tags = orderedTags
	exp.SmartLists = orderedSmartLists
	exp.Items = validatedItems
	exp.Tombstones = validatedTombstones
	exp.StructureSnapshots = validatedSnapshots
	exp.StartPage = validatedStartPage
	return exp, nil
}

func validateAndOrderFolders(in []domain.ExportFolder, now time.Time) ([]domain.ExportFolder, map[string]struct{}, error) {
	byID := make(map[string]domain.ExportFolder, len(in))
	siblingNames := make(map[string]struct{}, len(in))
	for _, f := range in {
		f.ID = strings.TrimSpace(f.ID)
		f.Name = strings.TrimSpace(f.Name)
		if f.ID == "" || f.Name == "" {
			return nil, nil, fmt.Errorf("%w: folder id and name are required", domain.ErrInvalidInput)
		}
		if _, dup := byID[f.ID]; dup {
			return nil, nil, fmt.Errorf("%w: duplicate folder id %q", domain.ErrInvalidInput, f.ID)
		}
		if f.ParentID != nil {
			p := strings.TrimSpace(*f.ParentID)
			if p == "" {
				f.ParentID = nil
			} else {
				f.ParentID = &p
			}
		}
		if f.CreatedAt.IsZero() {
			f.CreatedAt = now
		}
		if f.UpdatedAt.IsZero() {
			f.UpdatedAt = f.CreatedAt
		}
		parentKey := ""
		if f.ParentID != nil {
			parentKey = *f.ParentID
		}
		sibKey := parentKey + "\x00" + f.Name
		if _, dup := siblingNames[sibKey]; dup {
			return nil, nil, fmt.Errorf("%w: duplicate sibling folder name %q", domain.ErrInvalidInput, f.Name)
		}
		siblingNames[sibKey] = struct{}{}
		byID[f.ID] = f
	}

	// Verify parent references and topological order (parents before children, cycle-free).
	state := make(map[string]int, len(byID)) // 0=unvisited, 1=visiting, 2=done
	ordered := make([]domain.ExportFolder, 0, len(in))
	var visit func(id string) error
	visit = func(id string) error {
		switch state[id] {
		case 2:
			return nil
		case 1:
			return fmt.Errorf("%w: cycle detected in folder hierarchy at %q", domain.ErrInvalidInput, id)
		}
		state[id] = 1
		f := byID[id]
		if f.ParentID != nil {
			if _, ok := byID[*f.ParentID]; !ok {
				return fmt.Errorf("%w: folder %q references unknown parent %q", domain.ErrInvalidInput, id, *f.ParentID)
			}
			if err := visit(*f.ParentID); err != nil {
				return err
			}
		}
		state[id] = 2
		ordered = append(ordered, f)
		return nil
	}
	for _, f := range in {
		if err := visit(strings.TrimSpace(f.ID)); err != nil {
			return nil, nil, err
		}
	}

	ids := make(map[string]struct{}, len(ordered))
	for _, f := range ordered {
		ids[f.ID] = struct{}{}
	}
	return ordered, ids, nil
}

func validateAndOrderTags(in []domain.ExportTag, now time.Time) ([]domain.ExportTag, map[string]struct{}, error) {
	byID := make(map[string]domain.ExportTag, len(in))
	nameSet := make(map[string]string, len(in))
	aliasOwner := make(map[string]string)

	for _, t := range in {
		t.ID = strings.TrimSpace(t.ID)
		t.Name = strings.TrimSpace(t.Name)
		t.LegacyNameZH = strings.TrimSpace(t.LegacyNameZH)
		if t.ID == "" || t.Name == "" || utf8.RuneCountInString(t.Name) > 128 {
			return nil, nil, fmt.Errorf("%w: tag id and name (1..128 chars) are required", domain.ErrInvalidInput)
		}
		if !t.Status.Valid() {
			return nil, nil, fmt.Errorf("%w: invalid tag status %q on %q", domain.ErrInvalidInput, t.Status, t.ID)
		}
		if _, dup := byID[t.ID]; dup {
			return nil, nil, fmt.Errorf("%w: duplicate tag id %q", domain.ErrInvalidInput, t.ID)
		}
		nameNorm := strings.ToLower(t.Name)
		if prevID, dup := nameSet[nameNorm]; dup {
			return nil, nil, fmt.Errorf("%w: duplicate tag name %q (%s and %s)", domain.ErrInvalidInput, t.Name, prevID, t.ID)
		}
		nameSet[nameNorm] = t.ID

		if t.ParentID != nil {
			p := strings.TrimSpace(*t.ParentID)
			if p == "" {
				t.ParentID = nil
			} else {
				t.ParentID = &p
			}
		}
		if t.CreatedAt.IsZero() {
			t.CreatedAt = now
		}
		if t.UpdatedAt.IsZero() {
			t.UpdatedAt = t.CreatedAt
		}

		cleanAliases := make([]string, 0, len(t.Aliases))
		seenLocal := make(map[string]struct{}, len(t.Aliases))
		for _, rawAlias := range t.Aliases {
			a := strings.TrimSpace(rawAlias)
			if a == "" {
				continue
			}
			if utf8.RuneCountInString(a) > 128 {
				return nil, nil, fmt.Errorf("%w: tag alias %q on %s exceeds 128 characters", domain.ErrInvalidInput, a, t.ID)
			}
			aNorm := strings.ToLower(a)
			if aNorm == nameNorm {
				continue
			}
			if _, dup := seenLocal[aNorm]; dup {
				continue
			}
			if prev, dup := aliasOwner[aNorm]; dup && prev != t.ID {
				return nil, nil, fmt.Errorf("%w: duplicate tag alias %q across %s and %s", domain.ErrInvalidInput, a, prev, t.ID)
			}
			seenLocal[aNorm] = struct{}{}
			aliasOwner[aNorm] = t.ID
			cleanAliases = append(cleanAliases, a)
		}
		t.Aliases = cleanAliases
		byID[t.ID] = t
	}

	for aliasNorm, ownerID := range aliasOwner {
		if otherID, exists := nameSet[aliasNorm]; exists && otherID != ownerID {
			return nil, nil, fmt.Errorf("%w: tag alias %q on %s collides with tag name on %s", domain.ErrInvalidInput, aliasNorm, ownerID, otherID)
		}
	}

	// Fold distinct, non-colliding legacy name_zh values from pre-v0.4 export.json backups
	// (formal tags first, then oldest created_at, then id) so legacy restores never fail on duplicate name_zh.
	legacyFoldOrder := make([]string, 0, len(byID))
	for id := range byID {
		legacyFoldOrder = append(legacyFoldOrder, id)
	}
	slices.SortFunc(legacyFoldOrder, func(a, b string) int {
		ta, tb := byID[a], byID[b]
		if ta.Status != tb.Status {
			if ta.Status == domain.TagStatusFormal {
				return -1
			}
			return 1
		}
		if !ta.CreatedAt.Equal(tb.CreatedAt) {
			if ta.CreatedAt.Before(tb.CreatedAt) {
				return -1
			}
			return 1
		}
		return strings.Compare(ta.ID, tb.ID)
	})
	for _, id := range legacyFoldOrder {
		t := byID[id]
		zh := t.LegacyNameZH
		t.LegacyNameZH = ""
		if zh != "" && utf8.RuneCountInString(zh) <= 128 {
			zhNorm := strings.ToLower(zh)
			_, takenByName := nameSet[zhNorm]
			_, takenByAlias := aliasOwner[zhNorm]
			if !takenByName && !takenByAlias {
				aliasOwner[zhNorm] = t.ID
				t.Aliases = append(t.Aliases, zh)
			}
		}
		byID[id] = t
	}

	// Enforce shallow 2-level faceting and parent existence; order roots before children.
	roots := make([]domain.ExportTag, 0, len(in))
	children := make([]domain.ExportTag, 0)
	for _, raw := range in {
		t := byID[strings.TrimSpace(raw.ID)]
		if t.ParentID == nil {
			roots = append(roots, t)
			continue
		}
		if *t.ParentID == t.ID {
			return nil, nil, fmt.Errorf("%w: tag %q cannot be its own parent", domain.ErrInvalidInput, t.ID)
		}
		parent, ok := byID[*t.ParentID]
		if !ok {
			return nil, nil, fmt.Errorf("%w: tag %q references unknown parent %q", domain.ErrInvalidInput, t.ID, *t.ParentID)
		}
		if parent.ParentID != nil {
			return nil, nil, fmt.Errorf("%w: tag %q exceeds maximum 2-level nesting depth", domain.ErrInvalidInput, t.ID)
		}
		children = append(children, t)
	}

	ordered := make([]domain.ExportTag, 0, len(in))
	ordered = append(ordered, roots...)
	ordered = append(ordered, children...)

	ids := make(map[string]struct{}, len(ordered))
	for _, t := range ordered {
		ids[t.ID] = struct{}{}
	}
	return ordered, ids, nil
}

func validateAndOrderSmartLists(in []domain.ExportSmartList, now time.Time) ([]domain.ExportSmartList, error) {
	byID := make(map[string]domain.ExportSmartList, len(in))
	for _, sl := range in {
		sl.ID = strings.TrimSpace(sl.ID)
		sl.Name = strings.TrimSpace(sl.Name)
		if sl.ID == "" || sl.Name == "" {
			return nil, fmt.Errorf("%w: smartlist id and name are required", domain.ErrInvalidInput)
		}
		if _, dup := byID[sl.ID]; dup {
			return nil, fmt.Errorf("%w: duplicate smartlist id %q", domain.ErrInvalidInput, sl.ID)
		}
		if sl.ParentID != nil {
			p := strings.TrimSpace(*sl.ParentID)
			if p == "" {
				sl.ParentID = nil
			} else {
				sl.ParentID = &p
			}
		}
		if sl.ViewMode == "" {
			sl.ViewMode = "list"
		}
		switch sl.ViewMode {
		case "list", "card", "table":
		default:
			return nil, fmt.Errorf("%w: invalid smartlist view_mode %q on %q", domain.ErrInvalidInput, sl.ViewMode, sl.ID)
		}
		if sl.SortBy == "" {
			sl.SortBy = "created_at"
		}
		if sl.SortDir == "" {
			sl.SortDir = "desc"
		}
		if strings.TrimSpace(sl.QueryASTJSON) == "" || !json.Valid([]byte(sl.QueryASTJSON)) {
			return nil, fmt.Errorf("%w: invalid smartlist query_ast_json on %q", domain.ErrInvalidInput, sl.ID)
		}
		if sl.CreatedAt.IsZero() {
			sl.CreatedAt = now
		}
		if sl.UpdatedAt.IsZero() {
			sl.UpdatedAt = sl.CreatedAt
		}
		byID[sl.ID] = sl
	}

	state := make(map[string]int, len(byID))
	ordered := make([]domain.ExportSmartList, 0, len(in))
	var visit func(id string) error
	visit = func(id string) error {
		switch state[id] {
		case 2:
			return nil
		case 1:
			return fmt.Errorf("%w: cycle detected in smartlist hierarchy at %q", domain.ErrInvalidInput, id)
		}
		state[id] = 1
		sl := byID[id]
		if sl.ParentID != nil {
			if _, ok := byID[*sl.ParentID]; !ok {
				return fmt.Errorf("%w: smartlist %q references unknown parent %q", domain.ErrInvalidInput, id, *sl.ParentID)
			}
			if err := visit(*sl.ParentID); err != nil {
				return err
			}
		}
		state[id] = 2
		ordered = append(ordered, sl)
		return nil
	}
	for _, sl := range in {
		if err := visit(strings.TrimSpace(sl.ID)); err != nil {
			return nil, err
		}
	}
	return ordered, nil
}

func validateExportItems(in []domain.ExportItem, folderIDs, tagIDs map[string]struct{}, now time.Time) ([]domain.ExportItem, error) {
	seenIDs := make(map[string]struct{}, len(in))
	activeCanonical := make(map[string]string, len(in))
	activeExt := make(map[string]string)

	out := make([]domain.ExportItem, 0, len(in))
	for _, it := range in {
		it.ID = strings.TrimSpace(it.ID)
		it.URL = strings.TrimSpace(it.URL)
		it.CanonicalKey = strings.TrimSpace(it.CanonicalKey)
		it.Platform = strings.TrimSpace(it.Platform)
		if it.ID == "" || it.URL == "" || it.CanonicalKey == "" || it.Platform == "" {
			return nil, fmt.Errorf("%w: item requires non-empty id, url, canonical_key, and platform", domain.ErrInvalidInput)
		}
		if _, dup := seenIDs[it.ID]; dup {
			return nil, fmt.Errorf("%w: duplicate item id %q", domain.ErrInvalidInput, it.ID)
		}
		seenIDs[it.ID] = struct{}{}

		if !it.Kind.Valid() {
			return nil, fmt.Errorf("%w: invalid item kind %q on %q", domain.ErrInvalidInput, it.Kind, it.ID)
		}
		if !it.CaptureChannel.Valid() {
			return nil, fmt.Errorf("%w: invalid capture_channel %q on %q", domain.ErrInvalidInput, it.CaptureChannel, it.ID)
		}
		if strings.TrimSpace(it.OriginalTitle) == "" {
			it.OriginalTitle = it.Title
		}
		if strings.TrimSpace(it.MetaJSON) == "" {
			it.MetaJSON = "{}"
		} else if !json.Valid([]byte(it.MetaJSON)) {
			return nil, fmt.Errorf("%w: invalid meta_json on item %q", domain.ErrInvalidInput, it.ID)
		}
		if it.FolderID != nil {
			fid := strings.TrimSpace(*it.FolderID)
			if fid == "" {
				it.FolderID = nil
			} else {
				if _, ok := folderIDs[fid]; !ok {
					return nil, fmt.Errorf("%w: item %q references unknown folder %q", domain.ErrInvalidInput, it.ID, fid)
				}
				it.FolderID = &fid
			}
		}
		if it.ExternalID != nil {
			ext := strings.TrimSpace(*it.ExternalID)
			if ext == "" {
				it.ExternalID = nil
			} else {
				it.ExternalID = &ext
			}
		}
		cleanTagIDs := make([]string, 0, len(it.TagIDs))
		for _, tid := range it.TagIDs {
			tid = strings.TrimSpace(tid)
			if tid == "" {
				continue
			}
			if _, ok := tagIDs[tid]; !ok {
				return nil, fmt.Errorf("%w: item %q references unknown tag %q", domain.ErrInvalidInput, it.ID, tid)
			}
			cleanTagIDs = append(cleanTagIDs, tid)
		}
		slices.Sort(cleanTagIDs)
		it.TagIDs = slices.Compact(cleanTagIDs)

		if it.DeletedAt == nil {
			if prev, dup := activeCanonical[it.CanonicalKey]; dup {
				return nil, fmt.Errorf("%w: duplicate active canonical_key %q (%s and %s)", domain.ErrInvalidInput, it.CanonicalKey, prev, it.ID)
			}
			activeCanonical[it.CanonicalKey] = it.ID
			if it.ExternalID != nil {
				extKey := it.Platform + "\x00" + *it.ExternalID
				if prev, dup := activeExt[extKey]; dup {
					return nil, fmt.Errorf("%w: duplicate active (platform, external_id) (%s, %s) on %s and %s",
						domain.ErrInvalidInput, it.Platform, *it.ExternalID, prev, it.ID)
				}
				activeExt[extKey] = it.ID
			}
		}
		if it.CreatedAt.IsZero() {
			it.CreatedAt = now
		}
		if it.UpdatedAt.IsZero() {
			it.UpdatedAt = it.CreatedAt
		}
		out = append(out, it)
	}
	return out, nil
}

func validateExportTombstones(in []domain.ExportTombstone, now time.Time) ([]domain.ExportTombstone, error) {
	seenIDs := make(map[string]struct{}, len(in))
	seenCanonical := make(map[string]struct{}, len(in))
	seenExt := make(map[string]struct{})
	out := make([]domain.ExportTombstone, 0, len(in))

	for _, tb := range in {
		tb.ID = strings.TrimSpace(tb.ID)
		tb.CanonicalKey = strings.TrimSpace(tb.CanonicalKey)
		tb.Platform = strings.TrimSpace(tb.Platform)
		if tb.ID == "" || tb.CanonicalKey == "" || tb.Platform == "" {
			return nil, fmt.Errorf("%w: tombstone requires non-empty id, canonical_key, and platform", domain.ErrInvalidInput)
		}
		if _, dup := seenIDs[tb.ID]; dup {
			return nil, fmt.Errorf("%w: duplicate tombstone id %q", domain.ErrInvalidInput, tb.ID)
		}
		seenIDs[tb.ID] = struct{}{}
		if _, dup := seenCanonical[tb.CanonicalKey]; dup {
			return nil, fmt.Errorf("%w: duplicate tombstone canonical_key %q", domain.ErrInvalidInput, tb.CanonicalKey)
		}
		seenCanonical[tb.CanonicalKey] = struct{}{}
		if tb.ExternalID != nil {
			ext := strings.TrimSpace(*tb.ExternalID)
			if ext == "" {
				tb.ExternalID = nil
			} else {
				extKey := tb.Platform + "\x00" + ext
				if _, dup := seenExt[extKey]; dup {
					return nil, fmt.Errorf("%w: duplicate tombstone external_id (%s, %s)", domain.ErrInvalidInput, tb.Platform, ext)
				}
				seenExt[extKey] = struct{}{}
				tb.ExternalID = &ext
			}
		}
		if tb.DeletedAt.IsZero() {
			tb.DeletedAt = now
		}
		out = append(out, tb)
	}
	return out, nil
}

func validateExportSnapshots(in []domain.ExportStructureSnapshot, now time.Time) ([]domain.ExportStructureSnapshot, error) {
	seenIDs := make(map[string]struct{}, len(in))
	out := make([]domain.ExportStructureSnapshot, 0, len(in))
	for _, sn := range in {
		sn.ID = strings.TrimSpace(sn.ID)
		sn.Label = strings.TrimSpace(sn.Label)
		if sn.ID == "" {
			return nil, fmt.Errorf("%w: structure_snapshot id is required", domain.ErrInvalidInput)
		}
		if _, dup := seenIDs[sn.ID]; dup {
			return nil, fmt.Errorf("%w: duplicate structure_snapshot id %q", domain.ErrInvalidInput, sn.ID)
		}
		seenIDs[sn.ID] = struct{}{}
		if !sn.Trigger.Valid() {
			return nil, fmt.Errorf("%w: invalid structure_snapshot trigger %q on %q", domain.ErrInvalidInput, sn.Trigger, sn.ID)
		}
		if len(sn.PayloadGzip) == 0 {
			return nil, fmt.Errorf("%w: structure_snapshot %q missing payload_gzip", domain.ErrInvalidInput, sn.ID)
		}
		if err := verifySnapshotGzipPayload(sn.PayloadGzip); err != nil {
			return nil, fmt.Errorf("%w: structure_snapshot %q invalid payload_gzip: %w", domain.ErrInvalidInput, sn.ID, err)
		}
		if sn.CreatedAt.IsZero() {
			sn.CreatedAt = now
		}
		out = append(out, sn)
	}
	return out, nil
}

func verifySnapshotGzipPayload(gzBytes []byte) error {
	zr, err := gzip.NewReader(bytes.NewReader(gzBytes))
	if err != nil {
		return err
	}
	defer func() { _ = zr.Close() }()

	raw, err := io.ReadAll(io.LimitReader(zr, maxSnapshotDecompressed+1))
	if err != nil {
		return err
	}
	if int64(len(raw)) > maxSnapshotDecompressed {
		return fmt.Errorf("decompressed payload exceeds %d bytes", maxSnapshotDecompressed)
	}
	var payload domain.SnapshotPayload
	if err := json.Unmarshal(raw, &payload); err != nil {
		return err
	}
	return nil
}

// ---------- Archive Packing Helpers ----------

func writeBackupTarGz(archivePath string, modTime time.Time, manifestBytes, exportBytes []byte, dbPath string, dbSize int64) (retErr error) {
	outFile, err := os.OpenFile(archivePath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600) //nolint:gosec // controlled temp path
	if err != nil {
		return fmt.Errorf("create backup archive %s: %w", archivePath, err)
	}
	defer func() {
		if closeErr := outFile.Close(); closeErr != nil && retErr == nil {
			retErr = fmt.Errorf("close backup archive: %w", closeErr)
		}
	}()

	gzw, err := gzip.NewWriterLevel(outFile, gzip.DefaultCompression)
	if err != nil {
		return fmt.Errorf("init gzip writer: %w", err)
	}
	defer func() {
		if closeErr := gzw.Close(); closeErr != nil && retErr == nil {
			retErr = fmt.Errorf("close gzip writer: %w", closeErr)
		}
	}()

	tw := tar.NewWriter(gzw)
	defer func() {
		if closeErr := tw.Close(); closeErr != nil && retErr == nil {
			retErr = fmt.Errorf("close tar writer: %w", closeErr)
		}
	}()

	if err := writeTarBytes(tw, "manifest.json", manifestBytes, modTime); err != nil {
		return err
	}
	if err := writeTarBytes(tw, "export.json", exportBytes, modTime); err != nil {
		return err
	}
	if err := writeTarFile(tw, "markhub.db", dbPath, dbSize, modTime); err != nil {
		return err
	}
	return nil
}

func writeTarBytes(tw *tar.Writer, name string, data []byte, modTime time.Time) error {
	hdr := &tar.Header{
		Name:     name,
		Mode:     0o600,
		Size:     int64(len(data)),
		ModTime:  modTime,
		Typeflag: tar.TypeReg,
	}
	if err := tw.WriteHeader(hdr); err != nil {
		return fmt.Errorf("write tar header %s: %w", name, err)
	}
	if _, err := tw.Write(data); err != nil {
		return fmt.Errorf("write tar body %s: %w", name, err)
	}
	return nil
}

func writeTarFile(tw *tar.Writer, name, srcPath string, size int64, modTime time.Time) error {
	f, err := os.Open(srcPath) //nolint:gosec // controlled temp path
	if err != nil {
		return fmt.Errorf("open %s for tar: %w", name, err)
	}
	defer func() { _ = f.Close() }()

	hdr := &tar.Header{
		Name:     name,
		Mode:     0o600,
		Size:     size,
		ModTime:  modTime,
		Typeflag: tar.TypeReg,
	}
	if err := tw.WriteHeader(hdr); err != nil {
		return fmt.Errorf("write tar header %s: %w", name, err)
	}
	if _, err := io.Copy(tw, f); err != nil {
		return fmt.Errorf("stream %s into tar: %w", name, err)
	}
	return nil
}

// ---------- HTML & CSV Renderers ----------

func renderNetscapeBookmarksHTML(exp domain.FullExport) []byte {
	tagNames := make(map[string]string, len(exp.Tags))
	for _, t := range exp.Tags {
		tagNames[t.ID] = t.Name
	}

	childFolders := make(map[string][]domain.ExportFolder)
	for _, f := range exp.Folders {
		parentKey := ""
		if f.ParentID != nil {
			parentKey = *f.ParentID
		}
		childFolders[parentKey] = append(childFolders[parentKey], f)
	}
	for k := range childFolders {
		sort.Slice(childFolders[k], func(i, j int) bool {
			if childFolders[k][i].SortOrder != childFolders[k][j].SortOrder {
				return childFolders[k][i].SortOrder < childFolders[k][j].SortOrder
			}
			return strings.ToLower(childFolders[k][i].Name) < strings.ToLower(childFolders[k][j].Name)
		})
	}

	itemsByFolder := make(map[string][]domain.ExportItem)
	for _, it := range exp.Items {
		if it.DeletedAt != nil {
			continue
		}
		key := ""
		if it.FolderID != nil {
			key = *it.FolderID
		}
		itemsByFolder[key] = append(itemsByFolder[key], it)
	}

	var buf bytes.Buffer
	buf.WriteString("<!DOCTYPE NETSCAPE-Bookmark-file-1>\n")
	buf.WriteString("<!-- Exported by MarkHub -->\n")
	buf.WriteString("<META HTTP-EQUIV=\"Content-Type\" CONTENT=\"text/html; charset=UTF-8\">\n")
	buf.WriteString("<TITLE>MarkHub Bookmarks</TITLE>\n")
	buf.WriteString("<H1>MarkHub Bookmarks</H1>\n")
	buf.WriteString("<DL><p>\n")

	writeItem := func(indent string, it domain.ExportItem) {
		tags := make([]string, 0, len(it.TagIDs))
		for _, tid := range it.TagIDs {
			if name, ok := tagNames[tid]; ok && name != "" {
				tags = append(tags, name)
			}
		}
		sort.Strings(tags)

		buf.WriteString(indent)
		buf.WriteString("<DT><A HREF=\"")
		buf.WriteString(html.EscapeString(it.URL))
		buf.WriteString("\" ADD_DATE=\"")
		buf.WriteString(strconv.FormatInt(it.CreatedAt.UTC().Unix(), 10))
		buf.WriteString("\" LAST_MODIFIED=\"")
		buf.WriteString(strconv.FormatInt(it.UpdatedAt.UTC().Unix(), 10))
		buf.WriteString("\"")
		if len(tags) > 0 {
			buf.WriteString(" TAGS=\"")
			buf.WriteString(html.EscapeString(strings.Join(tags, ",")))
			buf.WriteString("\"")
		}
		buf.WriteString(">")
		title := it.Title
		if title == "" {
			title = it.URL
		}
		buf.WriteString(html.EscapeString(title))
		buf.WriteString("</A>\n")
		if strings.TrimSpace(it.Note) != "" {
			buf.WriteString(indent)
			buf.WriteString("<DD>")
			buf.WriteString(html.EscapeString(it.Note))
			buf.WriteString("\n")
		}
	}

	var writeFolder func(indent string, f domain.ExportFolder)
	writeFolder = func(indent string, f domain.ExportFolder) {
		buf.WriteString(indent)
		buf.WriteString("<DT><H3 ADD_DATE=\"")
		buf.WriteString(strconv.FormatInt(f.CreatedAt.UTC().Unix(), 10))
		buf.WriteString("\" LAST_MODIFIED=\"")
		buf.WriteString(strconv.FormatInt(f.UpdatedAt.UTC().Unix(), 10))
		buf.WriteString("\">")
		buf.WriteString(html.EscapeString(f.Name))
		buf.WriteString("</H3>\n")
		buf.WriteString(indent)
		buf.WriteString("<DL><p>\n")
		inner := indent + "  "
		for _, child := range childFolders[f.ID] {
			writeFolder(inner, child)
		}
		for _, it := range itemsByFolder[f.ID] {
			writeItem(inner, it)
		}
		buf.WriteString(indent)
		buf.WriteString("</DL><p>\n")
	}

	for _, root := range childFolders[""] {
		writeFolder("  ", root)
	}
	for _, inboxItem := range itemsByFolder[""] {
		writeItem("  ", inboxItem)
	}

	buf.WriteString("</DL><p>\n")
	return buf.Bytes()
}

func renderBookmarksCSV(exp domain.FullExport) ([]byte, error) {
	tagNames := make(map[string]string, len(exp.Tags))
	for _, t := range exp.Tags {
		tagNames[t.ID] = t.Name
	}

	folderByID := make(map[string]domain.ExportFolder, len(exp.Folders))
	for _, f := range exp.Folders {
		folderByID[f.ID] = f
	}
	folderPathCache := make(map[string]string, len(exp.Folders))
	var resolveFolderPath func(id string) string
	resolveFolderPath = func(id string) string {
		if p, ok := folderPathCache[id]; ok {
			return p
		}
		f, ok := folderByID[id]
		if !ok {
			return ""
		}
		if f.ParentID == nil {
			folderPathCache[id] = f.Name
			return f.Name
		}
		parentPath := resolveFolderPath(*f.ParentID)
		full := f.Name
		if parentPath != "" {
			full = parentPath + "/" + f.Name
		}
		folderPathCache[id] = full
		return full
	}

	var buf bytes.Buffer
	w := csv.NewWriter(&buf)
	header := []string{
		"id", "title", "original_title", "url", "platform", "kind",
		"folder_path", "tags", "note", "ai_summary", "keywords",
		"capture_channel", "source_created_at", "created_at", "updated_at",
	}
	if err := w.Write(header); err != nil {
		return nil, fmt.Errorf("write csv header: %w", err)
	}

	for _, it := range exp.Items {
		if it.DeletedAt != nil {
			continue
		}
		folderPath := ""
		if it.FolderID != nil {
			folderPath = resolveFolderPath(*it.FolderID)
		}
		tags := make([]string, 0, len(it.TagIDs))
		for _, tid := range it.TagIDs {
			if name, ok := tagNames[tid]; ok && name != "" {
				tags = append(tags, name)
			}
		}
		sort.Strings(tags)

		sourceCreated := ""
		if it.SourceCreatedAt != nil {
			sourceCreated = it.SourceCreatedAt.UTC().Format(time.RFC3339)
		}
		row := []string{
			it.ID,
			it.Title,
			it.OriginalTitle,
			it.URL,
			it.Platform,
			string(it.Kind),
			folderPath,
			strings.Join(tags, ","),
			it.Note,
			it.AISummary,
			it.Keywords,
			string(it.CaptureChannel),
			sourceCreated,
			it.CreatedAt.UTC().Format(time.RFC3339),
			it.UpdatedAt.UTC().Format(time.RFC3339),
		}
		if err := w.Write(row); err != nil {
			return nil, fmt.Errorf("write csv row for %s: %w", it.ID, err)
		}
	}
	w.Flush()
	if err := w.Error(); err != nil {
		return nil, fmt.Errorf("flush csv export: %w", err)
	}
	return buf.Bytes(), nil
}

// ---------- Misc Helpers ----------

func isMarkHubBackupArchive(name string) bool {
	return strings.HasPrefix(name, backupFilenamePrefix) && strings.HasSuffix(name, backupFilenameSuffix)
}

func mapBackupJobToRun(job domain.Job) domain.WebDAVBackupRun {
	var payload domain.WebDAVBackupPayload
	if strings.TrimSpace(job.PayloadJSON) != "" {
		_ = json.Unmarshal([]byte(job.PayloadJSON), &payload)
	}
	var res domain.WebDAVBackupResult
	if strings.TrimSpace(job.ResultJSON) != "" {
		_ = json.Unmarshal([]byte(job.ResultJSON), &res)
	}
	trigger := payload.Trigger
	if trigger == "" {
		trigger = res.Trigger
	}
	if trigger == "" {
		trigger = domain.BackupTriggerManual
	}
	if res.Trigger == "" {
		res.Trigger = trigger
	}
	return domain.WebDAVBackupRun{
		ID:          job.ID,
		Status:      job.Status,
		Trigger:     trigger,
		Attempts:    job.Attempts,
		MaxAttempts: job.MaxAttempts,
		LastError:   job.LastError,
		Result:      res,
		CreatedAt:   job.CreatedAt,
		UpdatedAt:   job.UpdatedAt,
	}
}
