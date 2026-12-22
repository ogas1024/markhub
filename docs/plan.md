# MarkHub 分会话开发编排计划（M1–M3）

> 本文档将 MarkHub 的开发拆分为**「单会话可高质量闭环、上下文明晰、1 Issue = 1 分支 = 1 PR」**的独立任务单元。
> 每次新开一个 Agent 会话时，只需从 `main` 切出对应分支，按本文档中的单会话提示词启动即可，避免长会话上下文膨胀导致的质量衰减。

---

## 1. 会话依赖拓扑（DAG）

```mermaid
flowchart LR
    S1["S1 (#1 / PR #6)<br/>骨架、CI、SQLite 与安全底座"]
    S2a["S2a (#2)<br/>共享 URL 规则 + 核心 CRUD<br/>+ 双语标签 + 墓碑"]
    S2b["S2b (#7)<br/>混合中文检索高亮 + 异步队列<br/>+ 代理/防SSRF + WebP 封面"]
    S3["S3 (#3)<br/>幂等导入引擎<br/>Raindrop / GitHub / B站 JSON"]
    S4a["S4a (#4)<br/>Guide + Digest + YAML Plan<br/>+ 自动结构快照回滚"]
    S4b["S4b (#8)<br/>远程 markhub CLI<br/>+ 官方 Go MCP Server"]
    S5a["S5a (#5)<br/>全量 JSON 导出恢复<br/>+ 坚果云 WebDAV 自动备份"]
    S5b["S5b (#9)<br/>优雅 React Web 主工作台<br/>+ /plans/:id + 设置页"]

    M2_1["M2-1<br/>SmartList 纯查询视图"]
    M2_2["M2-2<br/>内置轻量 AI 推荐与中文摘要"]
    M2_3["M2-3<br/>Zen 浏览器扩展与 B站一键同步"]
    M3["M3<br/>/start 启动页 + TG Bot + PWA + 扩展平台"]

    S1 --> S2a
    S2a --> S2b
    S2a --> S4a
    S2b --> S3
    S4a --> S4b
    S2b --> S5a
    S4a --> S5a
    S3 --> S5b
    S4a --> S5b
    S5a --> S5b
    S5b --> M2_1
    S5b --> M2_2
    M2_2 --> M2_3
    M2_1 --> M3
    M2_3 --> M3
```

> **并行提示**：
> - **S1 合并进 `main` 后**，按顺序执行 `S2a`；
> - **S2a 合并后**，`S2b` 与 `S4a` 互不阻塞（可顺序也可分不同会话并行）；
> - **S2b 合并后**，可并行推进 `S3` 与（等 `S4a` 就绪后的）`S5a`；
> - **S4a 合并后**，即可推进 `S4b`；
> - **S3 + S4a + S5a 全部合并后**，进入 `S5b` 一次性基于完整 OpenAPI 3.1 契约交付高质量 React Web UI，至此 **M1 完整交付**。

---

## 2. M1 会话任务清单（可直接按序新开会话执行）

### 前置收尾：合并 S1（PR #6）

- 合并 https://github.com/ogas1024/markhub/pull/6 （Squash Merge，自动关闭 `#1`）
- 建议在 GitHub 仓库设置开启 `main` 分支保护（要求 CI 绿灯合并、开启 Secret Scanning & Push Protection）

---

### 会话 1 — S2a：共享 URL 规则、核心书签 CRUD、双语标签与墓碑

- **GitHub Issue**：`#2` · **分支**：`feat/s2a-core-library` · **前置**：PR #6 已合并到 `main`
- **交付范围**：
  1. `shared/url-rules.json` + `internal/urlnorm`：实现声明式 URL 规范化（去跟踪参数 + 4 种 `kind` + `platform` + `canonical_key` / `external_id`），补充 **Go 单测 + `web/` TS 规则单测**并接入 `.github/workflows/ci.yml` 确保双端 100% 一致。
  2. `internal/store/queries/{folders,tags,items,tombstones}.sql` + `sqlc generate`：补齐文件夹、双语标签（含 `tag_aliases` 事务同步）、条目、回收站与墓碑查询。
  3. `internal/core/library.go`：
     - Folder 无限嵌套 CRUD、同级防重名、防循环移动、合并文件夹（维护 `structure_version` 递增）；
     - 双语 Tag CRUD（`name_en` / `name_zh` / `aliases` / `formal` / `draft` / 浅层 2 级 `parent_id` 与父级汇总）、草稿计数与超期提醒统计、合并标签（可选转别名）；
     - Item CRUD + 精确去重（重复收藏返回 `duplicate: true` 与已有条目信息，支持 `POST /api/v1/ingest` 与 `POST /api/v1/items/check-url`）、软删进回收站、还原、**彻底清除 Purge（仅 Web Session 允许，写入 Tombstone）**、Tombstone 查看/解除、全库 `reclassify` 命令。
  4. `internal/transport/httpapi/` 注册对应 OpenAPI 3.1 端点 + `mise run gen` + 覆盖验收用例 **A04、A05** 的集成测试。
- **新会话启动提示词**：
  > 请阅读 `AGENTS.md`、`GLOSSARY.md`、`docs/architecture.md` 和 `docs/plan.md`，从最新的 `main` 切出分支 `feat/s2a-core-library`，按 `docs/plan.md` 完成 **S2a（Issue #2）** 的全部实现、测试、`mise run gen` 与 `mise run check`，并提交关联 `Closes #2` 的 PR，等待 CI 全绿。

---

### 会话 2 — S2b：混合元数据检索高亮、异步任务队列与本地 WebP 封面缓存

- **GitHub Issue**：`#7` · **分支**：`feat/s2b-search-worker-thumbs` · **前置**：`S2a (#2)` 已合并
- **交付范围**：
  1. **混合检索与命中高亮**：在 `internal/store` 维护 `items_search` + `items_fts`（trigram）事务同步与全库 `ReindexSearch()`；实现 `SearchItems`（≥ 3 字符走 FTS5 trigram、1–2 字符自动回退 `items_search LIKE`，支持与文件夹子树、双语标签父级汇总、`platform`、`kind` 联合筛选）；在 `internal/core` 对当前页结果生成结构化命中字段高亮片段 `matches: [{field, snippet}]`。
  2. **统一出站代理与防 SSRF**：`internal/adapter/proxyhttp`（支持全局/分项 HTTP/SOCKS5 代理、拦截私网/回环 IP 防 SSRF、限制跳转与响应大小）。
  3. **进程内异步任务队列**：`internal/worker`（基于 `jobs` 表的轮询消费、指数退避重试、优雅停机）。
  4. **封面本地 WebP 持久化**：`internal/adapter/thumbnail`（拉取远端封面，必要时带 B 站 Referer 或走代理，纯 Go 或轻量编码压缩为 WebP 存入 `./data/thumbnails/`），注册鉴权保护的 `GET /api/v1/thumbnails/{item_id}`（带 `ETag`）。
  5. 覆盖中文单字/双字/长词/标签别名/笔记检索与防 SSRF 的测试，更新 OpenAPI 契约。
- **新会话启动提示词**：
  > 请阅读 `AGENTS.md`、`docs/architecture.md` 和 `docs/plan.md`，从最新的 `main` 切出分支 `feat/s2b-search-worker-thumbs`，完成 **S2b（Issue #7）** 的混合检索高亮、防 SSRF 代理客户端、进程内任务队列与本地 WebP 封面缓存，跑通 `mise run gen` 与 `mise run check`，提交 `Closes #7` 的 PR 并确认 CI 全绿。

---

### 会话 3 — S3：幂等导入引擎与首批三大平台导入（Raindrop / GitHub / B 站 JSON）

- **GitHub Issue**：`#3` · **分支**：`feat/s3-importers` · **前置**：`S2b (#7)` 已合并
- **交付范围**：
  1. `internal/core/importer.go`：通用幂等导入编排（`(platform, external_id)` 与 `canonical_key` 去重、先查 Tombstone 跳过已删项、绝不覆盖个人标题/文件夹/正式标签/`note`、可选将原分组名一次性转为 `draft` 标签、自动投递封面抓图任务、实时记录任务进度与统计报告）。
  2. `internal/adapter/raindrop`：支持官方 API Token 与导出文件（HTML/CSV/JSON），可选沿用原 Collection 文件夹树或全进 Inbox，原标签进 `draft`，高亮（Highlights）格式化拼入 `note`。
  3. `internal/adapter/github`：服务端 PAT GraphQL 拉取全量 Stars、`starredAt`、Star Lists 名称、语言/Stars/Topics/archived/pushedAt 及截断 README（前 16KB 文本），默认走代理、直连兜底。
  4. `internal/adapter/bilibili`：统一 B 站 JSON 导入解析器（兼容 BiliShelf 导出 JSON 与后续 M2 Zen 扩展推送格式，支持收藏夹与关注 UP 主 `kind=account`），附带一个轻量本机导出说明/脚本（**Cookie 永不上服务器**）。
  5. 注册 `/api/v1/imports/{raindrop,github,bilibili}` 与 `/api/v1/imports/jobs/{id}`，编写覆盖验收用例 **A02、A03** 的离线 Mock 集成测试。
- **新会话启动提示词**：
  > 请阅读 `AGENTS.md`、`docs/architecture.md`、`docs/research.md` 和 `docs/plan.md`，从最新的 `main` 切出分支 `feat/s3-importers`，完成 **S3（Issue #3）** 的幂等导入引擎与 Raindrop / GitHub / B 站 JSON 导入器（含 A02、A03 测试），跑通 `mise run gen` 与 `mise run check`，提交 `Closes #3` 的 PR 并确认 CI 全绿。

---

### 会话 4 — S4a：结构即代码 YAML、Dry-run 变更计划与自动结构快照回滚

- **GitHub Issue**：`#4` · **分支**：`feat/s4a-structure-snapshots` · **前置**：`S2a (#2)` 已合并
- **交付范围**：
  1. `Guide` 读写（`GET / PUT /api/v1/guide`）与全库紧凑摘要导出（`GET /api/v1/export/digest` NDJSON，支持按文件夹/Inbox/平台/标签筛选）。
  2. `internal/core/structure.go`：
     - 导出当前 `structure.yaml`（含 `structure_version`、文件夹树、双语标签表、条目映射）；
     - 严格解析与校验目标 YAML：`base_version` 乐观锁、`new:<alias>` 临时引用、文件夹无环与非空删除拦截、标签深度 ≤ 2 与 `name_en` 唯一、`tag_merges`（可选加别名 + 级联更新 SmartList ID）、`item_mode: partial|full`、**语法层禁止修改 `note` 或删除条目**；
     - Dry-run 计算 `PendingPlan`（树对比、标签变化表、按「原文件夹 → 新文件夹」分组的搬迁计数与抽样标题）；
     - 事务应用 Plan 前自动保存 gzipped `StructureSnapshot`（含当时 `Guide` 副本）并递增 `structure_version`；
     - 快照列表、快照与当前结构 Diff、一键恢复结构（恢复前自动再打一次 `pre_rollback` 快照，绝不动条目 `note` 与元数据）。
  3. 轻量增量批量端点（仅移动/改标签，禁止覆写 `note` 或硬删，支持 `dry_run`），注册全部 HTTP 端点并编写覆盖 **A06、A07** 的完整测试。
- **新会话启动提示词**：
  > 请阅读 `AGENTS.md`、`GLOSSARY.md`、`docs/architecture.md` 和 `docs/plan.md`，从最新的 `main` 切出分支 `feat/s4a-structure-snapshots`，完成 **S4a（Issue #4）** 的 Guide、NDJSON 摘要、`structure.yaml` 校验/Diff/`PendingPlan` 与自动 `StructureSnapshot` 回滚（含 A06、A07 测试），跑通 `mise run gen` 与 `mise run check`，提交 `Closes #4` 的 PR 并确认 CI 全绿。

---

### 会话 5 — S4b：外部 Agent 双端入口（远程 `markhub` CLI + 官方 Go MCP Server）

- **GitHub Issue**：`#8` · **分支**：`feat/s4b-cli-mcp` · **前置**：`S4a (#4)` 与 `S2b (#7)` 已合并
- **交付范围**：
  1. `internal/transport/cli`：基于 `MARKHUB_URL` + `MARKHUB_TOKEN` 远程调用 VPS REST API 的完整子命令：
     - `markhub digest` / `markhub export-structure` / `markhub guide get|set`
     - `markhub plan apply <file.yaml>`（终端打印清晰 Diff 摘要 + Web 预览链接 `/plans/:id`） / `markhub apply <plan_id>`
     - `markhub snapshots list|diff|restore` / `markhub tags list --draft` / `markhub search <query>`
  2. `internal/transport/mcp`：引入官方 `github.com/modelcontextprotocol/go-sdk/mcp`，暴露架构文档 §6.3 的 **10 个高杠杆深度工具**：
     - 在 `markhub serve` 挂载受 Bearer Token 鉴权的远程 Streamable HTTP `/mcp`；
     - 提供本机 `markhub mcp --stdio` 桥接模式（通过 HTTPS 调远程 VPS，兼容任何本地 Stdio MCP 客户端）；
     - 严格校验 `read_only` Token 拒绝写工具调用。
  3. 补充 CLI 与 MCP 端到端测试（验证 `read_only` / `read_write` 权限隔离与完整重构链路），更新 `README.md` 中的外部 Agent 接入示例。
- **新会话启动提示词**：
  > 请阅读 `AGENTS.md`、`docs/architecture.md` 和 `docs/plan.md`，从最新的 `main` 切出分支 `feat/s4b-cli-mcp`，完成 **S4b（Issue #8）** 的远程 CLI 与官方 Go MCP Server（Streamable HTTP `/mcp` + `mcp --stdio`），跑通 `mise run check`，提交 `Closes #8` 的 PR 并确认 CI 全绿。

---

### 会话 6 — S5a：版本化全量导出恢复、坚果云 WebDAV 自动备份与设置 API

- **GitHub Issue**：`#5` · **分支**：`feat/s5a-backup-settings` · **前置**：`S2b (#7)` 与 `S4a (#4)` 已合并
- **交付范围**：
  1. `internal/core/backup.go`：
     - 版本化全量 JSON 导出（条目、文件夹树、双语标签、SmartList、Guide、结构快照、墓碑；**严格排除 Sessions、API Tokens 与明文第三方密钥**）+ HTML 书签 + CSV 导出；
     - 空库恢复（仅 Web Session 允许，校验版本后原子导入并重建 `items_search`/`items_fts`，逐项一致）；
     - SQLite 在线热备 `VACUUM INTO` + `export.json` 打包为 `.tar.gz`（不含缩略图）。
  2. `internal/adapter/webdav` + `worker` 定时调度：支持坚果云 WebDAV 上传、列举与按可配置保留份数自动清理超期旧包；定时 Cron 表达式与保留份数可动态配置并支持手动一键触发。
  3. `GET / PUT /api/v1/settings`（出站代理、WebDAV 凭据加密存库且 GET 脱敏、UI 语言偏好）与 `/api/v1/backups/webdav/{run,history}`，编写覆盖 **A08** 的完整集成测试（含本地 Mock WebDAV Server）。
- **新会话启动提示词**：
  > 请阅读 `AGENTS.md`、`docs/architecture.md` 和 `docs/plan.md`，从最新的 `main` 切出分支 `feat/s5a-backup-settings`，完成 **S5a（Issue #5）** 的全量导出/空库恢复、坚果云 WebDAV 可配置自动备份与设置 API（含 A08 测试），跑通 `mise run gen` 与 `mise run check`，提交 `Closes #5` 的 PR 并确认 CI 全绿。

---

### 会话 7 — S5b：克制优雅的 React Web 主工作台、Plan 预览与设置页

- **GitHub Issue**：`#9` · **分支**：`feat/s5b-web-workbench` · **前置**：`S3 (#3)`、`S4a (#4)`、`S5a (#5)` 均已合并
- **交付范围**：
  1. 延续 S1 的克制低饱和度现代效率工具审美（支持系统浅/深色切换、中英文与等宽数字清晰排版、零浮夸渐变），全部接口强类型消费 `web/src/api/generated/schema.d.ts`。
  2. **主工作台**：左侧栏（Inbox 计数、带超期/数量提醒徽章的 `草稿标签 (N)` 与一键复制整理指令、可折叠嵌套文件夹树、回收站、待审计划）；主内容区（支持列表 / 视频卡片 / 仓库表格切换、快速保存 URL 弹窗、顶部 `⌘K` 全局命令面板与元数据检索**命中字段高亮**）；右侧详情抽屉（编辑自定义标题、双语标签自动补全与零压建草稿、Markdown `note` 编辑器、软删/还原/彻底清除）。
  3. **待审计划预览页（`/plans/:id`）**：意图与统计摘要、左右文件夹树对比、标签升格/合并表、按「原文件夹 → 新文件夹」分组的搬迁样本抽查、一键确认执行或放弃。
  4. **结构快照页**：历史快照时间线、与当前结构差异统计、一键恢复结构。
  5. **导入与设置页**：Raindrop / GitHub / B 站 JSON 导入面板（带实时进度与墓碑列表/解除）、安全（2FA、改密、API Token）、出站代理、坚果云 WebDAV 备份配置/历史与全量导出恢复。
  6. 补齐关键交互 Vitest 测试与端到端生产构建验证（`Dockerfile` 内嵌构建成功），准备打 **`v0.1.0` Tag** 触发首次 GHCR + Releases 发布！
- **新会话启动提示词**：
  > 请阅读 `AGENTS.md`、`docs/requirements.md`、`docs/architecture.md` 和 `docs/plan.md`，从最新的 `main` 切出分支 `feat/s5b-web-workbench`，完成 **S5b（Issue #9）** 的完整 React Web 主工作台、`/plans/:id` 预览页、快照页与导入/设置页，跑通 `mise run check` 与 `pnpm --dir web run build`，提交 `Closes #9` 的 PR 并确认 CI 全绿。

---

## 3. M2 & M3 后续会话规划（M1 稳定运行后按需拆 Issue）

| 阶段 | 会话单元 | 核心范围与对应验收 |
|---|---|---|
| **M2-1** | SmartList 纯查询视图 | `query_ast` 解析执行引擎、父子嵌套、内部 ID 绑定抗重构级联（A12）、前端视图编辑器与按类型默认展示 |
| **M2-2** | 内置轻量 AI 接入 | 主+备 OpenAI 兼容 API（禁本地模型）、保存弹窗实时推荐文件夹与已有正式标签、后台异步生成中文用途摘要与隐私文件夹开关（A09、A10） |
| **M2-3** | Zen / Firefox 浏览器扩展 | `extension/`（复用 `shared/url-rules.json`）、本地规范化键缓存零上报即时已收藏标识、一键保存弹窗（含 AI 推荐）、B 站收藏/关注一键采集推送（A11） |
| **M3-1** | `/start` 启动页与移动端 PWA | JSON + 可选 CSS 驱动的 3 模块轻量启动页 `/start`、响应式与 PWA 系统分享 |
| **M3-2** | Telegram Bot 与扩展平台导入 | 进程内代理长轮询 TG Bot（URL-only + 内联归档按钮）、YouTube / X / 论坛导入 |

---

## 4. 每个新会话的通用执行铁律

1. **起步先同步 `main`**：`git checkout main && git pull` → 按任务表切出独立分支。
2. **只做本会话切片**：不顺手蔓延到下游切片，保持 PR 精炼易审。
3. **契约与测试闭环**：改完 SQL / HTTP / `url-rules.json` 后必跑 `mise run gen` + `mise run check`，零漂移、零竞态、零 lint 错误后再推分支提 PR。
4. **全自动闭环收尾**：由 Agent 全程完成提 PR、等待 GitHub Actions CI 全绿、Squash Merge 合并进 `main`、删除分支并同步本地 `main`，不要求用户手动点 GitHub 按钮。
5. **公网零泄密**：严禁把 `.env`、个人书签导出、Cookie、Token 或本地 `.db` 提交进仓库。
