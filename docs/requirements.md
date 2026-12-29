# MarkHub 需求文档 v1.0

> 相关文档：[领域词表](../GLOSSARY.md) · [系统架构与契约](./architecture.md) · [竞品与平台 API 调研](./research.md)
>
> **版本演进说明**：v1.0 基于对早期草案的四轮批判性深度审视（30 项关键决策）全面重构收敛：
> - **确立核心范式**：外部 Agent（CLI / MCP / 结构即代码 YAML）主导大重构 + 执行前自动完整结构快照回滚；MarkHub 自身保持极轻，只做数据底座、接口与极少量内置 AI。
> - **砍掉的过度设计**：内置 AI 全库规划器与聚类地图、多供应商计费台、5 级风险 4 档权限状态机、操作级逐字段冲突撤销引擎、`Anchor（定位）`、无 URL 独立 `note`、SmartList 手动拉入/排除、标签停用态与内置清理 Cron、内置模糊查重、确定性规则引擎、普通网页正文爬取、`ImportRecord` / `imported_from` 过渡期僵尸结构、Zen 扩展强行劫持新标签页、多容器 Node + 自编译 Postgres。
> - **新增与补齐**：公网单管理员完整鉴权（含限流与可选 2FA）、双语标签独立表（中英 + 别名）、`platform + 4 kind` 自动 URL 推导、封面本地 WebP 缓存、可配置 WebDAV 自动备份、Go 单二进制 + SQLite + TypeScript（OpenAPI 契约）单容器 Docker Compose 架构。
> - **里程碑定义**：**M1** = 存量搬家与 Agent 重构闭环；**M2** = 日常彻底取代 Raindrop；**M3** = 启动页、移动端与扩展平台；**P3** = 远期按需能力。

---

## 0. 已确认的核心决策

| # | 决策 | 状态 / 变更说明 |
|---|---|---|
| D1 | **单条目至多属于一个文件夹**（否则位于 Inbox）；多维度分类用**标签**表达 | 沿用 |
| D2 | **Docker Compose 单服务容器自托管在国内 VPS 上**（挂载 `./data:/data`，监听 `127.0.0.1` 接入现有 Caddy 反代至已备案域名公网 443 HTTPS） | v1.0 细化 |
| D3 | **外部 Agent 主导重构**（CLI / MCP / 结构即代码 YAML），砍掉内置重型 AI 编排与 5 级权限矩阵；安全由「两类 Token + 服务端禁止硬删 + Dry-run 预览计划 + 执行前自动结构快照」兜底 | v1.0 重构 |
| D4 | **独立双语标签表（`tags`）**：含 `name_en`、`name_zh`、`aliases`、浅层 2 级分面（`命名空间/值` + 父级汇总）及 `formal` / `draft` 两态（砍掉 `deprecated` 与内置清理 Cron）；保存时由 AI 推荐正式标签降低心智压力，手打新词无压进 `draft`，侧栏计数提醒交外部 Agent 定期批处理清理 | v1.0 融合 D14 并收敛 |
| D5 | **自研**；Raindrop.io、Karakeep、BiliShelf、Faved 等仅作交互与实现参考 | 沿用 |
| D6 | 核心场景：**随时、低心智负担地用外部 Agent 彻底重构整个书签库结构**，并可对比、回滚至任意历史结构快照 | 沿用并强化 |
| D7 | **VPS 在国内** → 境外接口（GitHub、YouTube、封面抓取、TG Bot、外部 AI API）支持统一或分项配置出站代理（HTTP/SOCKS，如 mihomo） | 沿用 |
| D8 | **主力浏览器为 Zen（Firefox 内核）** → 扩展优先做 Firefox WebExtension（代码按跨浏览器风格组织） | 沿用 |
| D9 | **纯外部低价/免费 AI API，绝不在本地跑任何模型**（零本地 LLM、零本地 Embedding 运行时），采用极简「主 API + 1 个备用回退 API」OpenAI 兼容配置，支持隐私文件夹排除 | v1.0 合并 D11 并简化 |
| D10 | **过渡期继续用 Raindrop**；因每日新增书签不多，M1 先搬入 3.2k 存量并跑通外部 Agent 重构与检索，M2 交付 Zen 扩展与 SmartList 后彻底停用 Raindrop | v1.0 明确节奏 |
| D12 | **公网 443 暴露 + 单管理员完整账号安全**：关闭公开注册、不做公开分享页；从 M1 即具备用户名/密码哈希登录、防爆破限流、HttpOnly Session、可选 TOTP 2FA 及可命名可吊销 Bearer API Token | v1.0 补齐安全边界 |
| D13 | **Stash 保持完全独立**，先做 MarkHub 再做 Stash；MarkHub 移动端入口由自带轻量 TG Bot + 响应式 Web/PWA 承担，未来按需通过 `POST /api/ingest` 松耦合衔接 | v1.0 合并 D17 |
| D15 | **SmartList 回归 100% 纯查询无状态视图**，彻底撤回「手动拉入」与「手动排除」，避免形成第二套有状态文件夹树 | v1.0 撤回原 D15 |
| D16 | **不做侧栏「来源镜像」、持续同步对账与 `ImportRecord` / `imported_from` 过渡期僵尸字段**；条目仅存 `platform` + `external_id` + `canonical_key` 保障全量导入与偶尔查漏补缺的幂等性；原平台收藏夹 / List 名仅在导入时可选一次性转为 `draft` 标签，整理完即零残留 | v1.0 进一步去冗余 |
| D18 | **不做关注动态流**；关注的 UP 主 / 频道 / X 用户仅作为 `kind=account` 条目管理 | 沿用 |
| D19 | **砍掉 `Anchor（定位）` 与无 URL 的独立 `note`**：每条数据必对应 URL，`note` 仅为条目上的 Markdown 笔记；由可插拔、可重跑的 URL 识别规则自动推导 `platform` + 4 种边界清晰的 `kind`（`video` / `repo` / `account` / `link`） | v1.0 新增 |
| D20 | **Cookie 永不上服务器**：服务端仅对接官方 Token 类接口（Raindrop、GitHub）；Cookie 类平台（B 站、X、YouTube 稍后再看）一律走客户端采集推送 JSON（B 站 M1 上传 BiliShelf / 本地脚本 JSON，M2 升级为 Zen 扩展一键同步） | v1.0 新增 |
| D21 | **封面缩略图本地 WebP 持久化**：导入/收藏时转码压缩存 VPS 本地卷，彻底解决 B 站防盗链、失效裂图和境外图片加载问题 | v1.0 新增 |
| D22 | **可配置 WebDAV 自动备份（标准 RFC 4918，兼容 Nextcloud / NAS / 坚果云等）**：定时周期与历史保留份数可配，仅打包轻量的「SQLite 快照 + 全量 JSON 导出」压缩包（不含缩略图） | v1.0 新增 |
| D23 | **启动页不劫持 Zen 新标签页**：避开 Zen 原生浮动地址栏冲突（`zen.urlbar.replace-newtab`），改为 MarkHub 内置极轻量 `/start` 启动页路由（JSON 配置 + 自定义 CSS + 3 种模块），配合 Zen 固定标签页使用 | v1.0 新增 |
| D24 | **不做普通网页正文爬取与全文索引**：SQLite FTS5 仅索引条目元数据 + GitHub 截断 README（~16KB）+ AI 中文用途摘要，带命中字段高亮；向量语义检索暂不上，仅在 10–20 个真实回忆问题 Top-5 召回率 < 80% 时按需引入 | v1.0 新增 |
| D25 | **砍掉确定性规则引擎与内置模糊查重引擎**；健康检测与停放域名识别降级至 **P3**（与内容归档同档） | v1.0 新增 |
| D26 | **技术架构方向**：Go 单二进制后端（Server / 队列 / WebDAV 备份 / CLI / MCP + SQLite WAL/FTS5，~20–40MB 内存，核心 `core` 层与 HTTP 框架及数据库彻底解耦以支持随时重构替换）+ TypeScript 前端与扩展（克制优雅的现代效率工具审美，OpenAPI 强类型契约） | v1.0 新增 |

**数据规模**：Raindrop 约 1.5k，B 站收藏 < 1k，GitHub Star 656，合计约 3.2k。按 5 万条设计上限。

---

## 1. 设计原则

| 原则 | 含义 |
|---|---|
| **结构随时可推倒重来** | 组织结构（文件夹、标签、归属映射）与条目内容分离；每次批量变更均可先预览，执行前自动留存完整结构快照，随时对比或一键回滚 |
| **外部 Agent 优先，内核极简** | MarkHub 专注数据底座、强契约 API / CLI / MCP 与结构即代码 YAML；复杂分析、规划与多轮重构交给外部 Agent，不重复造低配内置 Agent 平台 |
| **逻辑清晰、框架可换** | 业务核心（`core`）零框架、零数据库驱动耦合，不仅书签结构可随时重构，项目代码与底层框架/存储也能清晰替换 |
| **自动推导，零手工选型** | `platform` 与 4 种 `kind` 全部由可重跑的 URL 规则自动识别，不做过渡期僵尸字段 |
| **永不静默丢数据** | Agent 接口禁止硬删除、禁止静默覆盖个人笔记；删除先进回收站；手动彻底删除留下墓碑，后续查漏补缺不复活 |
| **导入幂等、Cookie 不离本机** | 同一来源导入任意多次无重复；需要浏览器登录态的平台由客户端采集推送，不往 VPS 存平台 Cookie |
| **AI 可选且克制** | 断开模型后，保存、检索、手动整理、视图、导出、备份全部照常可用 |
| **数据完全自主可控** | 单文件 SQLite + 带版本号全量 JSON 导出 + WebDAV 定时备份，空库可逐项完整恢复 |

---

## 2. 核心概念模型

```mermaid
erDiagram
    ITEM ||--o| FOLDER : "归属（至多一个，否则在Inbox）"
    ITEM }o--o{ TAG : "多对多打标（formal / draft）"
    FOLDER ||--o{ FOLDER : "无限嵌套"
    TAG ||--o| TAG : "浅层2级分面（parent_id）"
    SMARTLIST ||--o{ SMARTLIST : "嵌套（父条件 AND 子条件）"
    PENDING_PLAN ||--o| STRUCTURE_SNAPSHOT : "确认应用前生成快照"
```

| 概念 | 说明 |
|---|---|
| **Item（条目）** | 必对应一个 URL。核心字段：`id`、`url`、`canonical_key`、`platform`（自动推导）、`kind`（`video` / `repo` / `account` / `link`，自动推导）、`external_id`（平台稳定 ID，用于幂等导入）、`title`（可自定义）与 `original_title`、`note`（Markdown 个人笔记）、`folder_id`（可空，空即在 Inbox）、`thumbnail_path`（本地 WebP 相对路径）、`ai_summary`（中文用途摘要）、`keywords`（平台 Topics / AI 抽取词，**仅用于检索，不入标签表**）、`meta`（JSON 类型化扩展字段，平台抓取数据与个人数据分离）、`capture_channel`（`web` / `extension` / `import` / `tg_bot` / `api`）、`created_at`、`deleted_at`（软删回收站） |
| **Folder（文件夹）** | 无限嵌套树，条目的唯一归属位置（D1）；单一自由命名、支持排序与图标 |
| **Tag（标签）** | 独立 `tags` 表：`id`、`name`（单一主名，中英文或 2 级分面均可，如 `tech/soft-router` 或 `软路由`）、`aliases`（别名数组，如 `["软路由", "openwrt", "旁路由"]`，全局不区分大小写唯一）、`status`（`formal` / `draft`）、`parent_id`（浅层 2 级分面）、`description` |
| **SmartList（纯查询视图）** | 100% 无状态保存查询 + 展示模式（列表/卡片/表格）+ 排序，支持父子嵌套，底层按文件夹/标签稳定 ID 引用 |
| **Guide（整理规则）** | 一份简洁的 Markdown 文本，记录个人分类边界、标签约定与例外；供外部 Agent 通过 CLI / MCP 读取与更新，每次快照顺带留档 |
| **PendingPlan（待审变更计划）** | 外部 Agent 提交 YAML 或批量重构后生成的单活跃槽位 Dry-run 计划，含校验结果、统计、树对比、实时漂移提醒与迁移样本；再次提交会自动取代未应用的旧草稿，供终端或 Web（`/plans` 直达审阅）确认或放弃 |
| **StructureSnapshot（结构快照）** | 每次批量重构应用前自动保存的完整结构状态（文件夹树、标签表、全部条目的 `folder_id` / `tag_ids` 映射及当时 `Guide` 副本，不含条目正文与笔记，3.2k 条约 ~150KB），支持命名、跨版本对比与一键恢复 |
| **Tombstone（墓碑）** | 被你彻底清除的条目的 `canonical_key` 与 `(platform, external_id)`，防止后续查漏补缺重新导入 |

### 2.1 侧栏结构

```
📥 Inbox (23)
🏷️ 草稿标签 (12)          ← 超过阈值时轻微提醒，点击可复制命令交 Agent 清理
─── 文件夹（你自己的树）
  ▸ 技术 / 家庭网络 / ……
─── 视图（SmartList）
  ▸ B站视频 / 技术 / ……
  ▸ B站关注 UP 主
  ▸ 当前项目
─── 正式标签 / 标签管理   ← 快捷筛选前 24 个正式标签，并提供统一「标签管理」入口
─── 回收站 / 待审计划 / 启动页(/start)
```

---

## 3. 功能需求

### 3.1 账号安全与公网鉴权（M1，硬前置）

- **F-AUTH-1（单管理员账号）**：关闭公开注册，不设多租户和公开分享页。首次启动通过环境变量初始化管理员用户名与密码（或经 CLI 重置），密码采用 Argon2id / bcrypt 加盐哈希存储。
- **F-AUTH-2（Web 登录防护）**：登录接口内置按 IP / 账号的防爆破限流与退避锁定；会话使用 `HttpOnly + Secure + SameSite=Lax` 服务端 Session Cookie；**支持可选开启 TOTP 2FA**（标准验证器 App）。
- **F-AUTH-3（API Token）**：在 Web 设置中签发独立 Bearer API Token，区分 **`read-only`（只读）** 与 **`read-write`（读写）** 两档权限；支持命名（如 `zen-ext`、`claude-code`）与随时单个吊销；服务端仅保存 Token 哈希。
  - 设置页默认只列出有效的 API Token。吊销后记录移入下方默认收起的「已吊销」列表，按数量提示，展开可查看历史记录。
- **F-AUTH-4（最小暴露面）**：未登录访问任何 API 一律返回 `401`，访问任意页面仅返回极简登录页，不暴露版本号与框架指纹；第三方密钥（GitHub、Raindrop、AI API、WebDAV）加密存库或经环境变量注入。
  - 登录后可在系统设置页查看当前服务版本（发布标签或 `dev`）。公开健康检查 `/healthz` 和认证失败响应均不包含服务版本。

### 3.2 条目、文件夹与封面持久化（M1）

- **F-ORG-1**：文件夹无限嵌套，支持新建、改名、拖拽移动、批量移动、合并、拆分、排序与图标。
- **F-ORG-2**：Inbox 汇聚所有未归属文件夹的条目（含新导入或 TG Bot 存入）。
- **F-ORG-3**：条目支持编辑 URL（自动重规范化、重推导 `platform`/`kind` 并拦截与其他活跃条目的重复冲突）、自定义标题（同时保留原标题）与 Markdown `note` 笔记。在 Web 详情抽屉中，变更文件夹和增删标签立即保存。标题（含「刷新标题」获取的内容）和笔记停输 700 ms 或失焦时保存。关闭抽屉或切换条目会等待标题探测和保存完成。URL 仅在点击「保存更改」或按 Cmd/Ctrl+S 时提交。抽屉显示保存状态，保存失败时保留输入供重试，放弃失败的修改或未保存的 URL 前需确认。
- **F-ORG-4（回收站与墓碑）**：删除条目默认进入回收站（软删）；从回收站彻底清除时保留墓碑记录，设置页可查看「已由你移除」列表并按需解除墓碑恢复导入。
- **F-ORG-5（封面本地缓存）**：导入或保存条目时，将封面/缩略图（支持 JPEG/PNG/GIF/WebP/BMP/ICO）转码压缩为 WebP（约 30–50KB/张）持久化保存在本地 `./data/thumbnails/` 目录（境外图片自动走配置的出站代理，或由 Zen 扩展 / 客户端通过 `PUT /api/v1/items/{id}/thumbnail` 直传压缩截图），根治 B 站防盗链、视频失效裂图、境外图加载以及登录态/Cloudflare/SPA 页面服务端无法抓取的问题。对缺失缩略图的普通网页条目，点击外链时异步触发轻量 HTML `<head>` 探测（≤128KB，按 `og:image` → `twitter:image` → `apple-touch-icon` → 高分 `<link rel="icon">` → `/favicon.ico` 补齐；已有本地缩略图默认不覆盖），详情抽屉支持手动强制「刷新缩略图」，并在 `meta` 中区分封面与站点图标以防小图标被拉伸发虚。

### 3.3 标签体系与低摩擦流程（M1 基础，M2 补齐 AI 推荐）

- **分工原则**：文件夹回答「它住在哪里（唯一归宿）」，标签回答「它有哪些横切属性（多维度复用）」，推荐浅层 2 级分面（`命名空间/值`，如 `lang/rust`、`tech/soft-router`、`format/tutorial`、`status/active`），也允许无前缀顶级标签；查询父级 `#lang` 自动汇总所有子标签。
- **F-TAG-1（单一主名与别名）**：独立 `tags` 表维护单一 `name`（不限语言）、`aliases`（1–128 字符，与主名共享全局不区分大小写唯一命名空间）、`status`（`formal` / `draft`）、`parent_id`、`description`。界面徽章与 `structure.yaml` 统一展示与引用主名 `name`（无独立中英文切换开关）；输入补全与检索同时匹配 `name` 与全部 `aliases`，命中主名时仅高亮主名、命中别名时在主名旁以低对比度括号展示命中别名（如 `#tech/soft-router (软路由)`）；支持原子 `promote_alias` 将任意别名升格为主名并将旧主名移至 `aliases[0]`。
- **F-TAG-2（零压力创建）**：
  - M2 保存界面先展示 **AI 推荐的已有 `formal` 标签**（一键点选，无需思考，推荐提示词附带精简 `aliases` 提示）；
  - 输入框补全依次匹配 `formal`（主名 → 别名）→ `draft`（别名 → 主名）；回车命中候选，无候选时回车直接无压创建为 `draft`（样式上用虚线与正式标签区分）；
  - **AI 推荐永远只从 `formal` 标签中选取**，防止草稿扩散。
- **F-TAG-3（统一标签与别名管理、草稿提醒与 CLI）**：侧栏提供「草稿标签 (N)」计数徽章（当草稿数量 ≥ 10 或积压超 14 天时高亮提示）以及「标签管理」入口，均进入统一的 Web 标签与别名管理器（`全部` / `正式` / `草稿` 三态切换、实时主名/别名搜索并弱化标注 `(matched_alias)` 且高亮命中的别名芯片、直接新建标签、对正式与草稿标签均支持内联别名增/改/删与一键「设为主名」原子互换、主名重命名可选「将旧主名保留为别名」、升格/合并/编辑描述与父级/删除；`草稿` 视图保留 14 天超期提醒横幅与一键复制外部 Agent 整理指令）。CLI 同步提供统一命令面 `markhub tags list|create|update|merge|delete`（复用 `/api/v1/tags` REST API）。合并或改名标签时，引用该标签 ID 的 SmartList 自动生效。

### 3.4 精确去重与 URL 自动识别（M1）

- **F-DEDUP-1（声明式可重跑 URL 规则与 UI 边界）**：维护一份前后端/扩展共享的声明式 URL 规则表（`url-rules.json`），自动推导 `platform` 与 4 种边界绝对清晰的 `kind`（用户永不手动选型；后续新增或修改规则后，可运行命令对全库 3.2k 条在 1 秒内重新分类）。在 UI 层面，`platform` 仅作为底层数据模型字段服务于跨 URL 幂等去重、**平台导入 / 墓碑（`/imports`）**以及 **SmartList 条件筛选**；日常浏览工作台、条目列表/卡片/表格、详情抽屉、快速保存弹窗、⌘K 命令面板与启动页检索不以硬编码平台标签或主工具栏「全部平台」下拉框为中心，而是直接展示规范化后的真实域名（如 `github.com`、`bilibili.com`、`docs.rs`）并按需辅以 `kind` 标识（按平台归类的长期视图统一由 SmartList 承载）：

| `kind` | 覆盖对象 | 规范化去重键（`canonical_key` / `external_id`） | 典型 `meta` 字段 |
|---|---|---|---|
| **`video`** | B 站、YouTube 视频 | B 站：`BV 号`（av 互转、解析 `b23.tv`）；YouTube：`video_id`（统一 `youtu.be`、`shorts`、`watch?v=`） | 封面、时长、UP主/频道名、简介、发布时间、平台失效标记 |
| **`repo`** | GitHub 仓库主页 | GraphQL 仓库 `node_id`（改名或迁移不重复，旧 URL 可记别名） | 语言、Stars、Topics、是否归档、最后推送时间、截断 README（~16KB） |
| **`account`** | UP 主 / 频道 / X 用户主页（如 `space.bilibili.com/539418077`、`youtube.com/@...`、`x.com/{user}`） | `platform + user_id` | 头像、昵称（改名保留历史）、简介 |
| **`link`** | 其余全部 URL（普通网页、Linux.DO / NodeSeek / NGA / Reddit 帖子、X 推文、GitHub Issue / PR / 具体文件 / Gist） | 论坛 / X 按 `site + 主帖 ID`；普通网页与 GitHub Issue/PR 保守去跟踪参数（ClearURLs + `spm_id_from`、`vd_source`、`utm_*`），保留功能参数 | 站点名、作者、发布时间、OG 描述 |

- **F-DEDUP-2（重复与定位处理）**：保存或收藏命中已有条目时，即时提示已收藏位置与文件夹；若新链接带有视频分 P / 时间点（`?p=2`、`?t=120`）或论坛楼层，提供便捷入口将其直接追加记录到该条目的 `note` 中，不建复杂 `Anchor` 子表。
- **F-DEDUP-3**：不内置模糊查重引擎；需要排查镜像站或近似重复条目时，随时交由外部 Agent 扫描摘要批量合并。

### 3.5 平台导入与墓碑机制（全量导入 + 偶尔查漏补缺）

定位为**一次性全量搬家 + 偶尔手动触发查漏补缺（幂等追加）**，不做常驻定时同步与远端取消收藏对账。

- **通用契约**：
  - 幂等 Upsert：以 `(platform, external_id)` 与 `canonical_key` 去重，已存在条目绝不覆盖你的自定义标题、文件夹、正式标签与 `note`，仅按需补全缺失的平台元数据；
  - 先查墓碑：手动彻底删过的条目自动跳过不复活；
  - 过渡期原分组处理：B 站收藏夹名 / GitHub Star List 名**不单独建表留存僵尸字段**，仅在导入弹窗提供可选项「将原分组名转为一次性 `draft` 草稿标签」，整理清理完毕即零残留；
  - 每次导入输出清晰统计（新增 / 跳过 / 墓碑忽略 / 失败），可中断重试且不产生重复。

| 里程碑 | 平台 | 接入方式 | 要点 |
|---|---|---|---|
| **M1** | **Raindrop** | 服务端官方 API Token 或上传导出文件 | 可选沿用原 Collection 树或全进 Inbox；原标签入 `draft`；原网页高亮（Highlights）若存在格式化拼入 `note` |
| **M1** | **GitHub Stars** | 服务端只读 PAT（GraphQL） | 拉取全量 Stars、`starredAt`、Star Lists 名、语言、Stars、archived、pushedAt 及截断 README（前 16KB 文本）；默认走代理、直连兜底 |
| **M1 → M2** | **B 站收藏 / 关注** | **Cookie 永不上服务器**：M1 服务端提供统一 B 站 JSON 导入接口（导入 BiliShelf 导出或本机小脚本产出的 JSON）；**M2 升级为 Zen 扩展内「一键同步 B 站到 MarkHub」按钮**（复用浏览器登录态与家用 IP，零手动拷 Cookie、低风控） | 涵盖自建收藏夹、收藏的合集、关注 UP 主（`kind=account`）、失效标记；首次导入即固化标题、UP 主与本地 WebP 封面 |
| **M3** | **YouTube** | OAuth API（播放列表、喜欢、订阅频道）+ Takeout 文件 + 扩展抓取稍后再看 | 走代理或扩展客户端推送 |
| **M3** | **X / 论坛** | X：扩展拦截或导入 `twitter-web-exporter` JSON；论坛（Linux.DO / NodeSeek / NGA / Reddit）：URL 识别 + 按需扩展/API 导入 | 优先通过 `platform` 识别并手工/扩展保存 |

### 3.6 元数据检索与按需语义增强（M1 基础，M2 补齐 AI 摘要）

- **F-SEARCH-1（纯粹元数据检索，不爬网页正文）**：使用 SQLite FTS5（含中文友好分词/双字索引）检索：自定义标题、原标题、URL、`note`、标签（`name` + `aliases`）、`keywords`、GitHub 仓库简介与截断 README（~16KB）、视频 UP 主与简介、AI 生成的中文用途摘要。**绝不抓取与索引普通网页正文**。
- **F-SEARCH-2（命中字段高亮）**：每条搜索结果清晰标注命中来源（如「命中：笔记」「命中：README」「命中：标签别名」）并高亮命中片段。
- **F-SEARCH-3**：支持 ⌘K 全局命令面板，查询结果可一键保存为 SmartList。
- **F-SEARCH-4（向量语义检索触发条件）**：M1/M2 不引入向量数据库与 Embedding 流水线；等 M2 补齐中文用途摘要后，用你编写的 **10–20 个「只记得用途」真实问题**做召回基准——若 Top-5 命中率 ≥ 80% 则无需上向量；若未达标，再独立叠加外部 Embedding API + `sqlite-vec` / 内存余弦检索（检索层与核心存储解耦，随时可加可换）。

### 3.7 SmartList 纯查询视图（M2）

- **F-VIEW-1（100% 无状态纯查询）**：仅由保存的查询条件驱动，不做手动拉入或手动排除，彻底杜绝重构时的孤儿状态。
- **F-VIEW-2（查询能力）**：支持按 `platform`、`kind`、`folder`（含子树）、`tag`（含 2 级父级汇总与 `draft`/`formal`）、`has:note`、创建/收藏时间、`meta` 字段（`uploader`、`lang`、`stars>`、`duration<`、`archived`）、关键词组合查询（支持 `AND` / `OR` / `NOT` 与括号）。典型场景：
  - 「B 站某类视频收藏」：`platform=bilibili AND kind=video AND tag=tech/soft-router`
  - 「B 站某类关注 UP 主」：`platform=bilibili AND kind=account AND tag=topic/ai`
  - 「当前在做的项目」：`tag=status/active` 或指定项目文件夹子树
- **F-VIEW-3（嵌套与展示）**：支持父子嵌套（`子视图 = 父条件 AND 自身条件`）；每个视图记住自己的默认布局（`video` 默认卡片墙、`repo` 默认表格、`link`/`account` 默认列表）、排序与展示列。
- **F-VIEW-4（抗重构 ID 绑定）**：视图中引用的文件夹与标签底层按稳定内部 `id` 存储，外部 Agent 改名文件夹或合并标签时，所有 SmartList 自动级联生效、不会碎裂。

---

## 4. 外部 Agent 协作与重构工作流（M1 核心）

MarkHub 不在内部造重型 AI 规划台，而是为 **Claude Code / Codex / OpenCode / Antigravity** 等外部 Agent 提供最顺手的「读全库 → 改结构 → 预览 → 原子应用 → 一键回滚」闭环。

### 4.1 三道服务端安全护栏

1. **Token 隔离**：`read-only` Token 只能查库、导出全库摘要与 YAML；`read-write` Token 可提交重构计划与执行增量编辑。
2. **硬删除与笔记红线**：API / CLI / MCP **永不暴露彻底删除（purge）和修改账号凭据的接口**；Agent 删除条目只能软删进回收站；批量结构重构接口**不允许静默覆盖或清空条目的个人 `note`**。
3. **单活跃草稿 Dry-run 计划机制**：大范围结构改动先生成 `PendingPlan`（服务端做完整校验：文件夹/标签 ID 或引用是否合法、树有无循环、名称冲突），未确认前不写入主库。任意时刻最多保留 **1 份活跃 `pending` 草稿**——重复提交或迭代修改方案时原子取代（标记为 `discarded`）未应用的旧草稿，避免产生大量陈旧僵尸计划；已过期的计划（`base_version < structure_version`）不计入侧栏活跃提醒徽章，并在 `/plans` 醒目提示支持一键放弃。

### 4.2 结构即代码（YAML）、预览与快照回滚

- **三端统一**：REST（OpenAPI 3.1）+ Go 内置 CLI（`markhub`）+ MCP Server，全部直接调用同一套 `internal/core` 业务层。
- **全库压缩导出**：提供一键导出全库单行摘要（ID、标题、platform/kind、当前文件夹、标签、中文摘要，3.2k 条约 10–15 万 token）与**结构 YAML**（文件夹树、标签词表、SmartList、条目归属映射），外部 Agent 可直接读取、写脚本分析或修改 YAML。
- **双端直达预览**：提交计划（`markhub plan apply structure.yaml` 或 MCP 工具）后：
  - 终端/MCP 直接返回精炼统计摘要（新建/改名/删除文件夹数、标签升格与合并表、按「原文件夹 → 新文件夹」分组的搬迁条数与样本）；
  - Web 侧栏点击「待审计划」（`/plans`）在存在待审草稿时直接展开差异审阅与确认/放弃操作（无待审计划时展示简洁空态、导出/提交 YAML 入口与折叠式历史记录，`/plans/:id` 继续支持直达单条历史计划）。
- **审阅期间条目变更容错**：待审期间继续正常收藏或软删条目不阻塞应用——执行前预览与原子应用时，已在审阅期间移入回收站或被清除的引用条目会自动跳过并记录提醒；`item_mode: full` 下审阅期间新增或从回收站恢复至保留文件夹的条目会被原样保留，不静默退回 Inbox；落入待删除文件夹的新增条目则会安全移至 Inbox 并给出明确提醒，而不会直接触发 `422` 失败。
- **自动结构快照回滚**：确认执行计划时，服务端在事务中先自动写入一份完整 `StructureSnapshot`（含当前文件夹树、标签表、全库条目映射及 `Guide` 副本，约 ~150KB）再原子落库。发现重构不满意时，可随时与任意历史快照做 Diff 对比并**一键恢复整库结构**（丝毫不影响重构后新写的个人 `note` 或新增条目的元数据）。

### 4.3 极简整理规则文档（Guide）

- MarkHub 仅保存一份纯 Markdown 文本（`GET/PUT /api/guide`，CLI / MCP 可读写），供你与外部 Agent 约定分类原则与标签规范；不在 Web 内开发复杂的版本编辑系统，每次应用结构快照时自动附带存档当时的 `Guide` 副本。

---

## 5. 内置轻量 AI 接入（M2）

- **硬约束（D9）**：绝不在 VPS 本地运行任何模型，全部调用 OpenAI 兼容外部 API。配置极简：**主 API + 1 个备用回退 API**（遇到限流/报错自动切换），不建复杂路由与计费监控台。
- **严格限定 2 项内置任务**：
  1. **保存时实时推荐（仿 Raindrop Pro）**：Web / 扩展保存弹窗异步请求一次快速低价模型，结合当前页面标题/URL/描述与你的现有文件夹树 + `formal` 正式标签表，返回推荐文件夹与 1–5 个已有正式标签（可一键关闭）。
  2. **后台异步检索富化**：对新入库的 GitHub 仓库（读截断 README）和外文网页，后台按「内容哈希 + 提示词版本」缓存调用低价模型生成**一句中文用途摘要 + 检索关键词**，支持暂停与续跑。
- **隐私开关**：支持标记指定文件夹为「隐私文件夹」，其下条目绝不发送给第三方模型 API。
- **零信任校验**：AI 输出强制做 JSON Schema 与业务合法性校验（推荐的文件夹/标签必须真实存在），失败静默降级不阻塞保存。

---

## 6. Zen 浏览器扩展（M2）

- **目标**：优先适配 **Zen Browser（Firefox WebExtension）**，代码保持跨浏览器兼容以便后续编译 Chrome 版。
- **F-EXT-1（一键保存）**：弹窗选择文件夹、标签与别名自动补全（手打新词无压建 `draft`）、写 `note`，异步展示 AI 推荐的文件夹与正式标签。
- **F-EXT-2（本地即时已收藏标识与客户端缩略图截屏）**：在扩展本地同步并缓存全库规范化键哈希与轻量 `has_thumbnail` 标记（3.2k 条约 ~100KB），使用共享 `url-rules.json` 本地即时匹配，**任意普通浏览绝不发往服务器**。命中时图标高亮，点击可直接查看所在文件夹、追加分 P/时间点笔记或手动点击「截取当前页更新缩略图」压缩上传当前视口覆盖旧图；从 MarkHub 打开缺失缩略图的已收藏条目且设置项开启时，自动截取当前可见视口并压缩后通过 `PUT /api/v1/items/{id}/thumbnail` 上传补齐（仅传压缩图，不上传 Cookie 或页面源码，可在设置中关闭）。
- **F-EXT-3（平台页轻量提示）**：在 B 站、YouTube、GitHub 页面显示当前视频/仓库/UP 主是否已收藏及所在文件夹。
- **F-EXT-4（客户端登录态采集器）**：内置「一键同步 B 站收藏/关注到 MarkHub」功能（参考 BiliShelf 节流策略，复用浏览器登录态与家用 IP，Cookie 永不离开浏览器，采集后推送到 MarkHub 导入接口）；M3 同样模式扩展至 X 书签与 YouTube 稍后再看。

---

## 7. 启动页 `/start` 与移动端入口（M3）

### 7.1 轻量启动页 `/start`

- 不在 Zen 扩展中强行覆盖 `newtab`（避开 Zen 默认 `zen.urlbar.replace-newtab = true` 浮动地址栏冲突），改为 MarkHub 内置极轻量路由 `/start`，平时固定为 Zen 的 Essential / Pinned Tab 一点即达。
- **配置驱动**：JSON 配置 + 可选自定义 CSS（支持工作/学习多套预设，存于服务端，外部 Agent 亦可直接调整布局），前端做轻量缓存保证秒开。
- **极简 3 模块**：顶部全局搜索框、置顶快捷链接分组、固定展示的 SmartList 列表；不做天气、时钟、RSS、壁纸库等臃肿组件。

### 7.2 移动端入口

- **Telegram Bot**：运行在 Go 单二进制进程内，通过配置的出站代理走**长轮询**（无需暴露公网 webhook）。转发带 URL 的消息即自动入库到 Inbox（附带文字存为 `note`），Bot 回复附带 AI 推荐文件夹的内联按钮支持一键归档；若发无链接纯文本，直接友好提示 MarkHub 仅收链接（纯文本碎片留给未来的 Stash）。
- **Web 响应式 + PWA**：Web 前端做好移动端自适应布局，支持 PWA 安装与系统分享菜单快速收藏。

---

## 8. 导出、备份与迁移（M1）

- **全量导出与恢复**：提供带版本号的完整 JSON 导出（含条目、文件夹树、标签表、SmartList、`Guide`、结构快照、墓碑；恢复端向后兼容旧版 `name_en`/`name_zh` 导出包）+ 通用 HTML 书签 + CSV 导出；**空库导入该 JSON 后数据逐项完整一致**。
- **可配置 WebDAV 自动备份（兼容 Nextcloud / NAS / 坚果云等标准服务）**：
  - 在设置中配置 WebDAV 地址、账号、密码 / 应用专用密码、目标路径、**定时周期（如每日凌晨）**与**历史保留份数（如最近 30 份）**，并支持手动一键触发；
  - 每次备份使用 SQLite 在线快照（`VACUUM INTO`）+ 全量 JSON 导出打成轻量压缩包（3.2k 条仅 ~1–3MB），按时间戳命名上传并自动清理超期旧包；
  - **不包含本地缩略图目录**（避免大流量触发远端频控与配额压力；缩略图保留在 VPS `./data/thumbnails/` 卷，且损坏时可按需重抓）。

---

## 9. 远期规划（P3，按需推进）

以下能力优先级最低，不进入 M1–M3 开发范围，待日常使用稳定后按需启用：

1. **轻量健康与停放域名检测**：收敛为 5 种状态（`ok` / `restricted` / `dead` / `parked_or_drifted` / `local_only`）；私网/NAS 地址自动跳过并防 SSRF；检测采用「直连失败自动切代理重试」消除被墙误报；仅对跨域跳转、标题剧烈漂移或短正文交廉价 LLM 判定停放/软 404；平台条目走平台 API；**永不自动删除**，仅展示在待复核视图。
2. **内容归档**：设计为可插拔任务（网页用 SingleFile / monolith，视频用 yt-dlp / BBDown / 对接 bili-sync），仅在条目中记录归档元数据与存储位置（本地或 S3/R2）。
3. **原生移动端 App**：视 TG Bot 与 PWA 使用体验决定是否需要。

---

## 10. 技术架构方向与部署边界

- **后端（Go 单二进制，内存目标 ~20–40MB）**：
  - **严格分层保证框架与存储可替换**：
    - `internal/core`：纯 Go 领域模型与核心业务逻辑（文件夹、标签、SmartList 解析、URL 识别与去重、YAML Diff/Plan、结构快照），**零 HTTP 框架依赖、零数据库驱动依赖**；
    - `internal/store`：SQLite（WAL 模式 + FTS5 中文索引）仓储实现（可配合 `sqlc` 生成强类型查询代码；未来若需切 Postgres 仅替换本层）；
    - `internal/http`：薄 HTTP 传输层（基于贴近 `net/http` 标准库的轻量路由如 Chi / Huma，并导出 **OpenAPI 3.1** 契约；未来换 Gin/Echo/标准库仅动本层）；
    - `internal/worker`：进程内轻量异步队列与定时调度（封面抓取转码、AI 摘要富化、WebDAV 定时备份、TG Bot 长轮询），无需 Redis 和独立 worker 容器；
    - `internal/cli` & `internal/mcp`：复用 `internal/core` 的命令行与 MCP 入口，打进同一二进制或轻量客户端。
- **前端与扩展（TypeScript）**：
  - Web 前端：**React + Vite + Tailwind + shadcn/ui**，构建后嵌入 Go 二进制或同容器静态托管；审美走**克制、高信息密度、精致优雅**的现代效率工具风（不花哨张扬），通过 OpenAPI 自动生成强类型客户端；
  - 扩展：Zen / Firefox WebExtension，与后端共用声明式 `url-rules.json`。
- **Docker Compose 部署**：
  - 单服务编排（`markhub`），仅挂载 `./data:/data`（存放 `markhub.db`、`thumbnails/` 等持久状态），绑定 `127.0.0.1:<port>` 交由 VPS 现有 Caddy 反代至公网 443 HTTPS；迁移与升级仅需迁移 `./data` 并 `docker compose up -d`。

---

## 11. 验收用例

| 编号 | 场景 | 通过条件 | 里程碑 |
|---|---|---|---|
| A01 | 未登录访问任意 API 或页面 | API 返回 401，网页返回极简登录页无应用指纹；暴力输错密码触发限流 | M1 |
| A02 | 同一来源连续导入两次（或中途中断重试） | 第二次新增条目为 0，无重复记录，已有个人标题/文件夹/`note` 不被覆盖 | M1 |
| A03 | 删除某 GitHub 条目并清空回收站，再执行 GitHub 查漏补缺 | 墓碑生效，条目不复活；可在导入设置里查看并解除墓碑 | M1 |
| A04 | URL 自动识别与去重 | `BV` / `b23.tv` → `bilibili + video`；`space.bilibili.com/...` → `bilibili + account`；GitHub 仓库按 `node_id`，Issue 作为独立 `link` 条目；重复收藏分 P 提示已收藏并可记入 `note` | M1 |
| A05 | 标签别名搜索与零压力创建 | 搜别名 `软路由` 或 `openwrt` 命中 `tech/soft-router` 并以弱化括号展示命中别名；输入不存在的新词回车创建 `draft`，正式标签数不变；侧栏显示草稿计数提醒 | M1 |
| A06 | 外部 Agent 提交结构 YAML 变更计划 | `read-only` Token 拒绝写操作；`read-write` Token 生成 `PendingPlan`，终端与 `/plans/:id` 显示树对比与搬迁样本；接口无法触发硬删除或覆盖 `note` | M1 |
| A07 | 应用重构计划后一键回滚快照 | 应用前自动保存结构快照；重构后即便修改了某条目 `note`，一键恢复快照可将文件夹/标签/归属完整回滚且保留新写的 `note` | M1 |
| A08 | 导出 JSON 恢复 + WebDAV 自动备份 | 导出 JSON 在空库完整恢复后逐项一致；WebDAV 定时任务按配置上传压缩包到远端 WebDAV 并自动按保留份数清理旧包（不含缩略图） | M1 |
| A09 | 10–20 个「只记得用途」真实回忆问题 | 元数据 + 截断 README + AI 中文摘要检索，目标条目 Top-5 命中率 ≥ 80%，并高亮显示命中字段（否则触发接入向量检索） | M2 |
| A10 | 断开全部外部 AI API | 保存、检索、手动整理、SmartList、导出、备份全部正常可用，仅隐藏 AI 推荐 | M2 |
| A11 | Zen 扩展浏览已收藏页面 & 一键同步 B 站 | 图标本地即时高亮（无网络请求上报浏览记录）；点击一键同步将 B 站收藏/关注推送入库且 Cookie 不离开浏览器 | M2 |
| A12 | 重构文件夹与合并标签后查看 SmartList | 原 SmartList 底层按 ID 级联更新，查询结果准确不失效 | M2 |

---

## 12. 路线图

```mermaid
flowchart LR
    M1["M1 存量搬家与Agent重构闭环<br/>Go+SQLite单容器DockerCompose<br/>单管理员鉴权与API Token<br/>文件夹/双语标签/精确去重/封面缓存<br/>元数据检索/Raindrop+GitHub+B站JSON导入<br/>CLI+MCP+YAML预览/快照回滚/WebDAV备份"]
    M2["M2 彻底停用Raindrop<br/>Zen扩展:已收藏标识+一键保存<br/>保存时AI推荐文件夹与正式标签<br/>B站收藏/关注扩展一键同步<br/>SmartList纯查询视图<br/>后台AI中文摘要富化+召回测试"]
    M3["M3 外围增强<br/>轻量启动页 /start<br/>Telegram Bot 代理长轮询<br/>响应式Web / PWA分享<br/>YouTube / X / 论坛导入"]
    P3["P3 远期按需<br/>5态健康与LLM停放检测<br/>内容归档<br/>原生App"]
    M1 --> M2 --> M3 --> P3
```

---

## 13. 与 Stash（跨平台内容暂存箱）的关系

**已确认（D13）：两个独立产品，先做 MarkHub 再做 Stash；共用 VPS 基础设施，未来按需通过 API 打通。**

| 维度 | MarkHub | Stash |
|---|---|---|
| 内容生命周期 | **长期**：收藏 → 检索 → 外部 Agent 反复重构 | **短期**：存入 → 转发 → 删除 |
| 主要内容 | **纯 URL 条目** + 结构化元数据，严格去重 | 文件、图片、纯文字片段（二进制为主），允许重复 |
| 核心交互 | 组织、检索、外部 Agent 批处理重构 | 原生系统分享菜单进出、多选转发 |
| 关键技术 | Go + SQLite + Web + Zen 扩展 + CLI/MCP | 原生 iOS/Android 分享扩展、对象存储、实时推送 |

**衔接方式**：MarkHub 暴露稳定摄入接口 `POST /api/ingest {url, title?, note?, tags?, channel}`；未来 Stash 上线后，其 URL 类内容可加「转存到 MarkHub」按钮直接调用，两边各自独立演进互不耦合。
