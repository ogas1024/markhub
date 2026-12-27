# MarkHub

个人私有、外部 Agent 友好的多平台书签库：把 Raindrop、GitHub Stars、B 站收藏与日常网页汇聚到一处，用轻量元数据检索快速找回，并随时通过外部 Agent（Claude Code / Codex / OpenCode / Antigravity）低心智负担地推倒重构整个组织结构。

## 核心特性

- **外部 Agent 优先**：统一提供 REST（OpenAPI 3.1）、CLI 与 MCP（Streamable HTTP & Stdio），基于「结构即代码 `structure.yaml` → Dry-run 预览（终端 + `/plans/:id`）→ 自动完整结构快照 → 一键回滚」实现安全的高频整库重构。
- **清爽的数据模型**：纯 URL 条目 + 共享 `url-rules.json` 自动推导 `platform` 与 4 种 `kind`（`video` / `repo` / `account` / `link`）；无限嵌套文件夹 + 独立双语标签表（`name_en` / `name_zh` / `aliases`、浅层 2 级分面、`formal`/`draft` 两态）+ 100% 纯查询 SmartList（M2）。
- **单容器轻量自托管**：Go 单二进制 + 纯 Go SQLite（WAL + FTS5 混合中英文检索，常驻内存 ~20–40MB）+ Docker Compose 单服务部署 + 本地 WebP 封面缓存 + 可配置 WebDAV 自动备份（兼容 Nextcloud / NAS / 坚果云等标准服务）。
- **公网私有安全**：单管理员账号（防爆破限流、可选 TOTP 2FA、可吊销只读/读写 Bearer Token），DB 内第三方凭据由 `MARKHUB_SECRET_KEY` 做 AES-256-GCM 加密，Cookie 永不上服务器。

## 文档索引

| 文档 | 内容 |
|---|---|
| [GLOSSARY.md](./GLOSSARY.md) | 领域规范词表（零实现细节） |
| [docs/requirements.md](./docs/requirements.md) | 产品需求文档 v1.0、决策记录与验收用例（A01–A12） |
| [docs/architecture.md](./docs/architecture.md) | 系统架构、SQLite Schema、YAML / OpenAPI / MCP 契约与 GitHub CI/CD |
| [docs/plan.md](./docs/plan.md) | 分会话开发编排计划、依赖 DAG 与各切片启动指引 |
| [docs/workflow.md](./docs/workflow.md) | 持续迭代与协作手册（人 × Agent 端到端实践、发版与 VPS 运维速查） |
| [docs/research.md](./docs/research.md) | 竞品参考与外部平台 API 细节备忘 |
| [AGENTS.md](./AGENTS.md) | 仓库级 AI Agent 协作规范 |

## 本地开发环境（`mise`）

项目统一使用 [mise](https://mise.jdx.dev/) 管理 Go、Node.js、pnpm、sqlc 与 golangci-lint 版本（见 [mise.toml](./mise.toml)）：

```bash
mise install          # 安装锁定版本的全部开发工具
mise run check        # 运行与 CI 一致的完整静态检查与测试
mise run gen          # 重新生成 sqlc、openapi/openapi.json 与前端 TS 客户端
```

## 外部 Agent 接入（CLI & MCP）

MarkHub 支持在你的本机（Mac / Linux）通过 **API Token** 安全操控部署在 VPS 上的私有库。建议先在 Web 设置页签发独立 Token：
- **`read_only`**：仅允许检索、读取 `Guide`、导出摘要与 `structure.yaml`、查看草稿标签与快照；所有写操作均被服务端严格拒绝（403 / MCP 工具报错）。
- **`read_write`**：额外允许修订 `Guide`、提交 Dry-run 重构计划、应用计划（自动打结构快照）、回滚快照与轻量批量调整文件夹/标签；**仍从结构上禁止硬删除（Purge）、覆写条目个人 `Note` 与管理凭据/Token**。

### 方式 1：远程 `markhub` CLI

配置环境变量后即可在终端或任意支持 Shell 的 Agent 中直接操作：

```bash
export MARKHUB_URL="https://markhub.example.com"
export MARKHUB_TOKEN="mh_your_api_token"

# 1. 验证连接与 Token 权限、阅读整理规则与管理标签/别名
markhub whoami
markhub guide get
markhub tags list --draft
markhub tags create --name tech/soft-router --alias 软路由 --alias openwrt --status formal
markhub tags update tech/soft-router --promote-alias 软路由
markhub tags merge raw-router --into 软路由 --add-as-alias=true

# 2. 导出紧凑 NDJSON 摘要或当前结构 YAML，检索条目或安全修正占位标题
markhub digest --inbox > inbox.ndjson
markhub export-structure > structure.yaml
markhub search "软路由" --platform bilibili
markhub item update itm_01J... --title "修正后的清晰标题"

# 3. 编辑 structure.yaml 后提交 Dry-run 变更计划（终端打印 Diff 摘要 + Web /plans/:id 预览链接）
markhub plan apply structure.yaml

# 4. 审核无误后原子应用（自动保存结构快照）；随时可对比或一键回滚（绝不动个人 Note）
markhub apply pln_01J...
markhub snapshots list
markhub snapshots diff snp_01J...
markhub snapshots restore snp_01J...

# 5. 读取或调整 /start 轻量启动页 JSON 预设与自定义 CSS
markhub start-page get -o start.json
markhub start-page set start.json
```

### 方式 2：远程 Streamable HTTP MCP（`/mcp`）

`markhub serve` 直接在 `/mcp` 挂载受 Bearer Token 鉴权的官方 Go MCP Server（无状态 Streamable HTTP），适用于支持远程 HTTP MCP 的客户端（如 Claude Code / Codex / OpenCode / Antigravity）：

```json
{
  "mcpServers": {
    "markhub": {
      "type": "http",
      "url": "https://markhub.example.com/mcp",
      "headers": {
        "Authorization": "Bearer mh_your_api_token"
      }
    }
  }
}
```

### 方式 3：本机 Stdio MCP 桥接（`markhub mcp --stdio`）

若外部 Agent 仅支持本地 Stdio MCP，可直接运行本机 `markhub` 二进制作为轻量传输桥接，将 Stdio JSON-RPC 直接透传至远程 VPS 的 `/mcp` 端点（零本地数据库、零工具定义重复，VPS 升级后本机自动同步新工具）：

```json
{
  "mcpServers": {
    "markhub": {
      "command": "markhub",
      "args": ["mcp", "--stdio"],
      "env": {
        "MARKHUB_URL": "https://markhub.example.com",
        "MARKHUB_TOKEN": "mh_your_api_token"
      }
    }
  }
}
```

MCP 暴露的 10 组高杠杆深度工具：`get_guide` / `update_guide`、`export_library_digest`、`export_structure_yaml`、`search_items`、`get_item_detail` / `update_item_title`、`list_draft_tags`、`propose_structure_plan`、`apply_plan`、`list_snapshots` / `restore_snapshot`、`batch_update_items`。

### 配套用户 Skill：Inbox 智能整理（`skills/markhub-inbox`）

仓库附带跨宿主可用的用户级 Agent Skill [skills/markhub-inbox/SKILL.md](./skills/markhub-inbox/SKILL.md)（优先使用 MCP、无 MCP 时自动回退 `markhub` CLI；按「零网络 → 轻量抓取 → 本机浏览器」三层策略在本机核验模糊/占位标题，遵循 `Guide` 与正式标签并走 `PendingPlan` Dry-run 人工确认闭环）。

将其安装到本机全局 Skill 目录后，在任意工作区直接说「帮我整理 MarkHub Inbox」即可触发：

```bash
# Antigravity / Codex / OpenCode（通用 ~/.agents/skills）
mkdir -p ~/.agents/skills
cp -R skills/markhub-inbox ~/.agents/skills/markhub-inbox
# 若已克隆仓库并希望随 git pull 自动更新，也可改用软链：
# ln -s "$(pwd)/skills/markhub-inbox" ~/.agents/skills/markhub-inbox

# Claude Code（~/.claude/skills）
mkdir -p ~/.claude/skills
cp -R skills/markhub-inbox ~/.claude/skills/markhub-inbox
```

## Zen / Firefox 浏览器扩展（`extension/`）

面向主力 **Zen Browser（Firefox MV3）** 设计（同时可构建 Chrome MV3 目标）：
- **零上报即时已收藏标识**：在扩展本地同步并缓存全库规范化键 SHA-256 哈希（复用 `shared/url-rules.json`），浏览任意网页与 SPA 切换时纯本地匹配高亮工具栏图标，**浏览记录绝不发往服务器**；在 B 站、YouTube、GitHub 的视频/仓库/UP 主页面显示轻量 Shadow DOM 浮标与所在文件夹。
- **一键保存与 AI 推荐**：弹窗支持文件夹选择（识别隐私文件夹）、双语标签补全（回车零压建 `draft`）、Markdown 笔记、已收藏条目的分 P/时间点/楼层一键追加，以及异步展示内置 AI 推荐（服务端关闭或断网时静默隐藏）。
- **B 站客户端一键同步**：后台复用当前浏览器登录态与家用 IP（WBI 签名、BiliShelf 风格抖动节流与 `-352` 退避重试），采集自建收藏夹、收藏合集与关注 UP 主（`kind=account`）后通过 Bearer Token（`credentials: "omit"`）推送至 `/api/v1/imports/bilibili`；扩展**不申请 `cookies` 权限**，Cookie 永不离开浏览器。

```bash
pnpm --dir extension install
pnpm --dir extension run package:xpi   # 生成 extension/web-ext-artifacts/markhub-0.1.0-firefox.xpi
pnpm --dir extension run build:chrome  # 可选：生成 Chrome MV3 目标 extension/dist/chrome
```

在 Zen / Firefox 中打开 `about:debugging#/runtime/this-firefox` 加载 `extension/dist/firefox/manifest.json`（或从 GitHub Releases 下载 `.xpi`），在扩展设置页填写 MarkHub 地址与 `read_write` API Token 即可使用。

#### 自动更新与一次性 AMO 签名配置（可选）

Firefox 扩展清单已内置 `browser_specific_settings.gecko.update_url`，指向 `https://github.com/ogas1024/markhub/releases/latest/download/updates.json`，并在发布工作流中自动将 GitHub Tag（如 `v0.5.0` → `0.5.0`）同步写入 `manifest.json` 的 `version`。

- **未配置签名凭据时**：`release.yml` 仍会正常构建并发布未签名 `.xpi`（不会中断发版），适合临时加载或测试。
- **启用 Zen / Firefox 正式版永久安装与自动更新**：
  1. 登录 [Mozilla Add-ons Developer Hub](https://addons.mozilla.org/developers/addon/api/key/) 创建一组 API Key（Issuer / Secret）。
  2. 在 GitHub 仓库的 **Settings → Secrets and variables → Actions** 中新增两个 Repository Secrets：
     - `WEB_EXT_API_KEY`（AMO JWT issuer）
     - `WEB_EXT_API_SECRET`（AMO JWT secret）
  3. 此后每次推送 `vX.Y.Z` Tag，`.github/workflows/release.yml` 会自动调用 `web-ext sign --channel=unlisted` 签发 Mozilla 自托管 `.xpi`，并同步生成含 `sha256` 校验值的 `updates.json` 上传至 GitHub Release。Zen / Firefox 会通过 `update_url` 自动检测并静默更新到新版本。

## 轻量启动页（`/start`）与移动端 PWA

- **不劫持 Zen 新标签页（D23）**：访问 `/start` 并固定为 Zen Essential / Pinned Tab 即可一点直达；内置顶部全局搜索框、置顶快捷链接分组、固定 SmartList 列表 3 个极简模块，支持工作/学习多套预设、作用域隔离自定义 CSS、前端 `localStorage` 秒开缓存，并可通过 REST API 或 `markhub start-page get|set` 交由外部 Agent 调整布局。
- **移动端响应式与 PWA 系统分享**：支持添加到主屏幕（Manifest + 仅缓存静态壳层的安全 Service Worker），并通过 Web Share Target（`/share`）直接接收系统分享菜单传入的链接与附带说明文字自动预填保存弹窗。

## 生产部署（Docker Compose + Caddy）

生产镜像由 GitHub Actions 自动构建并推送至公开 GHCR，VPS 无需源码与编译环境：

```bash
docker compose pull && docker compose up -d
```

若希望 VPS 在新版本发布后自动拉取更新（仅在镜像 Digest 变化时重启，内置 `/healthz` 健康校验与失败自动回滚，并配合服务内置的 `pre-migrate-backups/` 迁移前 SQLite 自动冷备），可将 [deploy/update.sh](./deploy/update.sh) 放到你的 Compose 目录并启用 [deploy/markhub-update.service](./deploy/markhub-update.service) 与 [deploy/markhub-update.timer](./deploy/markhub-update.timer)：

```bash
chmod +x /opt/markhub/update.sh
sudo cp deploy/markhub-update.service deploy/markhub-update.timer /etc/systemd/system/
sudo systemctl daemon-reload
sudo systemctl enable --now markhub-update.timer
```

完整配置示例见 [docs/architecture.md](./docs/architecture.md#72-单服务-docker-composeyml-与-caddy-示例)。
