# MarkHub 系统架构、数据模型与契约设计（M1 基准）

> 本文档对应 [requirements.md](./requirements.md) v1.0，领域术语严格遵循 [GLOSSARY.md](../GLOSSARY.md)，外部平台调研见 [research.md](./research.md)。
> 核心设计目标：**单容器极低内存（~20–40MB）**、**深度模块（小接口隐藏复杂实现）**、**框架与数据库随时可替换**、**外部 Agent（跨机远程）零摩擦协作**。

---

## 1. 总体拓扑与运行形态

外部 Agent（Claude Code / Codex / OpenCode / Antigravity）通常运行在你的**本机 Mac**，而 MarkHub 运行在国内 VPS 的 Docker Compose 中。因此通信拓扑必须原生支持**本机远程操控 VPS**：

```mermaid
flowchart LR
    subgraph Local["本机（Mac / Zen 浏览器）"]
        Browser["Zen 浏览器<br/>Web UI + M2 扩展"]
        Agent["外部 Agent<br/>Claude Code / Antigravity"]
        LocalCLI["markhub CLI / Stdio MCP<br/>(MARKHUB_URL + Token)"]
    end

    subgraph VPS["国内 VPS"]
        Caddy["现有 Caddy<br/>markhub.example.com:443"]
        subgraph Container["Docker Compose 单容器: markhub"]
            HTTP["transport/httpapi<br/>Chi + Huma OpenAPI 3.1<br/>+ /mcp Streamable HTTP<br/>+ embed Web 静态资源"]
            Core["internal/core<br/>零框架/零驱动依赖"]
            Store["internal/store<br/>SQLite WAL + FTS5"]
            Worker["internal/worker<br/>异步队列 + WebDAV 定时"]
        end
        Data[("./data 持久卷<br/>markhub.db + thumbnails/")]
    end

    subgraph External["外部服务（按需走代理）"]
        WebDAV["WebDAV 备份服务"]
        Platforms["Raindrop / GitHub API"]
        LLM["M2 外部 AI API"]
    end

    Browser -->|HTTPS 443| Caddy
    Agent -->|Streamable HTTP /mcp<br/>或经 LocalCLI| LocalCLI
    LocalCLI -->|HTTPS + Bearer Token| Caddy
    Agent -.直连 /mcp.-> Caddy
    Caddy -->|127.0.0.1:8080| HTTP
    HTTP --> Core
    Worker --> Core
    Core --> Store
    Store --> Data
    Worker -->|WebDAV| WebDAV
    Core -->|Outbound Proxy| Platforms
    Worker -->|M2 Proxy/Direct| LLM
```

**关键拓扑决策**：
1. **单二进制多角色**：同一个 `markhub` Go 二进制支持：
   - `markhub serve`（VPS 容器入口）：启动 Web UI、REST API `/api/v1/*`、远程 Streamable HTTP MCP `/mcp` 及进程内 `worker`。
   - `markhub <subcommand>` & `markhub mcp --stdio`（本机运行）：通过 `MARKHUB_URL` + `MARKHUB_TOKEN` 分别调用 VPS 的 REST `/api/v1/*` 与透传桥接远程 Streamable HTTP `/mcp`，所有业务逻辑与 MCP 工具定义单一真源驻留在 VPS `internal/core`，本机任何只支持 stdio MCP 或终端命令的外部 Agent 均可零漂移操控远程库。
   - `markhub admin update-account` / `markhub admin reset-password` / `markhub admin reclassify` / `markhub admin reindex`（容器内运维命令）：直连本地 SQLite 执行运维任务（如更新管理员用户名/密码、全量重分类与检索重建）。
2. **端口与反代**：Docker Compose 仅绑定 `127.0.0.1:8080:8080`，由你现有的 Caddy 反代至 `markhub.example.com:443`（不内置第二个 Caddy）。

---

## 2. 深度模块划分与可替换接缝（Seams）

遵循「深度模块（小接口 + 深实现）」与「只在真实变化处设接缝」原则，**杜绝 Controller → Service → Repo 的浅层透传**，同时确保未来替换 HTTP 框架、数据库或重构整套业务只需改动局部：

### 2.1 目录结构

```text
markhub/
├── README.md                       # 项目入口、快速开始与部署说明
├── GLOSSARY.md                     # 领域术语表
├── AGENTS.md                       # 仓库级 AI Agent 协作指南
├── mise.toml                       # 开发与 CI 统一工具链版本锁定（go/node/pnpm/sqlc/golangci-lint）与任务
├── docs/                           # requirements.md / architecture.md / research.md
├── skills/                         # 跨宿主可分发的用户级 Agent Skill（如 markhub-inbox）
├── shared/
│   └── url-rules.json              # Go 后端与 TS 扩展共享的声明式 URL 识别/去重规则
├── openapi/
│   └── openapi.json                # 从 Go Huma 导出的 OpenAPI 3.1 真源（供前端生成 TS SDK）
├── cmd/
│   └── markhub/main.go             # 组装依赖与子命令入口
├── internal/
│   ├── domain/                     # 纯领域值对象、错误语义、YAML/Export 结构（零第三方依赖）
│   ├── urlnorm/                    # 深度模块：解析 url-rules.json → URL 规范化 + 推导 (platform, kind, key)
│   ├── store/                      # 深度模块：SQLite (modernc.org/sqlite) + 嵌入式迁移 + sqlc + 混合搜索
│   │   ├── migrations/             # 编号 SQL 文件（go:embed 随二进制发布）
│   │   ├── queries/                # sqlc SQL 定义
│   │   └── sqlcgen/                # sqlc 自动生成的强类型查询代码
│   ├── core/                       # 核心业务深模块（零 HTTP 框架、零 SQL 驱动依赖）
│   │   ├── auth.go                 # 单管理员认证、限流、Session、可选 TOTP 2FA、API Token
│   │   ├── library.go              # Item / Folder / Bilingual Tag / Search 高亮 / Tombstone / Reclassify
│   │   ├── structure.go            # YAML 导出 / Diff / 校验 / PendingPlan / 事务应用 + 自动快照回滚
│   │   ├── importer.go             # 幂等导入引擎（墓碑拦截、原分组可选转 draft tag、不覆盖个人字段）
│   │   └── backup.go               # 版本化全量 JSON 导出恢复 + SQLite 在线快照 + WebDAV 备份编排
│   ├── adapter/                    # 外部真实 I/O 适配器（每处均可注入测试 Fake）
│   │   ├── crypto/                 # AES-256-GCM 凭据加密（密钥来自 MARKHUB_SECRET_KEY）
│   │   ├── proxyhttp/              # 统一出站客户端（直连/HTTP/SOCKS 代理 + 防 SSRF 私网拦截）
│   │   ├── raindrop/               # Raindrop API & 导出文件解析
│   │   ├── github/                 # GitHub GraphQL Stars + Lists + 16KB 截断 README
│   │   ├── bilibili/               # B 站统一 JSON 导入解析（兼容 BiliShelf / 本地脚本 / M2 扩展推送）
│   │   ├── thumbnail/              # 封面拉取 + 轻量 HTML <head> OG/图标探测 + WebP/ICO 解码与 WebP 转码落盘（./data/thumbnails/）
│   │   ├── webdav/                 # 标准 WebDAV 上传/列举/超期删除（兼容 Nextcloud / NAS / 坚果云等）
│   │   └── llm/                    # (M2) OpenAI 兼容主+备回退客户端
│   ├── worker/                     # 进程内轻量调度器：SQLite 任务队列消费 + 定时 WebDAV 备份
│   └── transport/                  # 极薄传输壳（零业务逻辑，可整层替换）
│       ├── httpapi/                # Chi + Huma v2（OpenAPI 3.1 + 鉴权中间件 + embed 前端）
│       ├── cli/                    # 远程 HTTP 客户端 CLI + 容器内运维命令
│       └── mcp/                    # 官方 modelcontextprotocol/go-sdk（Streamable HTTP & Stdio）
├── web/                            # TypeScript 前端（React + Vite + Tailwind + shadcn/ui）
│   └── src/api/generated/          # openapi-typescript 自动生成
├── extension/                      # (M2) Zen / Firefox WebExtension
├── Dockerfile                      # 多阶段构建（Node build web → Go CGO_ENABLED=0 静态编译）
└── docker-compose.yml              # 单服务编排
```

### 2.2 核心接缝（Seams）与可替换承诺

| 接缝位置 | 接口所在处 | 当前生产适配器 | 测试 / 未来替换适配器 | 替换影响范围 |
|---|---|---|---|---|
| **HTTP 框架** | `internal/core` 方法集 | `transport/httpapi`（Chi + Huma v2） | Gin / Echo / 标准库 `net/http` | 仅替换 `transport/httpapi`，`core` 与测试零改动 |
| **持久化与搜索** | `internal/core` 定义的 `Store` 接口 | `internal/store`（SQLite WAL + FTS5） | 内存/临时 SQLite（测试）；未来可切 Postgres | 仅替换 `internal/store`，不动业务与传输层 |
| **外部平台 / WebDAV / 抓图 / AI** | `internal/core` 端口接口 | `internal/adapter/*` | 单元测试 Mock / Fake | 单测全离线秒跑，不触外网 |
| **URL 识别规则** | `shared/url-rules.json` 声明式配置 | Go `urlnorm` + TS 扩展共用 | 随时增改规则并执行 `reclassify` 重跑全库 | 零代码迁移即可扩充平台或细化类型 |

**测试策略**：`core` 的核心行为测试直接注入真实临时文件/内存 SQLite（`modernc.org/sqlite` 毫秒级启动）+ 外部依赖 Mock，直接跨 `core` 接口断言可观测结果——因此即使未来彻底重写内部 SQL 或替换 HTTP 框架，测试套件依然稳固有效。

---

## 3. SQLite 数据模型（M1 完整 Schema）

### 3.1 驱动、ID 与并发配置

- **驱动**：`modernc.org/sqlite`（纯 Go、`CGO_ENABLED=0`，内置 FTS5 与 `trigram` 分词器，跨平台静态编译零 C 依赖）。
- **连接池策略**（彻底消除 `SQLITE_BUSY`）：
  - **写连接**：独立 `*sql.DB`，`SetMaxOpenConns(1)`（串行写入，配合 `BEGIN IMMEDIATE` 事务）；
  - **读连接**：独立 `*sql.DB`，`SetMaxOpenConns(4)`（WAL 模式下并发无锁读）；
  - 统一 Pragma：`journal_mode=WAL`、`busy_timeout=5000`、`foreign_keys=ON`、`synchronous=NORMAL`、`temp_store=MEMORY`。
- **主键规范**：带类型前缀的 **ULID**（如 `itm_01J...`、`fld_01J...`、`tag_01J...`、`pln_01J...`、`snp_01J...`、`smt_01J...`、`tmb_01J...`）——时间有序、空库恢复原样保留 ID、外部 Agent 绝不会把文件夹 ID 错当标签 ID 传入。
- **敏感凭据加密**：数据库内保存的 TOTP 密钥、WebDAV 密码、Raindrop/GitHub Token、M2 AI Key 均使用环境变量 `MARKHUB_SECRET_KEY` 派生的 **AES-256-GCM** 加密存储。因此即使每日自动备份到远端 WebDAV 的 `.db` 文件外泄，第三方凭据仍为密文；同时 `sessions`、`api_tokens` 与加密密钥**不写入明文 JSON 导出**。

### 3.2 核心表结构（`0001_init.sql`）

```sql
-- 1. 单管理员账号（关闭公开注册）
CREATE TABLE admin_users (
    id              TEXT PRIMARY KEY,
    username        TEXT NOT NULL UNIQUE,
    password_hash   TEXT NOT NULL,               -- Argon2id
    totp_secret_enc BLOB,                        -- AES-256-GCM 密文
    totp_enabled    INTEGER NOT NULL DEFAULT 0,
    created_at      TEXT NOT NULL,
    updated_at      TEXT NOT NULL
);

-- 2. Web 会话（HttpOnly + Secure + SameSite=Lax）
CREATE TABLE sessions (
    id              TEXT PRIMARY KEY,            -- SHA-256(session_secret)
    user_id         TEXT NOT NULL REFERENCES admin_users(id) ON DELETE CASCADE,
    user_agent      TEXT NOT NULL DEFAULT '',
    ip              TEXT NOT NULL DEFAULT '',
    expires_at      TEXT NOT NULL,
    last_seen_at    TEXT NOT NULL,
    created_at      TEXT NOT NULL
);
CREATE INDEX idx_sessions_expires ON sessions(expires_at);

-- 3. Bearer API Token（扩展 / CLI / MCP）
CREATE TABLE api_tokens (
    id              TEXT PRIMARY KEY,            -- tok_...
    name            TEXT NOT NULL,
    scope           TEXT NOT NULL CHECK (scope IN ('read_only', 'read_write')),
    token_prefix    TEXT NOT NULL,               -- 前 8 位用于列表辨识
    token_hash      TEXT NOT NULL UNIQUE,        -- SHA-256(raw_token)
    last_used_at    TEXT,
    created_at      TEXT NOT NULL,
    revoked_at      TEXT
);

-- 4. 应用配置与单调结构版本号
-- 常用 key: structure_version, guide_markdown, ui_prefs, proxy_config,
--          webdav_config_enc, ai_config_enc, start_page_config
CREATE TABLE app_settings (
    key             TEXT PRIMARY KEY,
    value_json      TEXT NOT NULL,
    updated_at      TEXT NOT NULL
);

-- 5. 嵌套文件夹（单条目至多归属 1 个）
CREATE TABLE folders (
    id              TEXT PRIMARY KEY,            -- fld_...
    parent_id       TEXT REFERENCES folders(id) ON DELETE RESTRICT,
    name            TEXT NOT NULL,
    icon            TEXT NOT NULL DEFAULT '',
    sort_order      INTEGER NOT NULL DEFAULT 0,
    is_private      INTEGER NOT NULL DEFAULT 0,  -- 1 = 绝不发给第三方 AI API
    created_at      TEXT NOT NULL,
    updated_at      TEXT NOT NULL
);
CREATE UNIQUE INDEX idx_folders_sibling_name
    ON folders(COALESCE(parent_id, ''), name);

-- 6. 独立标签表（单一主名 + 别名数组 + 浅层 2 级分面 + formal/draft 两态；由 0002_simplify_tags.sql 从 name_en/name_zh 迁移演进）
CREATE TABLE tags (
    id              TEXT PRIMARY KEY,            -- tag_...
    parent_id       TEXT REFERENCES tags(id) ON DELETE SET NULL,
    name            TEXT NOT NULL COLLATE NOCASE UNIQUE, -- 单一主名（不限语言），如 tech/soft-router 或 软路由
    aliases_json    TEXT NOT NULL DEFAULT '[]',          -- JSON 字符串数组（1–128 字符，如 ["软路由", "openwrt", "旁路由"]）
    status          TEXT NOT NULL CHECK (status IN ('formal', 'draft')),
    description     TEXT NOT NULL DEFAULT '',
    created_at      TEXT NOT NULL,
    updated_at      TEXT NOT NULL
);
CREATE INDEX idx_tags_status ON tags(status);
CREATE INDEX idx_tags_parent ON tags(parent_id);

-- 别名反查表（由 store 层事务维护，与 tags.name 共享全局大小写不敏感唯一命名空间）
CREATE TABLE tag_aliases (
    alias_norm      TEXT PRIMARY KEY,            -- lower(trim(alias))
    tag_id          TEXT NOT NULL REFERENCES tags(id) ON DELETE CASCADE
);
CREATE INDEX idx_tag_aliases_tag ON tag_aliases(tag_id);

-- 7. 条目主表（纯 URL，无 Anchor，无过渡期 ImportRecord）
CREATE TABLE items (
    id                   TEXT PRIMARY KEY,       -- itm_...
    url                  TEXT NOT NULL,
    canonical_key        TEXT NOT NULL,
    platform             TEXT NOT NULL,          -- bilibili / youtube / github / x / linuxdo / web ...
    kind                 TEXT NOT NULL CHECK (kind IN ('video', 'repo', 'account', 'link')),
    external_id          TEXT,                   -- 平台稳定主键（GitHub node_id / BV / video_id / mid）
    title                TEXT NOT NULL,
    original_title       TEXT NOT NULL,
    note                 TEXT NOT NULL DEFAULT '',
    folder_id            TEXT REFERENCES folders(id) ON DELETE SET NULL, -- NULL = Inbox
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
    deleted_at           TEXT                    -- NULL = 正常；非 NULL = 回收站
);
-- 活跃条目内精确去重（允许回收站里存在历史已删项而不阻塞重新收藏，彻底清除才写墓碑）
CREATE UNIQUE INDEX idx_items_canonical_active
    ON items(canonical_key) WHERE deleted_at IS NULL;
CREATE UNIQUE INDEX idx_items_platform_ext_active
    ON items(platform, external_id) WHERE external_id IS NOT NULL AND deleted_at IS NULL;
CREATE INDEX idx_items_folder ON items(folder_id) WHERE deleted_at IS NULL;
CREATE INDEX idx_items_platform_kind ON items(platform, kind) WHERE deleted_at IS NULL;
CREATE INDEX idx_items_created ON items(created_at DESC) WHERE deleted_at IS NULL;
CREATE INDEX idx_items_deleted ON items(deleted_at) WHERE deleted_at IS NOT NULL;

-- 8. 条目-标签多对多关联
CREATE TABLE item_tags (
    item_id         TEXT NOT NULL REFERENCES items(id) ON DELETE CASCADE,
    tag_id          TEXT NOT NULL REFERENCES tags(id) ON DELETE CASCADE,
    created_at      TEXT NOT NULL,
    PRIMARY KEY (item_id, tag_id)
);
CREATE INDEX idx_item_tags_tag ON item_tags(tag_id, item_id);

-- 9. 删除墓碑（彻底清除回收站条目时写入，防平台查漏补缺复活）
CREATE TABLE tombstones (
    id              TEXT PRIMARY KEY,            -- tmb_...
    canonical_key   TEXT NOT NULL UNIQUE,
    platform        TEXT NOT NULL,
    external_id     TEXT,
    title_snapshot  TEXT NOT NULL,
    url_snapshot    TEXT NOT NULL,
    deleted_at      TEXT NOT NULL
);
CREATE UNIQUE INDEX idx_tombstones_platform_ext
    ON tombstones(platform, external_id) WHERE external_id IS NOT NULL;

-- 10. 结构快照（每次批量重构应用前自动写入，支持跨轮次对比与一键恢复）
CREATE TABLE structure_snapshots (
    id              TEXT PRIMARY KEY,            -- snp_...
    label           TEXT NOT NULL,
    trigger         TEXT NOT NULL CHECK (trigger IN ('plan_apply', 'manual', 'pre_rollback')),
    plan_id         TEXT,
    structure_ver   INTEGER NOT NULL,
    guide_markdown  TEXT NOT NULL DEFAULT '',
    payload_gzip    BLOB NOT NULL,               -- gzip(JSON): folders + tags + item->folder/tags
    stats_json      TEXT NOT NULL DEFAULT '{}',
    created_at      TEXT NOT NULL
);
CREATE INDEX idx_snapshots_created ON structure_snapshots(created_at DESC);

-- 11. 外部 Agent 待审变更计划（单活跃草稿槽位 Dry-run Plan；提交新计划时事务内自动将旧 pending 标记为 discarded）
CREATE TABLE pending_plans (
    id              TEXT PRIMARY KEY,            -- pln_...
    title           TEXT NOT NULL,
    actor           TEXT NOT NULL,               -- Token 名称或管理员名
    status          TEXT NOT NULL CHECK (status IN ('pending', 'applied', 'discarded')),
    base_version    INTEGER NOT NULL,            -- 乐观结构版本号，防陈旧计划盲覆盖
    plan_yaml       TEXT NOT NULL,
    diff_json       TEXT NOT NULL,               -- 预计算树对比、标签合并表、搬迁矩阵、漂移提醒及 pending 期基线条目 ID 集合
    snapshot_id     TEXT REFERENCES structure_snapshots(id) ON DELETE SET NULL,
    created_at      TEXT NOT NULL,
    applied_at      TEXT
);

-- 12. 元数据检索物化表 + FTS5 Trigram 索引（由 store 层显式维护，随时可全库重建）
CREATE TABLE items_search (
    item_id         TEXT PRIMARY KEY REFERENCES items(id) ON DELETE CASCADE,
    title_text      TEXT NOT NULL DEFAULT '',    -- title + original_title
    url_text        TEXT NOT NULL DEFAULT '',
    note_text       TEXT NOT NULL DEFAULT '',
    tags_text       TEXT NOT NULL DEFAULT '',    -- 全部关联标签的 name + aliases
    keywords_text   TEXT NOT NULL DEFAULT '',
    meta_text       TEXT NOT NULL DEFAULT '',    -- uploader + description + 截断 16KB README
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

-- 13. 进程内轻量异步任务队列（封面抓图 / 导入 / WebDAV 备份 / M2 AI 富化）
CREATE TABLE jobs (
    id              TEXT PRIMARY KEY,            -- job_...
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

-- 14. SmartList 纯查询视图（M2 启用，M1 预留稳定表结构以便结构导出与标签合并级联）
CREATE TABLE smartlists (
    id              TEXT PRIMARY KEY,            -- smt_...
    parent_id       TEXT REFERENCES smartlists(id) ON DELETE CASCADE,
    name            TEXT NOT NULL,
    icon            TEXT NOT NULL DEFAULT '',
    query_ast_json  TEXT NOT NULL,               -- 底层按 folder_id / tag_id 绑定
    view_mode       TEXT NOT NULL DEFAULT 'list' CHECK (view_mode IN ('list', 'card', 'table')),
    sort_by         TEXT NOT NULL DEFAULT 'created_at',
    sort_dir        TEXT NOT NULL DEFAULT 'desc',
    sort_order      INTEGER NOT NULL DEFAULT 0,
    created_at      TEXT NOT NULL,
    updated_at      TEXT NOT NULL
);
```

### 3.3 CJK 混合检索与命中字段高亮机制（绕开 FTS5 Trigram 短词盲区）

SQLite FTS5 的 `trigram` 分词器对 **≥ 3 字符**的中文与英文子串（如 `软路由`、`OpenWrt`、`家庭网络`）走极速倒排索引，但对 **1–2 字符短词**（如 `Go`、`AI`、`B站`、`NAS`）无法走 trigram 命中。

`internal/store` 将这套混合逻辑封装在单一 `SearchItems(ctx, filter)` 接口之后：
1. 将用户搜索词按空白拆分为多个词元（如 `"AI 软路由"` → `["AI", "软路由"]`）。
2. 对长度 **≥ 3 runes** 的词元生成 `items_fts MATCH` 子句；对长度 **1–2 runes** 的词元自动回退到 `items_search` 的大小写不敏感 `LIKE '%term%'`（3.2k–50k 行规模下执行耗时 < 5–15ms）。
3. 支持多词元 AND 交集，并与文件夹子树、标签（含 2 级父级汇总）、`platform`、`kind` 筛选在单条 SQL 内完成分页排序。
4. 仅对当前页返回的 20–50 条结果，在 `core` 层对 `title_text / tags_text / note_text / url_text / meta_text / ai_summary_text` 逐字段定位精确字符区间，返回结构化高亮证据：
   ```json
   "matches": [
     { "field": "tag_alias", "snippet": "tech/soft-router (软路由)" },
     { "field": "readme", "snippet": "...一键部署 OpenWrt 旁路由网关..." }
   ]
   ```
   这样彻底避开 `sqlc` 对复杂 FTS5 辅助函数解析受限的坑，同时在 1 字、2 字、长词场景下高亮表现完全一致。

---

## 4. 共享 URL 规则契约（`shared/url-rules.json`）

Go 后端（`internal/urlnorm`）与 M2 Zen 扩展（TypeScript）共用同一份声明式规则文件，确保服务端和浏览器本地缓存算出的 `canonical_key`、`platform`、`kind` 100% 一致：

```json
{
  "version": 1,
  "strip_query_params": [
    "utm_*", "spm_id_from", "vd_source", "from_spmid", "share_source",
    "share_medium", "share_plat", "share_session_id", "bbid", "ts",
    "fbclid", "gclid", "ref", "ref_src", "s", "t"
  ],
  "rules": [
    {
      "id": "bilibili-video",
      "platform": "bilibili",
      "kind": "video",
      "hosts": ["bilibili.com", "www.bilibili.com", "m.bilibili.com"],
      "path_regex": "^/video/(BV[0-9A-Za-z]+|av\\d+)",
      "canonical_template": "bilibili:video:{bvid}",
      "external_id_template": "{bvid}",
      "preserve_hint_params": ["p", "t"]
    },
    {
      "id": "bilibili-account",
      "platform": "bilibili",
      "kind": "account",
      "hosts": ["space.bilibili.com"],
      "path_regex": "^/(\\d+)",
      "canonical_template": "bilibili:account:{1}",
      "external_id_template": "{1}"
    },
    {
      "id": "youtube-video",
      "platform": "youtube",
      "kind": "video",
      "hosts": ["youtube.com", "www.youtube.com", "m.youtube.com", "youtu.be"],
      "extract": "youtube_video_id",
      "canonical_template": "youtube:video:{id}",
      "external_id_template": "{id}",
      "preserve_hint_params": ["t"]
    },
    {
      "id": "youtube-account",
      "platform": "youtube",
      "kind": "account",
      "hosts": ["youtube.com", "www.youtube.com"],
      "path_regex": "^/(@[^/]+|channel/UC[^/]+)",
      "canonical_template": "youtube:account:{1}"
    },
    {
      "id": "github-repo",
      "platform": "github",
      "kind": "repo",
      "hosts": ["github.com"],
      "path_regex": "^/([^/]+)/([^/]+)/?$",
      "exclude_first_segment": ["settings", "notifications", "explore", "topics", "trending", "orgs", "sponsors", "login", "signup", "search"],
      "canonical_template": "github:repo:{1|lower}/{2|lower}"
    },
    {
      "id": "github-issue-pr-file",
      "platform": "github",
      "kind": "link",
      "hosts": ["github.com"],
      "path_regex": "^/([^/]+)/([^/]+)/(issues|pull|discussions|blob|tree|releases)/.+"
    },
    {
      "id": "x-post",
      "platform": "x",
      "kind": "link",
      "hosts": ["x.com", "twitter.com"],
      "path_regex": "^/[^/]+/status/(\\d+)",
      "canonical_template": "x:post:{1}",
      "external_id_template": "{1}"
    },
    {
      "id": "x-account",
      "platform": "x",
      "kind": "account",
      "hosts": ["x.com", "twitter.com"],
      "path_regex": "^/([^/]+)/?$",
      "exclude_first_segment": ["home", "explore", "notifications", "messages", "i", "search", "settings", "compose"],
      "canonical_template": "x:account:{1|lower}"
    },
    {
      "id": "linuxdo-topic",
      "platform": "linuxdo",
      "kind": "link",
      "hosts": ["linux.do"],
      "path_regex": "^/t/(?:[^/]+/)?(\\d+)(?:/(\\d+))?",
      "canonical_template": "linuxdo:topic:{1}",
      "external_id_template": "{1}"
    },
    {
      "id": "nodeseek-post",
      "platform": "nodeseek",
      "kind": "link",
      "hosts": ["www.nodeseek.com", "nodeseek.com"],
      "path_regex": "^/post-(\\d+)-",
      "canonical_template": "nodeseek:post:{1}",
      "external_id_template": "{1}"
    },
    {
      "id": "nga-thread",
      "platform": "nga",
      "kind": "link",
      "hosts": ["bbs.nga.cn", "nga.178.com", "ngabbs.com"],
      "query_id_param": "tid",
      "canonical_template": "nga:thread:{tid}",
      "external_id_template": "{tid}"
    },
    {
      "id": "reddit-post",
      "platform": "reddit",
      "kind": "link",
      "hosts": ["www.reddit.com", "reddit.com", "old.reddit.com"],
      "path_regex": "^/r/[^/]+/comments/([0-9a-z]+)",
      "canonical_template": "reddit:post:{1}",
      "external_id_template": "{1}"
    }
  ]
}
```

> **说明**：GitHub 仓库导入时，服务端会拿到稳定的 GraphQL `node_id` 写入 `external_id`；手动粘贴 GitHub 仓库链接时先按 `github:repo:owner/name` 规范化，待补全元数据时对齐 `node_id`，从而兼容仓库改名或迁移。B 站 `b23.tv` 短链在服务端保存时解析 302 跳转后再走上述规则。

---

## 5. 结构即代码 YAML 协议（外部 Agent 核心接口）

外部 Agent 重构遵循固定四步：**读全库摘要与当前结构 → 编辑目标 YAML → 提交 Dry-run Plan 预览 → 确认执行（自动快照）**。

```yaml
schema_version: 1
base_version: 42
intent: "梳理技术目录树，升格并合并草稿标签，归类 Inbox 条目"

# 文件夹树（省略 id 或使用 new:<alias> 表示新建；保留 id 表示保留/改名/移动）
folders:
  - id: fld_01JABC...
    name: 技术
    icon: cpu
    is_private: false
    children:
      - id: fld_01JDEF...
        name: 家庭网络
      - id: new:ai-agents
        name: AI Agents

# 标签表（单一主名 + 别名数组；支持同标签 name <-> alias 原子互换、编辑别名与升格 formal）
tags:
  - id: tag_01J111...
    name: tech/soft-router
    aliases: [软路由, openwrt, 旁路由]
    status: formal
    description: 软路由、家庭网关与代理配置
  - id: new:format-tutorial
    name: format/tutorial
    aliases: [教程]
    status: formal

# 显式标签合并（自动迁移全部关联条目并级联更新 SmartList 内部 ID）
tag_merges:
  - from: tag_01JDRAFT...
    into: tag_01J111...
    add_as_alias: true

# 条目归属变更：partial（默认，仅改列出的条目）或 full（未列出的活跃条目退回 Inbox）
item_mode: partial
items:
  itm_01JAAA...:
    folder: new:ai-agents          # folder id / new:key / null(Inbox)
    tags: [tech/soft-router, format/tutorial]
  itm_01JBBB...:
    folder: fld_01JDEF...
    add_tags: [lang/rust]
    remove_tags: [draft-old]
```

**服务端强不变式（Plan 校验与审阅期容错）**：
1. **单活跃草稿**：`ProposePlan` 校验通过后在事务内原子将所有未应用的旧 `pending` 计划标记为 `discarded` 再写入新草稿，保证任意时刻至多存在 1 份活跃 `pending` 计划（校验失败则不影响现有草稿）。
2. 文件夹树无环、同级不重名；提交校验阶段删除非空文件夹时，必须同时在 `items` 中移走条目或显式指定回退至 Inbox，否则校验报错拒绝。
3. 标签嵌套深度 ≤ 2、`name` 与全部 `aliases` 全局唯一（不区分大小写、单条别名 1–128 字符，允许同标签内 `name ↔ alias` 原子互换）、所有引用 ID 或 `new:` 键均存在。
4. YAML 协议**不包含 `note` 与 `delete` 字段**——结构重构在语法层面就不可能误删条目或覆盖个人笔记。
5. `base_version` 必须匹配当前 `structure_version`（若期间有手工目录/标签编辑，拒绝盲应用并提示重新拉取最新结构）；单次批量导入若创建了任意文件夹或草稿标签，仅在导入结束时至多递增 1 次 `structure_version`（未新建目录/标签则不递增）。
6. **审阅期间条目变更安全调和**：提案时在 `diff_json` 记录基线活跃条目 ID 集合（不暴露于公开 DTO，应用后清除）；`GetPlan` 预览与 `ApplyPlan` 事务重编译时，自动跳过已进回收站或已清除的引用条目、`item_mode: full` 下保留提交后新增/恢复于保留目录的条目、并将落入待删目录的新增条目安全移至 Inbox，同时在 `diff.warnings` 与 `ApplyPlanOutput.warnings` 中显式报告。

---

## 6. OpenAPI 3.1 与 MCP 契约总览（M1）

REST 路由由 **Chi + Huma v2** 自动生成 `openapi/openapi.json`（OpenAPI 3.1），前端通过 `openapi-typescript` 生成全量强类型请求客户端。

### 6.1 鉴权规则矩阵

| 路由组 | Web Session | `read_only` Token | `read_write` Token | 匿名 |
|---|---|---|---|---|
| `GET /healthz`、`POST /api/v1/auth/login` | ✅ | ✅ | ✅ | ✅（登录限流） |
| 只读查询 / 导出 Digest & YAML / 缩略图 | ✅ | ✅ | ✅ | ❌ 401 |
| 增量读写 / 提交与应用 Plan / 回滚快照 / 导入 | ✅ | ❌ 403 | ✅ | ❌ 401 |
| **高危管理**：改用户名/改密、2FA、管理 Token、**彻底清除条目（Purge）**、空库恢复 JSON、改系统配置 | ✅ | ❌ 403 | ❌ 403 | ❌ 401 |

### 6.2 REST 端点清单（`/api/v1`）

| 分组 | 方法与路径 | 说明 |
|---|---|---|
| **鉴权与安全** | `POST /auth/login`、`POST /auth/logout`、`GET /auth/me` | 密码（+可选 TOTP）登录与会话管理。登录成功、查询身份和修改用户名成功均返回含 `version` 的 `MeBody`，由 HTTP 层注入 `main.version` 供设置页展示。匿名响应不含版本号。 |
| | `POST /auth/username`、`POST /auth/password`、`POST /auth/totp/setup`、`POST /auth/totp/verify`、`DELETE /auth/totp` | 修改管理员用户名、改密与 TOTP 2FA 开关（仅 Web Session） |
| | `GET /tokens`、`POST /tokens`、`DELETE /tokens/{id}` | 签发（仅返回一次明文）与吊销 API Token。列表保留吊销记录，设置页按 `revoked_at` 分组，默认收起已吊销的 Token。 |
| **条目与检索** | `GET /items` | 组合筛选（`folder_id` / `inbox` / `trash` / `tag_id` / `platform` / `kind` / `q`）+ 分页 + 命中字段高亮 |
| | `POST /items`、`POST /ingest` | 新增条目（命中精确去重返回 `200` + `duplicate: true` 与已有条目）；`POST /ingest` 为未来 Stash 契约 |
| | `GET / PATCH / DELETE /items/{id}` | 详情、编辑（URL［重规范化、重推导 `platform`/`kind`、清理陈旧 `external_id` 与活跃条目判重 `409`］/标题/`note`/文件夹/标签；CLI 提供 `markhub item get` 与仅限标题的 `markhub item update <id> --title ...`）、软删进回收站 |
| | `POST /items/{id}/restore`、`DELETE /items/{id}/purge` | 从回收站还原；彻底清除并写入 Tombstone（仅 Web Session） |
| | `POST /items/check-url`、`POST /items/probe-title`、`GET /items/canonical-keys` | URL 规范化与判重预检；轻量 SSRF-safe & 代理感知的网页 `<head>`（≤128 KiB）标题探测（`og:title`→`twitter:title`→`<title>`，短超时、不写库，供快速保存自动填充与详情抽屉「刷新标题」使用；无标题创建条目时异步入队 `fetch_title` 仅在标题仍为未修改兜底值时回填）；M2 扩展本地哈希同步（含轻量 `has_thumbnail` 布尔标记以支持本地零上报缺图判断） |
| | `GET /thumbnails/{item_id}`、`POST /items/{id}/thumbnail/refresh`、`PUT /items/{id}/thumbnail` | 鉴权返回本地 WebP 封面（带 `ETag`，前端带 `?v=updated_at` 破缓存）；按需异步拉取/轻量探测网页 `<head>`（`og:image`→`twitter:image`→`apple-touch-icon`→高分 `<link rel="icon">`→`/favicon.ico`，默认 `force=false` 已有封面不覆盖以守护 D21）；直传原始图片字节转码替换（Web Session 与读写 Token 均可用，区分 `meta.thumbnail_kind=cover\|icon`） |
| **文件夹** | `GET /folders`、`POST /folders`、`PATCH /folders/{id}`、`DELETE /folders/{id}`、`POST /folders/{id}/merge`、`POST /folders/reorder` | 树查询（含计数）、CRUD、合并与事务级原子移动/同级排序（含环路/重名校验，单次递增 `structure_version`） |
| **标签与别名** | `GET /tags`、`POST /tags`、`PATCH /tags/{id}`、`DELETE /tags/{id}`、`POST /tags/{id}/merge` | `GET /tags?q=...` 返回 `matched_by`（`name\|alias`）与 `matched_aliases`；`PATCH` 支持改名（`keep_old_name_as_alias`）、全量/增量（`add_aliases`/`remove_aliases`）别名编辑、原子 `promote_alias`、大小写就地调整与 `409` 冲突提示；支持合并与 SmartList ID 级联；CLI 侧通过 `markhub tags list\|create\|update\|merge\|delete` 复用同一套 REST 契约 |
| **Agent 重构** | `GET / PUT /guide` | 读写个人整理规则 Markdown |
| | `GET /export/digest`、`GET /export/structure` | 导出 NDJSON 全库紧凑摘要与当前 `structure.yaml` |
| | `POST /plans`、`GET /plans`、`GET /plans/{id}`、`POST /plans/{id}/apply`、`POST /plans/{id}/discard` | 提交 YAML 生成 Dry-run 计划、查看 `/plans/:id` 预览数据、原子应用（自动快照）或放弃 |
| | `GET /snapshots`、`GET /snapshots/{id}/diff`、`POST /snapshots/{id}/restore` | 查看快照列表、与当前结构对比、一键恢复结构（恢复前再打一次 `pre_rollback` 快照） |
| **导入与墓碑** | `POST /imports/raindrop`、`POST /imports/github`、`POST /imports/bilibili`、`GET /imports/jobs/{id}` | 首批三平台幂等导入与异步进度查询 |
| | `GET /tombstones`、`DELETE /tombstones/{id}` | 查看与解除墓碑 |
| **备份与配置** | `GET /export/full`、`POST /import/restore` | 带版本号全量 JSON（及 `?format=html\|csv`）导出与空库恢复 |
| | `GET / PUT /settings`、`POST /backups/webdav/run`、`GET /backups/webdav/history` | 出站代理、WebDAV 备份（定时/保留份数/凭据）、UI 偏好配置与备份记录 |

### 6.3 MCP 工具集（基于官方 `modelcontextprotocol/go-sdk`）

同时支持 **VPS 远程 Streamable HTTP（`/mcp`）** 与 **本机 `markhub mcp --stdio`**，刻意保持极简高杠杆的 **10 个深度工具**（避免暴露几十个碎接口耗尽 Agent 上下文）：

| 工具名 | 权限 | 用途 |
|---|---|---|
| `get_guide` / `update_guide` | RO / RW | 读取或修订个人整理规则 Markdown |
| `export_library_digest` | RO | 按条件导出全库紧凑摘要（支持按文件夹、Inbox、平台、标签分片） |
| `export_structure_yaml` | RO | 导出当前 `structure.yaml` 与 `structure_version` |
| `search_items` | RO | 元数据检索（返回命中字段高亮与片段） |
| `get_item_detail` / `update_item_title` | RO / RW | 读取单条完整 `note`、`meta` 与截断 README；或安全修正单条 `title`（结构上禁止修改 `note` 或删除条目） |
| `list_draft_tags` | RO | 列出全部待整理 `draft` 标签、使用次数及样例条目 |
| `propose_structure_plan` | RW | 提交修改后的 YAML 做 Dry-run 校验，返回终端摘要 + Web 预览链接 `/plans/:id` |
| `apply_plan` | RW | 确认应用指定 `PendingPlan`（自动打结构快照） |
| `list_snapshots` / `restore_snapshot` | RO / RW | 查看历史结构快照或一键恢复指定快照 |
| `batch_update_items` | RW | 轻量批量移动文件夹或增删标签（禁止覆盖 `note` 或硬删，支持 `dry_run`） |

---

## 7. WebDAV 自动备份与 Docker Compose 部署

### 7.1 WebDAV 自动备份流程

1. `worker` 按配置 Cron（默认如 `0 4 * * *`，可在设置页修改或关闭）触发 `backup_webdav` 任务，也支持设置页手动一键备份。
2. 备份执行器在临时目录中：
   - 对 SQLite 执行原子热备 `VACUUM INTO '/tmp/markhub.db'`（WAL 模式下不阻塞读写，且顺带压缩碎片）；
   - 生成一份带版本号的全量 `export.json`（不含明文凭据与 Session）；
   - 打包压缩为 `markhub-backup-YYYYMMDD-HHMMSS.tar.gz`（3.2k 条约 1–3MB，**不包含 `./data/thumbnails/`**）。
3. 通过标准 RFC 4918 WebDAV（兼容 Nextcloud / Alist / NAS / 坚果云等）`PUT` 上传至用户配置的远端目录，随后 `PROPFIND` 列出该目录下 `markhub-backup-*.tar.gz`，按配置的保留份数（默认 30，可配置）`DELETE` 超期旧包。

### 7.2 单服务 `docker-compose.yml` 与 Caddy 示例

```yaml
services:
  markhub:
    image: ghcr.io/ogas1024/markhub:latest             # 生产环境直接拉取 GHCR 镜像；本地开发可改为 build: .
    container_name: markhub
    restart: unless-stopped
    ports:
      - "127.0.0.1:8080:8080"
    volumes:
      - ./data:/data
    environment:
      TZ: Asia/Shanghai
      MARKHUB_DATA_DIR: /data
      MARKHUB_LISTEN: ":8080"
      MARKHUB_PUBLIC_URL: "${MARKHUB_PUBLIC_URL:-}"   # 生产 HTTPS 域名在 .env 中设置，如 https://markhub.example.com
      MARKHUB_SECRET_KEY: "${MARKHUB_SECRET_KEY}"     # 32-byte hex/base64，加密 DB 内第三方密钥
      MARKHUB_INIT_USER: "${MARKHUB_INIT_USER:-}"     # 仅首次空库初始化生效
      MARKHUB_INIT_PASS: "${MARKHUB_INIT_PASS}"       # 仅首次空库初始化生效
```

现有 Caddy 只需新增 3 行反代配置：

```caddyfile
markhub.example.com {
    reverse_proxy 127.0.0.1:8080
}
```

---

## 8. Web 前端设计方向（M1 审美与交互基线）

- **技术栈**：React 19 + TypeScript + Vite + Tailwind CSS + shadcn/ui + TanStack Query + `openapi-typescript`（打包后经 `go:embed` 内嵌进 Go 单二进制，部署零额外容器）。
- **视觉气质**：克制、高信息密度、精致耐看（对标 Linear / Raycast / Craft）——中性低饱和度灰阶基底（支持跟随系统的浅色 / 深色模式）、清晰的中文 + 等宽数字排版、克制的 1px 细边框与恰当留白、零浮夸渐变与花哨动效。
- **M1 核心视图**：
  1. **极简登录页**（可选 TOTP 二步验证码输入）；
  2. **主工作台**（左侧栏：简洁品牌区不裸露内部 `structure_version`，含 Inbox、带计数提醒的草稿标签、嵌套文件夹树、SmartList 视图树、正式标签快捷筛选与「标签管理」入口、回收站、待审计划［仅对未过期活跃计划亮起提醒计数，已过期草稿弱化提示］；主区：支持列表/卡片/表格三种通用视图切换［常规视图偏好持久化至 `localStorage`，SmartList 保留各自默认布局］，列表与卡片视图按「标题 → 文件夹/标签/元信息 → 弱化可点击 URL」层级排布，通用表格分列展示条目/文件夹/标签/时间［标题下方展示弱化可点击 URL，回收站提供还原与彻底清除操作］，各视图中的文件夹、Inbox 与标签徽章均可点击直接筛选，顶部 `⌘K` 搜索与命中字段高亮，右侧抽屉编辑标题/URL/标签/Markdown `note`；内置统一标签与别名管理面板 `TagsPanel`，提供 `全部`/`正式`/`草稿` 分栏、主名与别名实时检索高亮、直接新建标签、内联别名芯片增改删与一键「设为主名」原子互换，以及草稿超期提醒与 Agent 指令复制）；
     - 详情抽屉按 Item ID 隔离编辑状态，串行发送只含变更字段的 PATCH。文件夹和标签立即保存，标题与笔记防抖 700 ms，失焦立即提交。URL 单独显式提交，校验或冲突不影响其他修改。切换条目或离开工作台前等待标题探测与保存完成，旧响应只确认对应请求的值，保留请求期间的新输入。
  3. **待审计划审阅页（`/plans` 与 `/plans/:id`）**：单活跃草稿直达体验——存在待审计划时点击侧栏直接进入差异审阅（意图、过期一键放弃横幅、审阅期实时变更提醒、左右文件夹树对比、标签升格/合并表、搬迁抽样明细、确认执行/放弃）；无待审计划时显示空态、导出/手动提交 `structure.yaml`（仅在提交表单、过期横幅及次要元信息中展示 `base_version`）与默认折叠的历史记录；
  4. **结构快照页**：历史快照时间线、与当前结构差异统计、一键恢复结构；
  5. **导入与设置页**：Raindrop / GitHub / B 站 JSON 导入面板（带实时进度与墓碑列表）、API Token 管理、2FA、出站代理、WebDAV 定时备份配置与一键全量导出/恢复。

---

## 9. GitHub 工程化与 CI/CD 深度集成（Public 仓库）

仓库设为 **Public**（严守零个人数据、零密钥入库，个人状态仅存在于 VPS 本地 `./data` 与 `.env`），从而免费获得无限 GitHub Actions 额度、免登 GHCR 镜像拉取、完整主干保护与 CodeQL 安全扫描；统一以根目录 [mise.toml](../mise.toml) 锁定本机与 CI 工具链版本（CI 使用 `jdx/mise-action`）：

### 9.1 仓库治理与 AI 协作底座

- **主干保护 + PR 驱动重构**：`main` 分支开启保护（禁止直推，要求 CI 绿灯后 Squash Merge）。今后每次做大重构（哪怕是替换 HTTP 框架或重写存储层），都由人或外部 Agent 开独立分支提 PR，靠自动化门禁兜底。
- **Issues + Milestones + Projects**：
  - 建立 4 个 Milestone 严格对齐路线图：`M1`、`M2`、`M3`、`P3`；
  - 配置 `.github/ISSUE_TEMPLATE/`（Slice/Feature、Bug、重构提案）与 `.github/pull_request_template.md`（Checklist 核对 SQL 迁移、OpenAPI 契约、`GLOSSARY.md` 与验收用例）；
  - 平时在手机 GitHub App 随手记 Issue，电脑端直接把 `#编号` 交给 Agent 认领修复并在 PR 中 `Closes #N` 自动关单流转看板。
- **仓库级 Agent 指令**：根目录维护 [AGENTS.md](../AGENTS.md)（并同步 `.github/copilot-instructions.md`），声明领域词表、深度模块红线、`mise` 校验命令与安全边界。

### 9.2 GitHub Actions 流水线（`.github/workflows/`）

| 工作流 | 触发时机 | 职责 |
|---|---|---|
| **`ci.yml`** | 每次 PR；Push `main`（跳过纯文档/Skill/模板改动） | 通过 `jdx/mise-action` 装齐与本地一致的 Go/Node/pnpm/sqlc/golangci-lint：<br>① Go：`go test -race ./...` + `golangci-lint` + `sqlc generate` / `openapi.json` 零漂移校验；<br>② **跨语言规则一致性测试**：用同一份 `shared/url-rules.json` 同时跑 Go `urlnorm` 与 TS 规则单测；<br>③ Web：`pnpm typecheck`（消费 OpenAPI 生成类型）+ `lint` + `build`；<br>④ 扩展类型检查、Lint、测试、双浏览器构建与 XPI 打包；⑤ Docker 构建冒烟测试（不推送；PR 仅读取 `scope=docker` 缓存、仅 `push main` 以 `mode=min` 刷新缓存，关闭 `DOCKER_BUILD_RECORD_UPLOAD` 避免产生无用 `.dockerbuild` 产物） |
| **`release.yml`** | 按需推送 `v*` Tag（如 `v0.15.0`） | ① 原生构建 `linux/amd64` Docker 镜像（匹配 x86_64 VPS，零 QEMU 模拟开销，复用 `scope=docker` `mode=min` 缓存并关闭 `.dockerbuild` 产物上传）推送到公开 **GHCR**（`ghcr.io/ogas1024/markhub`）并附带 **Artifact Attestations** 构建来源证明；<br>② 编译本机用的跨平台 CLI/MCP 单二进制（`darwin_arm64` 给本机 Mac、`linux_amd64` 等）+ `checksums.txt` 自动发布到 **GitHub Releases**（同步 Tag 版本至 Zen/Firefox `.xpi` 扩展包；配置 AMO Secrets 时自动 `unlisted` 签名并发布 `updates.json` 供 `update_url` 自动更新，未配置时回退至未签名 `.xpi`）；<br>③ 依据 `.github/release.yml` 按 PR Label 自动生成分类 Changelog |
| **`codeql.yml`** | Push `main`（跳过纯文档/Skill 改动）+ 每周定时 | 对 Go 与 TypeScript 做静态安全扫描，重点守护公网 443 鉴权、SQL 拼接、SSRF 与 XSS（不在每次 PR 重复扫描以节省 Runner 时长） |

### 9.3 安全防护与依赖保鲜

- **Secret Scanning + Push Protection**：强拦截任何意外提交的 `MARKHUB_SECRET_KEY`、GitHub PAT、Raindrop Token、WebDAV 密码或 B 站 Cookie。
- **Dependabot**（`.github/dependabot.yml`）按月错峰（每月 1–4 日）依次检查 Go、Web、扩展与 Docker 镜像，每项合并为 1 组 PR（`open-pull-requests-limit: 1`），显著减少常态 CI 噪音；安全漏洞更新仍由 GitHub 实时独立推送，不受月度周期限制。
- **自动合并**（`.github/workflows/dependabot.yml`）由 CI 成功完成事件触发，只读取 GitHub API，不检出 PR 代码或下载构建产物。确认本仓库 Dependabot PR 只有一个经签名验证的提交，且与通过测试的提交一致时启用 GitHub 原生 squash 自动合并。仓库须开启 Allow auto-merge，`main` 要求分支跟上最新提交且 Go、Web、Extension、Docker 四项 CI 全部通过。卡住或失败的依赖更新由 `/iterate` 定期复核。

### 9.4 VPS 更新衔接与迁移保护（基于公开 GHCR）

`docker-compose.yml` 生产态直接指向公开 GHCR 镜像（`image: ghcr.io/ogas1024/markhub:latest` 或锁定具体版本 Tag），**VPS 无需拉源码、无需在 VPS 本地编译、无需配置镜像仓库凭据**：
- 手动升级仅需执行 `docker compose pull && docker compose up -d`；
- 自动跟进最新版可使用仓库内置的 [deploy/update.sh](../deploy/update.sh) 配合 `deploy/markhub-update.{service,timer}`（每 10 分钟拉取检查 Digest，仅在更新时重启，校验 `/healthz` 失败时自动回退至旧镜像）；
- 数据库迁移保护：`store.Open` 检测到已初始化库存在待执行 SQL 迁移时，会先通过 `VACUUM INTO` 自动生成 `/data/pre-migrate-backups/markhub-pre-migrate-*.db` 冷备（滚动保留最近 5 份）；需要人工准备 `.env` 或执行 `export.json` 逻辑重构迁移的版本，合入 `main` 后暂缓打 Tag，待 VPS 就绪再发正式版；
- 保持「VPS 主动拉取」模式，不把 VPS SSH 私钥放进 GitHub Secrets，也不对公网 Runner 暴露 SSH。

---

## 10. M1 垂直切片开发计划（建议顺序）

采用「每个切片对应独立 GitHub Issue / PR、端到端可测、可验证验收用例」的推进方式：

| 切片 | 内容 | 对应验收 |
|---|---|---|
| **S1 骨架、CI 与安全底座** | `mise.toml`、Go/Web 仓库初始化、`.github/`（CI / Release / CodeQL / Dependabot / 模板）、SQLite 迁移 + `sqlc`、AES 凭据加密、单管理员鉴权/限流/2FA/API Token、Chi + Huma OpenAPI 3.1 导出、`Dockerfile` & `docker-compose.yml` | A01 |
| **S2 核心库与检索** | `shared/url-rules.json` + `urlnorm`（Go/TS 双端一致性测试）、Item/Folder/双语 Tag/Tombstone CRUD、混合 FTS5+短词检索与字段高亮、封面 WebP 异步抓图 | A04, A05 |
| **S3 搬家导入器** | 幂等导入引擎 + 墓碑校验 + Raindrop（API/导出文件）+ GitHub GraphQL（含 16KB README）+ B 站 JSON 导入（含 BiliShelf 兼容 + 原分组可选转草稿标签） | A02, A03 |
| **S4 Agent 重构闭环** | `Guide`、NDJSON 摘要导出、`structure.yaml` 导出/校验/Diff/`PendingPlan`、自动 `StructureSnapshot` 与回滚、远程 CLI + MCP Server（Streamable HTTP & Stdio） | A06, A07 |
| **S5 备份与优雅 Web UI** | 全量 JSON 导出/空库恢复、WebDAV 可配置定时备份、React 前端主工作台 + `/plans/:id` 预览页 + 快照页 + 导入与设置页 | A08 |
