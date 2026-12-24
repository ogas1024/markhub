# MarkHub 分会话开发编排计划（M1–M3）

> 本文档将 MarkHub 的多阶段里程碑或大型重构拆分为**「单会话可高质量闭环、上下文明晰、1 Issue = 1 分支 = 1 PR」**的独立任务单元。
> 配合仓库内 Skill [.agents/skills/run-plan/SKILL.md](../.agents/skills/run-plan/SKILL.md) 使用：当下方队列存在未完成切片时，新开会话只需说 **「按计划继续」**（默认执行 `#1 首要任务`）或 **「做 <切片ID>」**；日常离散 Bug、UI 打磨与小功能维护走 `feedback` + `iterate`（基于 GitHub Issues）。

---

## 0. 当前状态与待办队列（实时维护）

> **M1–M3 全部规划切片已收官并发布 `v0.3.0`**：当前进入日常自用打磨与持续演化期（由 `feedback` + `iterate` Skill 驱动 GitHub Issues 迭代）。若未来开启远期 P3 或大型跨会话架构重构，可在此重填切片队列并重新启用 `run-plan` Skill。

### 首要任务（默认执行）

- 暂无（M1–M3 已收官并发布 `v0.3.0`；日常维护请通过 `feedback` 讨论建单、`iterate` 自动编排交付）。

### 其他已解锁（可指定执行或并行）

- 暂无。

### 后续待解锁队列

- 远期按需能力（P3，见 `docs/requirements.md` §9）：5 态健康与 LLM 停放域名检测、可插拔内容归档任务、视体验决定的原生移动端 App。

### 已完成

| 切片 | Issue | PR | 核心交付 |
|---|---|---|---|
| **S1** | `#1` | `#6` | 骨架、CI/CodeQL、SQLite 迁移、`sqlc`、单管理员鉴权/2FA/API Token、OpenAPI 3.1 |
| **S2a** | `#2` | `#21` | 共享 `url-rules.json`（Go/TS 一致性）、Folder/双语 Tag/Item/Tombstone CRUD、`reclassify` |
| **S2b** | `#7` | `#22` | 混合中文检索高亮（FTS5 trigram + 1–2 字回退）、防 SSRF 代理客户端、异步队列、纯 Go WebP 封面缓存 |
| **S3** | `#3` | `#24` | 幂等导入引擎（墓碑拦截、凭据加密与清理、原分组一次性转草稿标签）+ Raindrop API/导出 + GitHub GraphQL（16KB README）+ B 站统一 JSON |
| **S4a** | `#4` | `#25` | `Guide` + NDJSON 紧凑摘要 + `structure.yaml` 严格校验/Dry-run 变更计划 + 自动 gzipped 结构快照回滚 + 安全轻量批量更新 |
| **S4b** | `#8` | `#27` | 远程 `markhub` CLI + 官方 Go MCP Server（VPS Streamable HTTP `/mcp` + 本机 `markhub mcp --stdio` 桥接，10 组工具，RO/RW 权限隔离） |
| **S5a** | `#5` | `#29` | 版本化全量 JSON 导出恢复（含 HTML/CSV，严排凭据/Session/Token）、SQLite `VACUUM INTO` 热备打包、坚果云 WebDAV 自动/手动备份与保留清理、动态 Cron 调度及加密设置 API |
| **S5b** | `#9` | `#30` | 克制优雅的 React Web 主工作台（三栏布局、列表/视频卡片/仓库表格、`⌘K` 检索高亮、双语标签与 Markdown 笔记抽屉、草稿标签整理提醒）、`/plans/:id` 树对比与搬迁预览、结构快照时间线回滚、平台导入/墓碑及设置页 |
| **M2-1** | `#31` | `#32` | SmartList 100% 纯查询无状态视图（`query_ast` 解析与 2 值 SQLite 编译、人类可读表达式互转、父子嵌套继承、按类型自动推导默认展示与排序、AST 感知的文件夹/标签重构合并与快照回滚 ID 级联 A12、前端侧栏视图树 + 可视化/表达式编辑器 + `⌘K` 一键存为视图） |
| **M2-2** | `#33` | `#34` | 内置轻量外部 AI 接入（`adapter/llm` 主+备 OpenAI 兼容自动回退与 SSRF 禁本地模型、AES-256-GCM 加密设置 API 与连通测试、保存弹窗实时推荐已有非隐私文件夹与 `formal` 正式标签 + 零信任校验与断网静默降级 A10、后台按内容哈希+提示词版本缓存生成中文用途摘要与检索关键词、暂停/续跑与存量补全、祖先链隐私文件夹严格排除、15 条中文用途回忆 Top-5 召回与高亮验收 A09、React 设置页/保存弹窗/详情抽屉完整集成） |
| **M2-3** | `#35` | `#36` | Zen / Firefox 跨浏览器扩展与 B 站一键同步（`extension/` 复用 `shared/url-rules.json` 与三端一致性测试、本地 SHA-256 规范化键缓存零浏览上报即时高亮图标、B 站/YouTube/GitHub Shadow DOM 轻量浮标、一键保存弹窗含双语标签与异步 AI 推荐及分 P/时间点追加、后台 WBI 签名+BiliShelf 抖动节流+`-352` 退避的 B 站自建/合集收藏与关注 UP 主一键同步且无 `cookies` 权限 Cookie 不离浏览器 A11、CI/Release `.xpi` 与 Dependabot 集成） |
| **M3-1** | `#42` | `#43` | `/start` 轻量启动页与响应式 Web / PWA（`core.StartPage` 多预设 JSON + 作用域隔离自定义 CSS 持久化与安全校验、`GET/PUT /api/v1/start-page` + 单次往返 `/api/v1/start-page/view` + 全量导出恢复与 `markhub start-page get|set` CLI、不劫持 Zen 新标签页 D23、3 模块极简 `/start` 与 `localStorage` 秒开缓存、移动端响应式滑出详情抽屉与小屏适配、PWA Manifest / 仅缓存静态壳层的 Service Worker 与 `/share` 系统分享快速收藏及未登录续接） |
| **M3-2** | `#44` | `#45` | Telegram Bot 代理长轮询与扩展平台导入（`adapter/telegram` + `core.Telegram` 进程内出站代理长轮询、`telegram_config_enc` AES-256-GCM 加密与严格 `allowed_chat_ids` 白名单、URL-only 入库至 Inbox 附带文字存 `note` 且纯文本友好提示留给 Stash、AI 推荐非隐私文件夹+正式标签与快捷文件夹内联归档按钮及断网降级 A10；YouTube OAuth/Takeout CSV/扩展 JSON、X `twitter-web-exporter`/扩展 JSON、论坛 Linux.DO Discourse/Reddit/NodeSeek/NGA 幂等导入与凭据用完擦除；Zen 扩展无 `cookies` 权限页内纯 DOM 批量采集推送及 Web 设置/导入页完整集成） |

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

## 2. M1 切片规格清单

> 切片执行规程统一由 [.agents/skills/run-plan/SKILL.md](../.agents/skills/run-plan/SKILL.md) 承载，此处仅保留各切片的交付范围与验收边界。

---

### [已完成] 会话 1 — S2a：共享 URL 规则、核心书签 CRUD、双语标签与墓碑

- **GitHub Issue**：`#2`（PR `#21` 已合并） · **分支**：`feat/s2a-core-library`
- **交付范围**：
  1. `shared/url-rules.json` + `internal/urlnorm`：实现声明式 URL 规范化（去跟踪参数 + 4 种 `kind` + `platform` + `canonical_key` / `external_id`），补充 **Go 单测 + `web/` TS 规则单测**并接入 `.github/workflows/ci.yml` 确保双端 100% 一致。
  2. `internal/store/queries/{folders,tags,items,tombstones}.sql` + `sqlc generate`：补齐文件夹、双语标签（含 `tag_aliases` 事务同步）、条目、回收站与墓碑查询。
  3. `internal/core/library.go`：
     - Folder 无限嵌套 CRUD、同级防重名、防循环移动、合并文件夹（维护 `structure_version` 递增）；
     - 双语 Tag CRUD（`name_en` / `name_zh` / `aliases` / `formal` / `draft` / 浅层 2 级 `parent_id` 与父级汇总）、草稿计数与超期提醒统计、合并标签（可选转别名）；
     - Item CRUD + 精确去重（重复收藏返回 `duplicate: true` 与已有条目信息，支持 `POST /api/v1/ingest` 与 `POST /api/v1/items/check-url`）、软删进回收站、还原、**彻底清除 Purge（仅 Web Session 允许，写入 Tombstone）**、Tombstone 查看/解除、全库 `reclassify` 命令。
  4. `internal/transport/httpapi/` 注册对应 OpenAPI 3.1 端点 + `mise run gen` + 覆盖验收用例 **A04、A05** 的集成测试。

---

### [已完成] 会话 2 — S2b：混合元数据检索高亮、异步任务队列与本地 WebP 封面缓存

- **GitHub Issue**：`#7`（PR `#22` 已合并） · **分支**：`feat/s2b-search-worker-thumbs`
- **交付范围**：
  1. **混合检索与命中高亮**：在 `internal/store` 维护 `items_search` + `items_fts`（trigram）事务同步与全库 `ReindexSearch()`；实现 `SearchItems`（≥ 3 字符走 FTS5 trigram、1–2 字符自动回退 `items_search LIKE`，支持与文件夹子树、双语标签父级汇总、`platform`、`kind` 联合筛选）；在 `internal/core` 对当前页结果生成结构化命中字段高亮片段 `matches: [{field, snippet}]`。
  2. **统一出站代理与防 SSRF**：`internal/adapter/proxyhttp`（支持全局/分项 HTTP/SOCKS5 代理、拦截私网/回环 IP 防 SSRF、限制跳转与响应大小）。
  3. **进程内异步任务队列**：`internal/worker`（基于 `jobs` 表的轮询消费、指数退避重试、优雅停机）。
  4. **封面本地 WebP 持久化**：`internal/adapter/thumbnail`（拉取远端封面，必要时带 B 站 Referer 或走代理，纯 Go 或轻量编码压缩为 WebP 存入 `./data/thumbnails/`），注册鉴权保护的 `GET /api/v1/thumbnails/{item_id}`（带 `ETag`）。
  5. 覆盖中文单字/双字/长词/标签别名/笔记检索与防 SSRF 的测试，更新 OpenAPI 契约。

---

### [已完成] 会话 3 — S3：幂等导入引擎与首批三大平台导入（Raindrop / GitHub / B 站 JSON）

- **GitHub Issue**：`#3`（PR `#24`） · **分支**：`feat/s3-importers` · **前置**：`S2b (#7)` 已合并
- **交付范围**：
  1. `internal/core/importer.go`：通用幂等导入编排（`(platform, external_id)` 与 `canonical_key` 去重、先查 Tombstone 跳过已删项、绝不覆盖个人标题/文件夹/正式标签/`note`、可选将原分组名一次性转为 `draft` 标签、自动投递封面抓图任务、实时记录任务进度与统计报告）。
  2. `internal/adapter/raindrop`：支持官方 API Token 与导出文件（HTML/CSV/JSON），可选沿用原 Collection 文件夹树或全进 Inbox，原标签进 `draft`，高亮（Highlights）格式化拼入 `note`。
  3. `internal/adapter/github`：服务端 PAT GraphQL 拉取全量 Stars、`starredAt`、Star Lists 名称、语言/Stars/Topics/archived/pushedAt 及截断 README（前 16KB 文本），默认走代理、直连兜底。
  4. `internal/adapter/bilibili`：统一 B 站 JSON 导入解析器（兼容 BiliShelf 导出 JSON 与后续 M2 Zen 扩展推送格式，支持收藏夹与关注 UP 主 `kind=account`），附带一个轻量本机导出说明/脚本（**Cookie 永不上服务器**）。
  5. 注册 `/api/v1/imports/{raindrop,github,bilibili}` 与 `/api/v1/imports/jobs/{id}`，编写覆盖验收用例 **A02、A03** 的离线 Mock 集成测试。

---

### [已完成] 会话 4 — S4a：结构即代码 YAML、Dry-run 变更计划与自动结构快照回滚

- **GitHub Issue**：`#4`（PR `#25`） · **分支**：`feat/s4a-structure-snapshots` · **前置**：`S2a (#2)` 已合并
- **交付范围**：
  1. `Guide` 读写（`GET / PUT /api/v1/guide`）与全库紧凑摘要导出（`GET /api/v1/export/digest` NDJSON，支持按文件夹/Inbox/平台/标签筛选）。
  2. `internal/core/structure.go`：
     - 导出当前 `structure.yaml`（含 `structure_version`、文件夹树、双语标签表、条目映射）；
     - 严格解析与校验目标 YAML：`base_version` 乐观锁、`new:<alias>` 临时引用、文件夹无环与非空删除拦截、标签深度 ≤ 2 与 `name_en` 唯一、`tag_merges`（可选加别名 + 级联更新 SmartList ID）、`item_mode: partial|full`、**语法层禁止修改 `note` 或删除条目**；
     - Dry-run 计算 `PendingPlan`（树对比、标签变化表、按「原文件夹 → 新文件夹」分组的搬迁计数与抽样标题）；
     - 事务应用 Plan 前自动保存 gzipped `StructureSnapshot`（含当时 `Guide` 副本）并递增 `structure_version`；
     - 快照列表、快照与当前结构 Diff、一键恢复结构（恢复前自动再打一次 `pre_rollback` 快照，绝不动条目 `note` 与元数据）。
  3. 轻量增量批量端点（仅移动/改标签，禁止覆写 `note` 或硬删，支持 `dry_run`），注册全部 HTTP 端点并编写覆盖 **A06、A07** 的完整测试。

---

### [已完成] 会话 5 — S4b：外部 Agent 双端入口（远程 `markhub` CLI + 官方 Go MCP Server）

- **GitHub Issue**：`#8`（PR `#27`） · **分支**：`feat/s4b-cli-mcp` · **前置**：`S4a (#4)` 与 `S2b (#7)` 已合并
- **交付范围**：
  1. `internal/transport/cli`：基于 `MARKHUB_URL` + `MARKHUB_TOKEN` 远程调用 VPS REST API 的完整子命令：
     - `markhub digest` / `markhub export-structure` / `markhub guide get|set`
     - `markhub plan apply <file.yaml>`（终端打印清晰 Diff 摘要 + Web 预览链接 `/plans/:id`） / `markhub apply <plan_id>`
     - `markhub snapshots list|diff|restore` / `markhub tags list --draft` / `markhub search <query>`
  2. `internal/transport/mcp`：引入官方 `github.com/modelcontextprotocol/go-sdk/mcp`，暴露架构文档 §6.3 的 **10 个高杠杆深度工具**：
     - 在 `markhub serve` 挂载受 Bearer Token 鉴权的远程 Streamable HTTP `/mcp`；
     - 提供本机 `markhub mcp --stdio` 桥接模式（通过 HTTPS 透明桥接远程 VPS `/mcp`，兼容任何本地 Stdio MCP 客户端且工具定义单一真源）；
     - 严格校验 `read_only` Token 拒绝写工具调用。
  3. 补充 CLI 与 MCP 端到端测试（验证 `read_only` / `read_write` 权限隔离与完整重构链路），更新 `README.md` 中的外部 Agent 接入示例。

---

### [已完成] 会话 6 — S5a：版本化全量导出恢复、坚果云 WebDAV 自动备份与设置 API

- **GitHub Issue**：`#5`（PR `#29`） · **分支**：`feat/s5a-backup-settings` · **前置**：`S2b (#7)` 与 `S4a (#4)` 已合并
- **交付范围**：
  1. `internal/core/backup.go`：
     - 版本化全量 JSON 导出（条目、文件夹树、双语标签、SmartList、Guide、结构快照、墓碑；**严格排除 Sessions、API Tokens 与明文第三方密钥**）+ HTML 书签 + CSV 导出；
     - 空库恢复（仅 Web Session 允许，校验版本后原子导入并重建 `items_search`/`items_fts`，逐项一致）；
     - SQLite 在线热备 `VACUUM INTO` + `export.json` 打包为 `.tar.gz`（不含缩略图）。
  2. `internal/adapter/webdav` + `worker` 定时调度：支持坚果云 WebDAV 上传、列举与按可配置保留份数自动清理超期旧包；定时 Cron 表达式与保留份数可动态配置并支持手动一键触发。
  3. `GET / PUT /api/v1/settings`（出站代理、WebDAV 凭据加密存库且 GET 脱敏、UI 语言偏好）与 `/api/v1/backups/webdav/{run,history}`，编写覆盖 **A08** 的完整集成测试（含本地 Mock WebDAV Server）。

---

### [已完成] 会话 7 — S5b：克制优雅的 React Web 主工作台、Plan 预览与设置页

- **GitHub Issue**：`#9`（PR `#30`） · **分支**：`feat/s5b-web-workbench` · **前置**：`S3 (#3)`、`S4a (#4)`、`S5a (#5)` 均已合并
- **交付范围**：
  1. 延续 S1 的克制低饱和度现代效率工具审美（支持系统浅/深色切换、中英文与等宽数字清晰排版、零浮夸渐变），全部接口强类型消费 `web/src/api/generated/schema.d.ts`。
  2. **主工作台**：左侧栏（Inbox 计数、带超期/数量提醒徽章的 `草稿标签 (N)` 与一键复制整理指令、可折叠嵌套文件夹树、回收站、待审计划）；主内容区（支持列表 / 视频卡片 / 仓库表格切换、快速保存 URL 弹窗、顶部 `⌘K` 全局命令面板与元数据检索**命中字段高亮**）；右侧详情抽屉（编辑自定义标题、双语标签自动补全与零压建草稿、Markdown `note` 编辑器、软删/还原/彻底清除）。
  3. **待审计划预览页（`/plans/:id`）**：意图与统计摘要、左右文件夹树对比、标签升格/合并表、按「原文件夹 → 新文件夹」分组的搬迁样本抽查、一键确认执行或放弃。
  4. **结构快照页**：历史快照时间线、与当前结构差异统计、一键恢复结构。
  5. **导入与设置页**：Raindrop / GitHub / B 站 JSON 导入面板（带实时进度与墓碑列表/解除）、安全（2FA、改密、API Token）、出站代理、坚果云 WebDAV 备份配置/历史与全量导出恢复。
  6. 补齐关键交互 Vitest 测试与端到端生产构建验证（`Dockerfile` 内嵌构建成功），准备打 **`v0.1.0` Tag** 触发首次 GHCR + Releases 发布！

---

## 3. M2 & M3 后续会话规划（M1 稳定运行后按需拆 Issue）

| 阶段 | 会话单元 | 核心范围与对应验收 |
|---|---|---|
| **[已完成] M2-1** | SmartList 纯查询视图（`#31` / PR `#32`） | `query_ast` 解析执行引擎、父子嵌套、内部 ID 绑定抗重构级联（A12）、前端视图编辑器与按类型默认展示 |
| **[已完成] M2-2** | 内置轻量 AI 接入（`#33` / PR `#34`） | 主+备 OpenAI 兼容 API（禁本地模型）、保存弹窗实时推荐文件夹与已有正式标签、后台异步生成中文用途摘要与隐私文件夹开关（A09、A10） |
| **[已完成] M2-3** | Zen / Firefox 浏览器扩展（`#35` / PR `#36`） | `extension/`（复用 `shared/url-rules.json`）、本地规范化键缓存零上报即时已收藏标识、一键保存弹窗（含 AI 推荐）、B 站收藏/关注一键采集推送（A11） |
| **[已完成] M3-1** | `/start` 启动页与移动端 PWA（`#42` / PR `#43`） | JSON + 可选 CSS 驱动的 3 模块轻量启动页 `/start`、响应式与 PWA 系统分享 |
| **[已完成] M3-2** | Telegram Bot 与扩展平台导入（`#44` / PR `#45`） | 进程内代理长轮询 TG Bot（URL-only + 内联归档按钮）、YouTube / X / 论坛导入与扩展页内 DOM 采集 |

---

## 4. 执行规程与日常维护分工

- 多阶段里程碑或大型重构的切片执行遵循 [AGENTS.md](../AGENTS.md) 与 [.agents/skills/run-plan/SKILL.md](../.agents/skills/run-plan/SKILL.md)（每次合并切片时同步刷新本文档 `§0` 待办队列，将下一最高优先级未阻塞切片置顶为 `#1 首要任务`）。
- 日常使用期的 Bug、UI 打磨、小功能与重构讨论则由 [.agents/skills/feedback/SKILL.md](../.agents/skills/feedback/SKILL.md) 沉淀到 GitHub Issues，并由 [.agents/skills/iterate/SKILL.md](../.agents/skills/iterate/SKILL.md) 自主排优装箱交付。
