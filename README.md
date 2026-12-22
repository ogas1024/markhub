# MarkHub

个人私有、外部 Agent 友好的多平台书签库：把 Raindrop、GitHub Stars、B 站收藏与日常网页汇聚到一处，用轻量元数据检索快速找回，并随时通过外部 Agent（Claude Code / Codex / OpenCode / Antigravity）低心智负担地推倒重构整个组织结构。

## 核心特性

- **外部 Agent 优先**：统一提供 REST（OpenAPI 3.1）、CLI 与 MCP（Streamable HTTP & Stdio），基于「结构即代码 `structure.yaml` → Dry-run 预览（终端 + `/plans/:id`）→ 自动完整结构快照 → 一键回滚」实现安全的高频整库重构。
- **清爽的数据模型**：纯 URL 条目 + 共享 `url-rules.json` 自动推导 `platform` 与 4 种 `kind`（`video` / `repo` / `account` / `link`）；无限嵌套文件夹 + 独立双语标签表（`name_en` / `name_zh` / `aliases`、浅层 2 级分面、`formal`/`draft` 两态）+ 100% 纯查询 SmartList（M2）。
- **单容器轻量自托管**：Go 单二进制 + 纯 Go SQLite（WAL + FTS5 混合中英文检索，常驻内存 ~20–40MB）+ Docker Compose 单服务部署 + 本地 WebP 封面缓存 + 可配置坚果云 WebDAV 自动备份。
- **公网私有安全**：单管理员账号（防爆破限流、可选 TOTP 2FA、可吊销只读/读写 Bearer Token），DB 内第三方凭据由 `MARKHUB_SECRET_KEY` 做 AES-256-GCM 加密，Cookie 永不上服务器。

## 文档索引

| 文档 | 内容 |
|---|---|
| [GLOSSARY.md](./GLOSSARY.md) | 领域规范词表（零实现细节） |
| [docs/requirements.md](./docs/requirements.md) | 产品需求文档 v1.0、决策记录与验收用例（A01–A12） |
| [docs/architecture.md](./docs/architecture.md) | 系统架构、SQLite Schema、YAML / OpenAPI / MCP 契约与 GitHub CI/CD |
| [docs/plan.md](./docs/plan.md) | 分会话开发编排计划、依赖 DAG 与各切片启动指引 |
| [docs/research.md](./docs/research.md) | 竞品参考与外部平台 API 细节备忘 |
| [AGENTS.md](./AGENTS.md) | 仓库级 AI Agent 协作规范 |

## 本地开发环境（`mise`）

项目统一使用 [mise](https://mise.jdx.dev/) 管理 Go、Node.js、pnpm、sqlc 与 golangci-lint 版本（见 [mise.toml](./mise.toml)）：

```bash
mise install          # 安装锁定版本的全部开发工具
mise run check        # 运行与 CI 一致的完整静态检查与测试
mise run gen          # 重新生成 sqlc、openapi/openapi.json 与前端 TS 客户端
```

## 生产部署（Docker Compose + Caddy）

生产镜像由 GitHub Actions 自动构建并推送至公开 GHCR，VPS 无需源码与编译环境：

```bash
docker compose pull && docker compose up -d
```

完整配置示例见 [docs/architecture.md](./docs/architecture.md#72-单服务-docker-composeyml-与-caddy-示例)。
