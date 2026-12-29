# MarkHub

个人私有、外部 Agent 友好的多平台书签库，用于长期收藏、元数据检索与随时推倒重来的结构重构。

## Language

### 条目与分类

**Item（条目）**:
一条对应唯一 URL 的收藏记录，包含标题、个人笔记、自动推导的 **Platform** 与 **Kind**、平台元数据及本地封面缩略图。Web 详情抽屉会自动保存自定义标题、个人笔记、所属文件夹和标签。修改 URL 需手动保存。
_Avoid_: Bookmark, Link（仅用于指代 `kind=link`）, Entry, Record, Node

**Platform（平台）**:
从 **Item** 的 URL 自动推导出的来源站点标识（如 `bilibili`、`youtube`、`github`、`x`、`linuxdo`、`web`）。
_Avoid_: Source, Provider, Origin

**Kind（结构类型）**:
从 **Item** 的 URL 自动推导出的 4 种结构形态之一：`video`（视频）、`repo`（代码仓库）、`account`（创作者/用户主页）、`link`（其余全部网页与帖子）。
_Avoid_: Type, ItemType, Category, Post

**Note（笔记）**:
附属于单个 **Item** 的个人 Markdown 备注，用于记录收藏理由、视频分 P/时间点或回忆线索；系统绝不在重构或导入时静默覆盖。
_Avoid_: Highlight, Annotation, Standalone Note, Anchor

**Keywords（关键词）**:
来自平台 Topics 或 AI 抽取的辅助检索词，仅用于搜索召回，不属于 **Tag** 词表。
_Avoid_: Auto-tags, Raw tags

### 组织体系

**Folder（文件夹）**:
无限嵌套的目录树节点；每个 **Item** 至多归属一个 **Folder**，表达它的唯一主要归宿。
_Avoid_: Collection, Directory, Group, Bucket

**Inbox（收件箱）**:
所有尚未分配 **Folder** 的 **Item** 所处的默认集合，并非一个真实的持久化文件夹实体。
_Avoid_: Unsorted, Uncategorized

**Tag（标签）**:
独立维护的横切维度（含单一主名 `name` 与可选别名数组 `aliases`，主名不限语言且全局大小写不敏感唯一），支持浅层 2 级分面与父级汇总，分为 **Formal Tag** 与 **Draft Tag** 两种状态。
_Avoid_: Label, Category

**Formal Tag（正式标签）**:
已确认纳入规范词表的 **Tag**，AI 保存推荐仅从中选取。
_Avoid_: Active tag, Official tag

**Draft Tag（草稿标签）**:
保存或导入时零压力产生的临时 **Tag**，可立即参与搜索与视图，等待后续交由外部 Agent 批处理升格、合并或清理。
_Avoid_: Pending tag, Temp tag, Unverified tag

**SmartList（纯查询视图）**:
完全无状态的保存查询，支持父子嵌套与自定义展示形态，底层按 **Folder** 与 **Tag** 的稳定 ID 绑定，不保存手动拉入或排除例外。
_Avoid_: View, Virtual folder, Shelf, Dynamic list

### 重构与数据安全

**Server Version（服务版本）**:
当前运行的 MarkHub 服务端构建版本（发布标签或 `dev`），登录后可在系统设置中查看，与组织结构的 `structure_version` 无关。

**API Token**:
供扩展、CLI 或外部 Agent 使用的具名 Bearer 凭据，权限分为只读与读写。吊销后立即失效，保留记录供审计。

**Guide（整理规则）**:
一份纯 Markdown 文本，记录个人对 **Folder** 边界、**Tag** 规范与例外的约定，供外部 Agent 重构时遵循。
_Avoid_: Prompt, Policy, Rule

**Pending Plan（待审变更计划）**:
外部 Agent 提交结构变更后生成的单活跃槽位 Dry-run 方案，包含合法性校验、结构差异、实时漂移提醒与搬迁样本；新提交会自动取代未应用的旧草稿，经确认后才会落库。
_Avoid_: Changeset, Draft PR, Proposal

**Structure Snapshot（结构快照）**:
批量重构落库前自动保存的完整组织结构状态（含全部 **Folder**、**Tag**、**Item** 归属映射及当时 **Guide** 副本），支持对比与一键回滚，不影响条目笔记与内容。
_Avoid_: Checkpoint, Backup（专指全库导出/WebDAV 备份）, Undo log

**Tombstone（墓碑）**:
当用户从回收站彻底清除某条 **Item** 后留下的标识记录，用于阻止后续平台查漏补缺将其重新导入。
_Avoid_: Blacklist, Ignore list, Soft delete（专指回收站）
