# MarkHub 持续迭代与协作手册（人 × Agent）

> 本手册是面向项目主理人（你）的**端到端实战操作指南**：记录从「日常使用发现问题」到「Agent 编排开发、合并发版、VPS 自动更新与应急恢复」的完整闭环。
> 它本身也是一份**持续演进的活文档**——实战中摸索出更省额度、更顺手的做法时，随时修订本文档并同步更新 `.agents/skills/` 中对应的 Skill。

---

## 全流程总览

```mermaid
flowchart LR
    Use["1. 日常使用 MarkHub<br/>发现 Bug / 痛点 / 重构想法"]
    FB["2. feedback（不动代码）<br/>查代码核实 + 批判性讨论<br/>去重 / 标依赖 / 标 pinned"]
    Pool["GitHub Issues 池<br/>唯一跨会话记忆"]
    Go["3. 你决定何时开工<br/>（看看积压 / 开工 / 迭代）"]
    IT["4. iterate（1 会话 = 1 批次 PR）<br/>自动排优装箱 → 编码 + 同步文档<br/>mise run check → PR → CI 合并"]
    Tag["5. 自动打 Tag（vX.Y.Z）<br/>纯文档跳过 · 需改 VPS 暂缓"]
    GHCR["GitHub Actions<br/>构建并推送 GHCR :latest<br/>+ Releases 二进制 / .xpi"]
    VPS["6. VPS 自动拉取更新<br/>update.sh + /healthz 校验<br/>失败自动回滚 + 迁移前冷备"]

    Use --> FB --> Pool --> Go --> IT --> Tag --> GHCR --> VPS --> Use
    Pool -.大型多会话重构 / 新里程碑.-> Plan["docs/plan.md + run-plan<br/>按 DAG 逐切片推进"] -.-> Tag
```

---

## 1. 你的职责与常用口令速查

你的日常只聚焦两件事：**① 真实使用并反馈**；**② 决定什么时候花额度开工（及偶尔把最难受的项置顶）**。其余去重、排依赖、划批次、写测试、盯 CI、合并发版全部交由 Agent 完成。

| 你想做什么 | 建议会话方式 | 直接这样说 | 对应 Skill | 是否改代码 / 发版 |
|---|---|---|---|---|
| 随时汇报 Bug、UI 瑕疵、功能想法或重构念头 | 随时聊（1 条或攒多条一起丢） | 直接描述 + 贴红框截图，或说「记录一下这几个反馈」 | [`feedback`](../.agents/skills/feedback/SKILL.md) | **不改代码**，对齐后自动建/并 GitHub Issue |
| 某条问题看着特别难受，想插队优先修 | 在 `feedback` 或开工时顺口提 | 「这个很影响体验，优先修 / 置顶」 | `feedback` / `iterate` | 给 Issue 挂 `pinned` 标签，排期自动置顶 |
| 先看一眼当前积压了啥、下一批打算做什么 | 新开会话 | 「看看积压」 / 「下一步打算做什么」 | [`iterate`](../.agents/skills/iterate/SKILL.md) | **不改代码**，只输出排优队列与建议批次 |
| 额度合适，正式启动一轮持续改进 | **建议新开会话**（省上下文额度） | 「开工」 / 「迭代」 / 「修一批」（可附「这次只做轻量的」） | [`iterate`](../.agents/skills/iterate/SKILL.md) | 自动选批 → PR → CI 合并 → 按规则打 Tag |
| 额度充裕且快重置，想单窗口并行跑 2 批（默认 2，可指定 `/parallel 3`） | **新开 1 个会话** | 直接发 `/parallel`（或 `/parallel 3`） | [`parallel`](../.agents/skills/parallel/SKILL.md) | 主 Agent 统筹拆批 + 隔离分支 Subagent 并行开 PR → 串行合并 + **统一只打 1 次 Tag** |
| 额度充裕，想手开 2 个独立窗口各跑一批 | 新开 2 个会话 | 两个窗口各发 `/iterate` | [`iterate`](../.agents/skills/iterate/SKILL.md) | `in-progress` 防重 + `.worktrees/` 隔离，各自合并发版 |
| 推进跨多会话的大重构 / 新里程碑 | **新开会话** | 「按计划继续」 / 「做 `<切片ID>`」 | [`run-plan`](../.agents/skills/run-plan/SKILL.md) | 仅当 [docs/plan.md](./plan.md) 有活跃切片时执行 |
| 某次破坏性改动已按提示改完 VPS `.env`，通知发版 | 当前或新会话 | 「VPS 准备好了，打 Tag 发布吧」 | `iterate` | 在 `main` 打正式 Tag 触发 GHCR 更新 |

> **省额度习惯**：`feedback`（讨论建单）与 `iterate`（动手施工）尽量分开会话。讨论留在 GitHub Issues 里，开工时新开干净会话，避免长对话每轮重复吞 Token。

---

## 2. 端到端完整实践步骤

### 步骤一：使用中发现问题 → 走 `feedback` 批判性整理

1. **怎么汇报最省排查轮次**：
   - 前端问题：直接发**圈出红框的截图 + 所在页面**；
   - 功能/体验不满：直接说**哪里不顺手、你期待什么**，不需要自己提前设计实现方案。
2. **Agent 会做什么**：
   - 先查代码核实现状（排除“其实已有但藏得深”或误解）；
   - **批判性讨论**：不盲从——如果想法破坏架构红线或把 UI 问题误判成数据结构问题，Agent 会直接反驳并给出替代方案；如果你的真实体验证明原设计不合理，Agent 也会被你说服；
   - 扫一遍现有 Open Issues，同根因直接合并补充、不重复建单，有先后关系的标上 `depends-on: #N`；
   - 与你对齐后落盘为带标准标签的 GitHub Issues：
     - **类型**：`bug` / `polish`（UI 或微交互打磨）/ `enhancement`（功能）/ `refactor`（结构重构）
     - **体量**：`size:S`（可打包）/ `size:M`（单 PR 聚焦）/ `size:L`（独立大改）
     - **区域**：`area:web` / `area:core` / `area:ext` / `area:ops`
     - **插队**：`pinned`（你点名优先）

### 步骤二：拍板开工 → 走 `iterate` 自主排优与交付

当你新开会话说 **「开工」** 或 **「迭代」** 后，Agent 按确定性规则自主决策“做什么、做多少”，你无需手动挑 Issue：

1. **自动排优顺序**：
   1. `P0` 阻断 Bug（影响正常使用或数据安全）；
   2. 你标了 `pinned` 的高痛点项（若它依赖前置 Issue，自动先拉入前置项并说明原因）；
   3. **高杠杆解锁项**（先做完能简化或作废后续多条小问题的改动）；
   4. **同区域最高体验性价比聚类**（例如把 3–6 个前端小打磨一次解决）。
2. **单会话批次边界（风险严格隔离，绝不混炒）**：
   - **紧急止血**：`1` 个阻断 Bug → 独立 PR；
   - **同区打磨包**：`3–6` 个同 `area:*` 的 `size:S` → **合并进 1 个 PR**，只付 1 次全量验证与 CI 成本；
   - **聚焦功能**：`1` 个 `size:M`（最多顺路捎带改到同一文件的 1–2 个极小修）→ 1 个 PR；
   - **结构重构**：严格 `1` 个 `size:L` / `refactor` 独立成 PR；若超出单会话体量，拆成多切片写入 [docs/plan.md](./plan.md) 改由 `run-plan` 逐块推进。
3. **自动交付闭环**：
   - 编码 + 补测试 + 同步文档（[GLOSSARY.md](../GLOSSARY.md)、[docs/requirements.md](./requirements.md)、[docs/architecture.md](./docs/architecture.md)，防止后续会话被旧文档误导）；
   - 跑 `mise run gen`（契约有变时）与 `mise run check`；
   - 开 PR（自动关联 `Closes #N`）→ 盯全量 CI + CodeQL 绿灯 → Squash Merge → 同步清理本地 `main`。

### 并行迭代（额度充裕时可选，推荐默认并发 = 2）

平时单会话跑 `/iterate` 零额外心智负担；额度充裕、临近重置时，支持两种并行形态：

- **模式 A（推荐，单窗口 `/parallel` 总控 + 隔离 Subagent）**：
  - 平时零常驻上下文消耗（`disable-model-invocation: true`，仅在你手动输入 `/parallel` 时激活，默认并行 `2` 批，也可指定 `/parallel 3`）；
  - **严格切分总控与施工权**：主 Agent 一次性扫 Issue 挑出相关性低的批次（若独立主线不足 `N` 条会自动限流并说明）→ 统一贴 `in-progress` 锁单并设置语义化中文标题（直接带 Issue 编号与主题，如 `#48,#50 侧栏与平台 + #49 改用户名`）→ 派发带独立分支工作区（`Workspace: "branch"`）的 Subagent 各自实现、过 `mise run check`、开 PR 并等 CI 绿灯；
  - Subagent 不碰合并与发版；总控按顺序逐个 squash-merge（若后一个 PR 需 rebase，直接 `send_message` 唤醒还保留上下文的对应 Subagent 原地 rebase + 重跑 `mise run gen/check`），最后统一摘标、清理全部临时分支工作区、**只打 1 次 Tag**（VPS 只更新一次）。
- **模式 B（手开 2 个独立 `/iterate` 窗口）**：
  - 每个会话各自贴 `in-progress` + 留 2 行非约束性认领评论，并在 `.worktrees/<分支短名>/` 独立工作树里干活，主目录始终干净停在 `main`；
  - 第二个窗口自动避开已认领与高重叠任务，后合并的 PR 自动 `rebase` + 重跑 `mise run gen` 自解冲突并动态递增 Tag。
- **怎么看哪些已被认领**：在 GitHub Issues 列表直接看黄色 **`in-progress`** 标签，或在任意会话问「看看积压」（按 进行中 / 建议下一批 / 其余待办 三栏展示）。
- **收尾清理保证**：每次合并或中止都会自动摘掉 `in-progress`、销毁临时 Subagent 分支工作区 / `.worktrees/<slug>` 目录并清理已合并的本地/远程分支，不留残留。

### 步骤三：自动发版判定（零多余版本状态）

项目**不维护 `-rc` 等预发布通道**，永远只有清晰的正式版本 Tag（`v0.3.1`、`v0.4.0`……），每次打 Tag 均由 [.github/workflows/release.yml](../.github/workflows/release.yml) 自动构建多架构镜像并更新 `ghcr.io/ogas1024/markhub:latest`、静态 CLI 二进制与 Firefox/Zen `.xpi` 扩展包：

- **自动打 Tag（默认）**：向后兼容的运行时改动（修 Bug / UI 打磨 / 常规功能 / 自动 SQL 迁移）合并后，Agent 立刻打 Patch 或 Minor Tag 触发构建；
- **跳过打 Tag**：纯文档、Skill、CI 配置类 PR，不触碰运行时代码，不浪费构建；
- **暂缓打 Tag（极少数破坏性变更）**：若本次合并需要你先在 VPS 上改 `.env` 或执行手工数据切换，Agent 合入 `main` 后先不打 Tag，明确告诉你 VPS 要改哪一行，等你改完确认后再打 Tag 推 `:latest`。

> **客户端更新提示**：Web UI 和后端改动在 VPS 更新容器后刷新浏览器即生效；仅当本次发版同时改动了本机 `markhub` CLI 或 `extension/` 扩展时，Agent 会在收尾汇总里提醒你去 GitHub Releases 下载更新对应产物。

### 步骤四：VPS 自动跟进最新版（一次性配置）

保持「VPS 主动拉取（Pull）」模式，不把 VPS SSH 密钥交给 GitHub，并直接复用 VPS 上已配置好的 Docker 代理链路。

#### 首次在 VPS 启用每 10 分钟自动更新（假设部署目录为 `/opt/markhub`）

```bash
# 1. 将仓库中的 deploy/update.sh 复制到你的 Compose 目录并赋权
chmod +x /opt/markhub/update.sh

# 2. 按实际部署目录检查并安装 systemd 服务与定时器
#    （如目录不是 /opt/markhub，先修改 service 文件中的 MARKHUB_DEPLOY_DIR 和 ExecStart）
sudo cp deploy/markhub-update.service deploy/markhub-update.timer /etc/systemd/system/
sudo systemctl daemon-reload
sudo systemctl enable --now markhub-update.timer

# 3. 核对定时器已生效
systemctl list-timers markhub-update.timer
```

#### 常用运维命令

```bash
# 不想等 10 分钟，发版构建完成后立即手动触发一次安全更新
sudo systemctl start markhub-update.service

# 查看最近更新与健康检查日志
journalctl -u markhub-update.service -n 50 --no-pager

# 临时暂停 / 恢复自动更新（做破坏性迁移准备前可用）
sudo systemctl stop markhub-update.timer
sudo systemctl start markhub-update.timer
```

`update.sh` 内部行为：先 `docker compose pull` 比对镜像 Digest（无新镜像零重启）→ 有新镜像才 `docker compose up -d` → 30 秒内探测 `/healthz` → **若不健康则自动重新打标并回滚至旧镜像**。

---

## 3. 随时大重构与数据迁移策略

单人自用 SQLite 项目不要被大厂繁重的迁移规程绑死，遵循双轨策略：

1. **常规小改（加字段、加索引、小修表）**：
   - 写 forward-only SQL 迁移（`internal/store/migrations/0002_xxx.sql`），不写脆弱的 `Down` 回滚 SQL；
   - `markhub` 启动检测到待执行迁移时，会先自动用 `VACUUM INTO` 把当前库冷备到 `/data/pre-migrate-backups/markhub-pre-migrate-*.db`（滚动保留最近 5 份），再执行迁移。
2. **伤筋动骨的数据结构大重构**：
   - 不硬写几百行脆弱的 SQLite 拆表重建 DDL；利用 MarkHub 已有的版本化全量 `export.json` 导出/恢复能力，编写**可单测验证的逻辑转换器**，在新 Schema 上干净重建后导入；
   - 始终守住**不可再生用户数据**（URL、自改标题、`note`、文件夹树、双语标签、墓碑、SmartList、加密设置）与**可重算派生数据**（`platform`/`kind`/FTS 索引/缩略图/AI 摘要）的边界。

---

## 4. 应急回滚速查

### 情况 A：新版本启动异常（已被 `update.sh` 自动回滚）
1. 看失败原因：`journalctl -u markhub-update.service -n 80 --no-pager`；
2. 暂停自动拉取避免 10 分钟后反复重试坏镜像：`sudo systemctl stop markhub-update.timer`；
3. 把报错日志直接丢给 Agent 修复并发布新 Patch 版本后，再 `sudo systemctl start markhub-update.timer`。

### 情况 B：新版本已跑起来，但线上行为或迁移有问题，需退回指定旧版本 + 旧库
```bash
cd /opt/markhub
sudo systemctl stop markhub-update.timer
docker compose stop markhub

# 若涉及数据库迁移回退，先留存当前库，再从自动冷备恢复（选最新一份 pre-migrate 文件）
ls -lt ./data/pre-migrate-backups/
cp ./data/markhub.db ./data/markhub.db.broken.$(date +%Y%m%d-%H%M%S)
rm -f ./data/markhub.db-wal ./data/markhub.db-shm
cp ./data/pre-migrate-backups/markhub-pre-migrate-<时间戳>-v<旧版本>.db ./data/markhub.db

# 将 docker-compose.yml 中的 image 临时改为上一个稳定 Tag（例如 :0.3.0）后拉起
docker compose up -d markhub
```

---

## 5. 实战磨合与约定迭代记录

> 之后在真实使用与多轮 `feedback` / `iterate` 中，凡是沉淀出的新习惯、省额度技巧或运维坑点，都可以直接追加在这里，并同步更新对应的 Skill：

- **2026-12-24（初始基线）**：确立 `feedback`（讨论建单不动代码）+ `iterate`（自主排优装箱交付）+ `run-plan`（多切片大计划）三套 Skill；放弃 `-rc` 预发布通道，改用「需手动动 VPS 的破坏性更新暂缓打 Tag」；补齐启动迁移前 `VACUUM INTO` 自动冷备与 `deploy/update.sh` 失败自回滚。
- **2026-12-24（首轮实战调优）**：在 `AGENTS.md` 固化“面向用户的讨论与汇报始终使用简体中文”（即便以纯英文 `/iterate` 开场）；将 `iterate` / `run-plan` / `feedback` 的 Antigravity 会话自动中文重命名提升为独立必做步骤并写入 `Done when`（遇沙盒拦截本地端口时自动提权单次重试 `UpdateConversation`），彻底避免侧边栏出现无意义的 `Iterate Request` 标题。
- **2026-12-25（并行迭代能力）**：新增 `in-progress` 认领锁标签与 `.worktrees/` 隔离工作树规程（补齐 `.gitignore`/`.dockerignore`/`.golangci.yml` 排除项），并独立拆出纯手动触发的 `/parallel` Skill（`disable-model-invocation: true`，默认 2 批，主 Agent 总控拆批/合入/统一打 1 次 Tag + 隔离分支 Subagent 专注内环开发，会话标题直接以 Issue 编号与中文语义命名）；明确预计涉及文件仅为非约束性参考，任务结束强制清理临时工作区、无用分支与 `in-progress` 标签。
