# B 站收藏与关注本机导出说明（Cookie 永不上服务器）

MarkHub 严守 **Cookie 永不上 VPS** 原则（见 [docs/requirements.md](./requirements.md) D20）。
在 M1 阶段，可以通过以下任意一种本机方式导出 B 站 JSON，再上传至 MarkHub（`POST /api/v1/imports/bilibili`）：

## 方式一：使用 BiliShelf 浏览器扩展导出 JSON

1. 在 Zen / Firefox 中打开 **BiliShelf** 扩展，同步收藏夹后导出为 **JSON** 格式。
2. 将导出的 JSON 上传至 MarkHub 的 B 站导入接口：
   - 可选勾选 `group_as_draft_tag: true`，将原 B 站收藏夹名一次性转为 `draft` 草稿标签，便于后续交由外部 Agent 批处理归类与清理。
   - 重复导入完全幂等，不会覆盖你的个人标题、文件夹、正式标签或 `note`；已在回收站彻底清除（留有墓碑）的条目也不会复活。

## 方式二：本机浏览器控制台一键导出脚本（收藏夹 + 关注 UP 主）

如果你希望同时导出 **全部自建收藏夹（`kind=video`）** 与 **关注 UP 主（`kind=account`）**，且不想手动复制 `SESSDATA` Cookie：

1. 在已登录 B 站的浏览器中打开 `https://www.bilibili.com`。
2. 打开开发者工具（`F12` → Console），粘贴并执行 [scripts/export-bilibili.js](../scripts/export-bilibili.js)。
3. 脚本会复用当前浏览器的登录态与家用网络，带 600–1200ms 随机节流间隔（防 `-352` 风控）自动抓取收藏夹与关注列表，并在本机下载 `markhub-bilibili-export-YYYY-MM-DD.json`。
4. 将生成的 JSON 文件提交给 MarkHub（`POST /api/v1/imports/bilibili`）：

```bash
curl -X POST "$MARKHUB_URL/api/v1/imports/bilibili" \
  -H "Authorization: Bearer $MARKHUB_TOKEN" \
  -H "Content-Type: application/json" \
  -d "$(jq -Rs '{content: ., group_as_draft_tag: true}' markhub-bilibili-export-2026-12-23.json)"
```

> **后续演进（M2）**：Zen 浏览器扩展上线后，将直接提供一键同步按钮，复用浏览器登录态将同一份统一 JSON 格式推送到 `POST /api/v1/imports/bilibili`，彻底告别手动导出文件。
