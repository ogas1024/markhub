# 竞品与外部平台技术调研参考

> 调研时间：2026-12。本文件仅保留对 MarkHub 实现与交互设计有长期参考价值的竞品事实和外部平台 API 细节；最终产品决策以 [requirements.md](./requirements.md) 与 [architecture.md](./architecture.md) 为准。

---

## 1. 参考项目速查

### 1.1 通用书签与结构化组织参考

| 项目 | 定位与特点 | 对 MarkHub 的可借鉴点 |
|---|---|---|
| **Raindrop.io**（现用） | 商业 SaaS；嵌套 Collection + Tag + Note，Pro 含 AI 建议与去重 | 单一文件夹 + 多标签的心智模型；保存弹窗的 AI 文件夹/标签建议体验 |
| **Karakeep**（原 Hoarder） | 自托管收集箱；Smart List + Tag + CLI + MCP | **查询语言与纯查询 Smart List**（`#tag`、`url:`、`-is:inlist`、`AND/OR/()`） |
| **Linkwarden** | 自托管归档书签；嵌套 Collection + Tag | **预定义标签模式**（AI 推荐只从正式词表选）；反面教训：批量导入不去重会产生大量重复 |
| **Faved** | 极轻通用书签（SQLite） | **浅层层级标签 + 父级汇总（Rollup）** |
| **Linkding / Readeck** | 极简自托管书签 / 稍后读 | 单容器极低内存占用；行业教训（Omnivore、Pocket 关停）：全量开放导出是第一天硬需求 |
| **Tana / Capacities / Notion** | 类型化对象与数据库视图 | 同一份数据按 `kind`（视频/仓库/主页/链接）渲染为不同默认视图（卡片/表格/列表） |

### 1.2 垂直平台与生态项目

| 项目 | 领域 | 参考价值 |
|---|---|---|
| **BiliShelf**（TLRKFXE，MIT，Firefox） | B 站 | Firefox 扩展本地化管理 B 站收藏：节流防 `-352` 风控同步、多收藏夹检索、JSON/CSV 导出。**M1 B 站导入兼容其 JSON 格式，M2 Zen 扩展采集器直接参考其节流策略**（注意其 CSV 导出会丢弃多收藏夹各自的时间，JSON/API 采集需留意） |
| **GithubStarsManager / Astral** | GitHub Stars | 对 README 做摘要与检索，解决「做项目时只记得用途、找回以前 star 过的仓库」的核心场景 |
| **Anansi** | 跨平台聚合 | 聚合 X / Reddit / GitHub Stars + MCP 的产品形态参考 |
| **PocketTube** | YouTube | 明确区分「关注的频道（`account`）」与「收藏的视频（`video`）」 |
| **bili-sync**（amtoaer，Rust） | B 站归档 | P3 视频归档阶段可直接对接的成熟增量下载方案 |
| **Bonjourr / Tabliss / Glance** | 启动页 / 仪表盘 | 极简高审美布局 + JSON/YAML 配置驱动 + 自定义 CSS（供 M3 `/start` 参考） |

---

## 2. 外部平台 API 与采集边界

### 2.1 GitHub Stars（M1，服务端 PAT）

- **核心接口**：GraphQL `viewer.starredRepositories(orderBy: STARRED_AT)` 分页读取全量 Stars 及 `edges.starredAt`；`viewer.lists` 读取 Star Lists 名称。
- **稳定主键**：必须使用 GraphQL 仓库 **`node_id`** 写入 `external_id`（仓库改名或迁移后 URL 会变，但 `node_id` 不变）。
- **元数据**：同步拉取 `description`、`primaryLanguage`、`repositoryTopics`、`stargazerCount`、`isArchived`、`pushedAt` 以及截断版 `README`（前 ~16KB 文本）。
- **网络策略**：国内 VPS 访问 `api.github.com` 时通时不通，默认走配置的出站代理、直连作为兜底。

### 2.2 哔哩哔哩（M1 JSON 导入 → M2 Zen 扩展一键采集）

- **关键 Web API**（参考社区 `bilibili-API-collect`）：
  - `x/v3/fav/folder/created/list-all`：自建收藏夹列表
  - `x/v3/fav/resource/list`：收藏夹分页内容，含各收藏夹收藏时间与 **`attr` 失效标记**
  - `x/relation/followings`：关注的 UP 主（入库为 `kind=account`）
  - 另含收藏的他人合集/收藏夹及稍后再看接口
- **采集限制**：需登录 Cookie（`SESSDATA`）与 **WBI 签名**，频率过高会触发 `-352` 风控；失效视频只剩 BV 号，原站标题和封面会丢失。
- **落地策略**：Cookie 永不上 VPS。M2 由 Zen 扩展在浏览器登录态 + 家用 IP 下节流采集并推送到 MarkHub；首次导入即固化标题、UP 主与本地 WebP 封面（同时绕开 `i0.hdslb.com` Referer 防盗链）。

### 2.3 YouTube（M3）

- **Data API v3**：OAuth 可读取自建播放列表、订阅频道（`account`）与「喜欢的视频」（`LL`，**硬上限 5000 条**），默认配额 10,000 单位/天；**「稍后再看」API 不可访问**。
- **Google Takeout**：可导出 liked videos CSV（仅含 video ID 与时间，需补拉元数据）。
- **落地策略**：OAuth API（走代理）+ Takeout 文件导入 + 扩展 DOM 采集「稍后再看」。

### 2.4 X / Twitter（M3）

- 官方 API 按量计费且政策多变；社区成熟方案为 **`twitter-web-exporter`**（拦截网页 GraphQL 响应导出 JSON，零 API 费用）。
- 落地策略：首选扩展采集或导入 `twitter-web-exporter` JSON。

### 2.5 论坛（M3）

- **Linux.DO**：基于 Discourse，提供标准书签接口 `/u/{user}/bookmarks.json`，话题 URL `/t/{slug}/{topic_id}/{post_number}` 天然可按 `topic_id` 归一化。
- **NodeSeek / NGA**：主要通过 `shared/url-rules.json` 自动识别与扩展手动保存。
- **Reddit**：提供官方 saved 列表 API（需走代理）。

---

## 3. 远期技术参考（P3）

- **域名停放与死链判定信号**：HTTP 404/410 与 NXDOMAIN 判失效；403 / Cloudflare 质询 / 429 归入 `restricted`（不误判死链）；转售/停放域名常返回 `200 OK` 并跳转至 `godaddy.com` / `afternic.com` / `sedo.com` / `dan.com` / `hugedomains.com` 或出现剧烈标题漂移、极短正文——结合廉价 LLM 对异常页做语义判定比维护静态 NS 指纹更准、成本极低。
- **内容归档工具**：网页快照用 **SingleFile**（扩展内，支持登录态）或 **monolith**（Rust 单文件 HTML）；视频归档用 **yt-dlp**、**BBDown / yutto** 或 **bili-sync**；MarkHub 仅以可插拔任务记录归档位置，不内置下载引擎。
