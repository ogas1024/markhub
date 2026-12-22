-- +goose Up

CREATE TABLE admin_users (
    id              TEXT PRIMARY KEY,
    username        TEXT NOT NULL UNIQUE,
    password_hash   TEXT NOT NULL,
    totp_secret_enc BLOB,
    totp_enabled    INTEGER NOT NULL DEFAULT 0,
    created_at      TEXT NOT NULL,
    updated_at      TEXT NOT NULL
);

CREATE TABLE sessions (
    id              TEXT PRIMARY KEY,
    user_id         TEXT NOT NULL REFERENCES admin_users(id) ON DELETE CASCADE,
    user_agent      TEXT NOT NULL DEFAULT '',
    ip              TEXT NOT NULL DEFAULT '',
    expires_at      TEXT NOT NULL,
    last_seen_at    TEXT NOT NULL,
    created_at      TEXT NOT NULL
);
CREATE INDEX idx_sessions_expires ON sessions(expires_at);

CREATE TABLE api_tokens (
    id              TEXT PRIMARY KEY,
    name            TEXT NOT NULL,
    scope           TEXT NOT NULL CHECK (scope IN ('read_only', 'read_write')),
    token_prefix    TEXT NOT NULL,
    token_hash      TEXT NOT NULL UNIQUE,
    last_used_at    TEXT,
    created_at      TEXT NOT NULL,
    revoked_at      TEXT
);

CREATE TABLE app_settings (
    key             TEXT PRIMARY KEY,
    value_json      TEXT NOT NULL,
    updated_at      TEXT NOT NULL
);

CREATE TABLE folders (
    id              TEXT PRIMARY KEY,
    parent_id       TEXT REFERENCES folders(id) ON DELETE RESTRICT,
    name            TEXT NOT NULL,
    icon            TEXT NOT NULL DEFAULT '',
    sort_order      INTEGER NOT NULL DEFAULT 0,
    is_private      INTEGER NOT NULL DEFAULT 0,
    created_at      TEXT NOT NULL,
    updated_at      TEXT NOT NULL
);
CREATE UNIQUE INDEX idx_folders_sibling_name
    ON folders(COALESCE(parent_id, ''), name);

CREATE TABLE tags (
    id              TEXT PRIMARY KEY,
    parent_id       TEXT REFERENCES tags(id) ON DELETE SET NULL,
    name_en         TEXT NOT NULL COLLATE NOCASE UNIQUE,
    name_zh         TEXT NOT NULL DEFAULT '',
    aliases_json    TEXT NOT NULL DEFAULT '[]',
    status          TEXT NOT NULL CHECK (status IN ('formal', 'draft')),
    description     TEXT NOT NULL DEFAULT '',
    created_at      TEXT NOT NULL,
    updated_at      TEXT NOT NULL
);
CREATE INDEX idx_tags_status ON tags(status);
CREATE INDEX idx_tags_parent ON tags(parent_id);

CREATE TABLE tag_aliases (
    alias_norm      TEXT PRIMARY KEY,
    tag_id          TEXT NOT NULL REFERENCES tags(id) ON DELETE CASCADE
);
CREATE INDEX idx_tag_aliases_tag ON tag_aliases(tag_id);

CREATE TABLE items (
    id                   TEXT PRIMARY KEY,
    url                  TEXT NOT NULL,
    canonical_key        TEXT NOT NULL,
    platform             TEXT NOT NULL,
    kind                 TEXT NOT NULL CHECK (kind IN ('video', 'repo', 'account', 'link')),
    external_id          TEXT,
    title                TEXT NOT NULL,
    original_title       TEXT NOT NULL,
    note                 TEXT NOT NULL DEFAULT '',
    folder_id            TEXT REFERENCES folders(id) ON DELETE SET NULL,
    thumbnail_path       TEXT NOT NULL DEFAULT '',
    thumbnail_source_url TEXT NOT NULL DEFAULT '',
    ai_summary           TEXT NOT NULL DEFAULT '',
    keywords             TEXT NOT NULL DEFAULT '',
    meta_json            TEXT NOT NULL DEFAULT '{}',
    capture_channel      TEXT NOT NULL CHECK (capture_channel IN ('web', 'extension', 'import', 'tg_bot', 'api')),
    source_created_at    TEXT,
    content_hash         TEXT NOT NULL DEFAULT '',
    created_at           TEXT NOT NULL,
    updated_at           TEXT NOT NULL,
    deleted_at           TEXT
);
CREATE UNIQUE INDEX idx_items_canonical_active
    ON items(canonical_key) WHERE deleted_at IS NULL;
CREATE UNIQUE INDEX idx_items_platform_ext_active
    ON items(platform, external_id) WHERE external_id IS NOT NULL AND deleted_at IS NULL;
CREATE INDEX idx_items_folder ON items(folder_id) WHERE deleted_at IS NULL;
CREATE INDEX idx_items_platform_kind ON items(platform, kind) WHERE deleted_at IS NULL;
CREATE INDEX idx_items_created ON items(created_at DESC) WHERE deleted_at IS NULL;
CREATE INDEX idx_items_deleted ON items(deleted_at) WHERE deleted_at IS NOT NULL;

CREATE TABLE item_tags (
    item_id         TEXT NOT NULL REFERENCES items(id) ON DELETE CASCADE,
    tag_id          TEXT NOT NULL REFERENCES tags(id) ON DELETE CASCADE,
    created_at      TEXT NOT NULL,
    PRIMARY KEY (item_id, tag_id)
);
CREATE INDEX idx_item_tags_tag ON item_tags(tag_id, item_id);

CREATE TABLE tombstones (
    id              TEXT PRIMARY KEY,
    canonical_key   TEXT NOT NULL UNIQUE,
    platform        TEXT NOT NULL,
    external_id     TEXT,
    title_snapshot  TEXT NOT NULL,
    url_snapshot    TEXT NOT NULL,
    deleted_at      TEXT NOT NULL
);
CREATE UNIQUE INDEX idx_tombstones_platform_ext
    ON tombstones(platform, external_id) WHERE external_id IS NOT NULL;

CREATE TABLE structure_snapshots (
    id              TEXT PRIMARY KEY,
    label           TEXT NOT NULL,
    trigger         TEXT NOT NULL CHECK (trigger IN ('plan_apply', 'manual', 'pre_rollback')),
    plan_id         TEXT,
    structure_ver   INTEGER NOT NULL,
    guide_markdown  TEXT NOT NULL DEFAULT '',
    payload_gzip    BLOB NOT NULL,
    stats_json      TEXT NOT NULL DEFAULT '{}',
    created_at      TEXT NOT NULL
);
CREATE INDEX idx_snapshots_created ON structure_snapshots(created_at DESC);

CREATE TABLE pending_plans (
    id              TEXT PRIMARY KEY,
    title           TEXT NOT NULL,
    actor           TEXT NOT NULL,
    status          TEXT NOT NULL CHECK (status IN ('pending', 'applied', 'discarded')),
    base_version    INTEGER NOT NULL,
    plan_yaml       TEXT NOT NULL,
    diff_json       TEXT NOT NULL,
    snapshot_id     TEXT REFERENCES structure_snapshots(id) ON DELETE SET NULL,
    created_at      TEXT NOT NULL,
    applied_at      TEXT
);

CREATE TABLE items_search (
    item_id         TEXT PRIMARY KEY REFERENCES items(id) ON DELETE CASCADE,
    title_text      TEXT NOT NULL DEFAULT '',
    url_text        TEXT NOT NULL DEFAULT '',
    note_text       TEXT NOT NULL DEFAULT '',
    tags_text       TEXT NOT NULL DEFAULT '',
    keywords_text   TEXT NOT NULL DEFAULT '',
    meta_text       TEXT NOT NULL DEFAULT '',
    ai_summary_text TEXT NOT NULL DEFAULT ''
);

CREATE VIRTUAL TABLE items_fts USING fts5(
    item_id UNINDEXED,
    title_text,
    url_text,
    note_text,
    tags_text,
    keywords_text,
    meta_text,
    ai_summary_text,
    tokenize = 'trigram'
);

CREATE TABLE jobs (
    id              TEXT PRIMARY KEY,
    kind            TEXT NOT NULL,
    payload_json    TEXT NOT NULL DEFAULT '{}',
    result_json     TEXT NOT NULL DEFAULT '{}',
    status          TEXT NOT NULL CHECK (status IN ('queued', 'running', 'done', 'failed')),
    attempts        INTEGER NOT NULL DEFAULT 0,
    max_attempts    INTEGER NOT NULL DEFAULT 3,
    run_after       TEXT NOT NULL,
    last_error      TEXT NOT NULL DEFAULT '',
    created_at      TEXT NOT NULL,
    updated_at      TEXT NOT NULL
);
CREATE INDEX idx_jobs_poll ON jobs(status, run_after);

CREATE TABLE smartlists (
    id              TEXT PRIMARY KEY,
    parent_id       TEXT REFERENCES smartlists(id) ON DELETE CASCADE,
    name            TEXT NOT NULL,
    icon            TEXT NOT NULL DEFAULT '',
    query_ast_json  TEXT NOT NULL,
    view_mode       TEXT NOT NULL DEFAULT 'list' CHECK (view_mode IN ('list', 'card', 'table')),
    sort_by         TEXT NOT NULL DEFAULT 'created_at',
    sort_dir        TEXT NOT NULL DEFAULT 'desc',
    sort_order      INTEGER NOT NULL DEFAULT 0,
    created_at      TEXT NOT NULL,
    updated_at      TEXT NOT NULL
);

-- +goose Down
DROP TABLE IF EXISTS smartlists;
DROP TABLE IF EXISTS jobs;
DROP TABLE IF EXISTS items_fts;
DROP TABLE IF EXISTS items_search;
DROP TABLE IF EXISTS pending_plans;
DROP TABLE IF EXISTS structure_snapshots;
DROP TABLE IF EXISTS tombstones;
DROP TABLE IF EXISTS item_tags;
DROP TABLE IF EXISTS items;
DROP TABLE IF EXISTS tag_aliases;
DROP TABLE IF EXISTS tags;
DROP TABLE IF EXISTS folders;
DROP TABLE IF EXISTS app_settings;
DROP TABLE IF EXISTS api_tokens;
DROP TABLE IF EXISTS sessions;
DROP TABLE IF EXISTS admin_users;
