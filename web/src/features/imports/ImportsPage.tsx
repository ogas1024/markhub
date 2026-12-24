import { useMemo, useState, type ChangeEvent, type FormEvent } from "react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import {
  CheckCircle2,
  Download,
  RefreshCw,
  ShieldAlert,
  Skull,
  Trash2,
  Upload,
} from "lucide-react";
import { api, extractErrorDetail } from "../../api/client";
import {
  flattenFolderTree,
  formatDateTime,
  platformLabel,
  safeExternalHref,
} from "../../lib/format";
import type { FolderTreeNodeDTO, ImportJobDTO } from "../../lib/types";

type ImportTab = "raindrop" | "github" | "bilibili" | "tombstones";

function ImportJobCard({ job }: { job: ImportJobDTO }) {
  const [showErrors, setShowErrors] = useState(false);
  const r = job.report;
  const pct = r.total > 0 ? Math.min(100, Math.round((r.processed / r.total) * 100)) : job.status === "done" ? 100 : 0;

  return (
    <div className="rounded-xl border border-zinc-200 bg-white p-4 text-xs dark:border-zinc-800 dark:bg-zinc-900">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <div className="flex items-center gap-2">
          <span className="font-medium text-zinc-900 dark:text-zinc-100">
            {job.source === "raindrop" ? "Raindrop" : job.source === "github" ? "GitHub Stars" : "B 站 JSON"}
          </span>
          <span
            className={`rounded border px-1.5 py-0.5 font-mono text-[10px] ${
              job.status === "done"
                ? "border-emerald-300 bg-emerald-50 text-emerald-700 dark:border-emerald-800 dark:bg-emerald-950/50 dark:text-emerald-300"
                : job.status === "failed"
                  ? "border-red-300 bg-red-50 text-red-700 dark:border-red-900 dark:bg-red-950/50 dark:text-red-300"
                  : "border-amber-300 bg-amber-50 text-amber-800 dark:border-amber-800 dark:bg-amber-950/50 dark:text-amber-200"
            }`}
          >
            {job.status} · {r.phase}
          </span>
          <code className="font-mono text-[10px] text-zinc-400">{job.id}</code>
        </div>
        <span className="font-mono text-[11px] tabular-nums text-zinc-400">
          {formatDateTime(job.created_at)}
        </span>
      </div>

      <div className="mt-2.5 h-1.5 w-full overflow-hidden rounded-full bg-zinc-100 dark:bg-zinc-800">
        <div
          style={{ width: `${pct}%` }}
          className={`h-full rounded-full transition-all ${
            job.status === "failed"
              ? "bg-red-500"
              : job.status === "done"
                ? "bg-emerald-600 dark:bg-emerald-500"
                : "bg-zinc-900 dark:bg-zinc-200"
          }`}
        />
      </div>

      <div className="mt-2.5 flex flex-wrap gap-x-4 gap-y-1 font-mono text-[11px] tabular-nums text-zinc-600 dark:text-zinc-400">
        <span>
          进度 {r.processed}/{r.total}
        </span>
        <span className="text-emerald-700 dark:text-emerald-400">新增 {r.created}</span>
        <span>补全 {r.updated}</span>
        <span>跳过 {r.skipped}</span>
        <span>墓碑拦截 {r.tombstoned}</span>
        <span>草稿标签 +{r.draft_tags_created}</span>
        <span>封面队列 {r.thumbnails_queued}</span>
        {r.failed > 0 && <span className="text-red-600 dark:text-red-400">失败 {r.failed}</span>}
      </div>

      {job.last_error && (
        <p className="mt-2 text-red-600 dark:text-red-400">错误：{job.last_error}</p>
      )}

      {r.errors && r.errors.length > 0 && (
        <div className="mt-2">
          <button
            type="button"
            onClick={() => setShowErrors((v) => !v)}
            className="text-[11px] text-zinc-500 underline"
          >
            {showErrors ? "隐藏失败详情" : `查看 ${r.errors.length} 条失败记录`}
          </button>
          {showErrors && (
            <ul className="mt-1.5 max-h-40 space-y-1 overflow-auto rounded-lg bg-zinc-50 p-2 font-mono text-[10px] text-zinc-600 dark:bg-zinc-950 dark:text-zinc-400">
              {r.errors.map((er, idx) => (
                <li key={idx}>
                  {er.title || er.url || "(无标题)"} — {er.reason}
                </li>
              ))}
            </ul>
          )}
        </div>
      )}
    </div>
  );
}

export function ImportsPage({ folderTree }: { folderTree: FolderTreeNodeDTO[] }) {
  const qc = useQueryClient();
  const [tab, setTab] = useState<ImportTab>("raindrop");
  const folderOptions = useMemo(() => flattenFolderTree(folderTree), [folderTree]);

  // Raindrop form state
  const [rdMode, setRdMode] = useState<"api" | "file">("api");
  const [rdToken, setRdToken] = useState("");
  const [rdFileContent, setRdFileContent] = useState("");
  const [rdFileName, setRdFileName] = useState("");
  const [rdPreserveFolders, setRdPreserveFolders] = useState(true);
  const [rdGroupAsDraft, setRdGroupAsDraft] = useState(false);
  const [rdTargetFolder, setRdTargetFolder] = useState("");

  // GitHub form state
  const [ghToken, setGhToken] = useState("");
  const [ghIncludeLists, setGhIncludeLists] = useState(true);
  const [ghIncludeReadme, setGhIncludeReadme] = useState(true);
  const [ghGroupAsDraft, setGhGroupAsDraft] = useState(true);
  const [ghTargetFolder, setGhTargetFolder] = useState("");

  // Bilibili form state
  const [biliJsonText, setBiliJsonText] = useState("");
  const [biliFileName, setBiliFileName] = useState("");
  const [biliPreserveFolders, setBiliPreserveFolders] = useState(false);
  const [biliGroupAsDraft, setBiliGroupAsDraft] = useState(true);
  const [biliTargetFolder, setBiliTargetFolder] = useState("");

  // Tombstones filter
  const [tombPlatform, setTombPlatform] = useState("");
  const [feedback, setFeedback] = useState("");
  const [errorMsg, setErrorMsg] = useState("");

  const jobsQuery = useQuery({
    queryKey: ["import-jobs"],
    queryFn: async () => {
      const { data, error } = await api.GET("/api/v1/imports/jobs", {
        params: { query: { limit: 20 } },
      });
      if (error || !data) throw error ?? new Error("加载导入任务失败");
      return data;
    },
    refetchInterval: (query) => {
      const jobs = query.state.data?.jobs ?? [];
      return jobs.some((j) => j.status === "queued" || j.status === "running") ? 2000 : false;
    },
  });

  const tombstonesQuery = useQuery({
    queryKey: ["tombstones", tombPlatform],
    queryFn: async () => {
      const { data, error } = await api.GET("/api/v1/tombstones", {
        params: { query: { ...(tombPlatform ? { platform: tombPlatform } : {}), limit: 100 } },
      });
      if (error || !data) throw error ?? new Error("加载墓碑列表失败");
      return data;
    },
  });

  const onImportStarted = (msg: string) => {
    setErrorMsg("");
    setFeedback(msg);
    void qc.invalidateQueries({ queryKey: ["import-jobs"] });
    void qc.invalidateQueries({ queryKey: ["items"] });
    void qc.invalidateQueries({ queryKey: ["folders"] });
    void qc.invalidateQueries({ queryKey: ["tags"] });
    void qc.invalidateQueries({ queryKey: ["smartlists"] });
    void qc.invalidateQueries({ queryKey: ["smartlist-items"] });
  };

  const raindropMutation = useMutation({
    mutationFn: async () => {
      const { data, error } = await api.POST("/api/v1/imports/raindrop", {
        body: {
          mode: rdMode,
          ...(rdMode === "api" ? { api_token: rdToken.trim() } : { content: rdFileContent }),
          preserve_folders: rdPreserveFolders,
          group_as_draft_tag: rdGroupAsDraft,
          ...(!rdPreserveFolders && rdTargetFolder ? { target_folder_id: rdTargetFolder } : {}),
        },
      });
      if (error || !data) throw error ?? new Error("提交 Raindrop 导入失败");
      return data;
    },
    onSuccess: (job) => {
      setRdToken("");
      onImportStarted(`Raindrop 导入任务 ${job.id} 已加入队列，正在实时同步进度。`);
    },
    onError: (err) => setErrorMsg(extractErrorDetail(err)),
  });

  const githubMutation = useMutation({
    mutationFn: async () => {
      const { data, error } = await api.POST("/api/v1/imports/github", {
        body: {
          token: ghToken.trim(),
          include_lists: ghIncludeLists,
          include_readme: ghIncludeReadme,
          group_as_draft_tag: ghGroupAsDraft,
          ...(ghTargetFolder ? { target_folder_id: ghTargetFolder } : {}),
        },
      });
      if (error || !data) throw error ?? new Error("提交 GitHub 导入失败");
      return data;
    },
    onSuccess: (job) => {
      setGhToken("");
      onImportStarted(`GitHub Stars 导入任务 ${job.id} 已加入队列（完成后将自动清除临时 Token）。`);
    },
    onError: (err) => setErrorMsg(extractErrorDetail(err)),
  });

  const bilibiliMutation = useMutation({
    mutationFn: async () => {
      const { data, error } = await api.POST("/api/v1/imports/bilibili", {
        body: {
          content: biliJsonText,
          preserve_folders: biliPreserveFolders,
          group_as_draft_tag: biliGroupAsDraft,
          ...(!biliPreserveFolders && biliTargetFolder ? { target_folder_id: biliTargetFolder } : {}),
        },
      });
      if (error || !data) throw error ?? new Error("提交 B 站 JSON 导入失败");
      return data;
    },
    onSuccess: (job) => {
      onImportStarted(`B 站导入任务 ${job.id} 已加入队列，正在解析并入库。`);
    },
    onError: (err) => setErrorMsg(extractErrorDetail(err)),
  });

  const deleteTombstoneMutation = useMutation({
    mutationFn: async (id: string) => {
      const { error } = await api.DELETE("/api/v1/tombstones/{id}", {
        params: { path: { id } },
      });
      if (error) throw error;
    },
    onSuccess: () => {
      setErrorMsg("");
      void qc.invalidateQueries({ queryKey: ["tombstones"] });
    },
    onError: (err) => setErrorMsg(extractErrorDetail(err)),
  });

  const handleFileRead = (
    e: ChangeEvent<HTMLInputElement>,
    onLoad: (text: string, name: string) => void,
  ) => {
    const file = e.target.files?.[0];
    if (!file) return;
    const reader = new FileReader();
    reader.onload = () => {
      onLoad(typeof reader.result === "string" ? reader.result : "", file.name);
    };
    reader.readAsText(file);
  };

  const handleRaindropSubmit = (e: FormEvent) => {
    e.preventDefault();
    raindropMutation.mutate();
  };

  const handleGitHubSubmit = (e: FormEvent) => {
    e.preventDefault();
    githubMutation.mutate();
  };

  const handleBiliSubmit = (e: FormEvent) => {
    e.preventDefault();
    bilibiliMutation.mutate();
  };

  const jobs = jobsQuery.data?.jobs ?? [];
  const tombstones = tombstonesQuery.data?.tombstones ?? [];

  return (
    <div className="flex h-full flex-1 flex-col overflow-hidden">
      <header className="flex shrink-0 flex-wrap items-center justify-between gap-3 border-b border-zinc-200 bg-white px-4 py-3 sm:px-6 sm:py-3.5 dark:border-zinc-800 dark:bg-zinc-950">
        <div>
          <div className="flex items-center gap-2">
            <Download className="h-4 w-4 text-zinc-500" />
            <h1 className="text-sm font-semibold tracking-tight text-zinc-950 dark:text-zinc-50">
              平台导入与墓碑管理
            </h1>
          </div>
          <p className="mt-0.5 text-xs text-zinc-500 dark:text-zinc-400">
            幂等全量搬家与偶尔查漏补缺：绝不覆盖自定义标题、文件夹、正式标签与个人笔记，并自动跳过墓碑项。
          </p>
        </div>

        <button
          type="button"
          onClick={() => {
            void qc.invalidateQueries({ queryKey: ["import-jobs"] });
            void qc.invalidateQueries({ queryKey: ["tombstones"] });
          }}
          className="inline-flex items-center gap-1.5 rounded-lg border border-zinc-200 bg-white px-3 py-1.5 text-xs text-zinc-700 transition hover:bg-zinc-50 dark:border-zinc-800 dark:bg-zinc-900 dark:text-zinc-200 dark:hover:bg-zinc-800"
        >
          <RefreshCw className="h-3.5 w-3.5" />
          刷新状态
        </button>
      </header>

      <div className="flex-1 overflow-y-auto px-6 py-5">
        <div className="mx-auto max-w-5xl space-y-6">
          <div className="flex flex-wrap gap-1.5 border-b border-zinc-200 pb-3 dark:border-zinc-800">
            {(
              [
                { id: "raindrop", label: "Raindrop" },
                { id: "github", label: "GitHub Stars" },
                { id: "bilibili", label: "B 站 JSON" },
                { id: "tombstones", label: `墓碑列表 (${tombstonesQuery.data?.total ?? tombstones.length})` },
              ] as const
            ).map((item) => (
              <button
                key={item.id}
                type="button"
                onClick={() => {
                  setTab(item.id);
                  setErrorMsg("");
                }}
                className={`rounded-lg px-3.5 py-1.5 text-xs transition ${
                  tab === item.id
                    ? "bg-zinc-900 font-medium text-white dark:bg-zinc-100 dark:text-zinc-900"
                    : "border border-zinc-200 bg-white text-zinc-600 hover:bg-zinc-50 dark:border-zinc-800 dark:bg-zinc-900 dark:text-zinc-300 dark:hover:bg-zinc-800"
                }`}
              >
                {item.label}
              </button>
            ))}
          </div>

          {errorMsg && (
            <p role="alert" className="rounded-lg border border-red-200 bg-red-50 px-3.5 py-2.5 text-xs text-red-700 dark:border-red-900 dark:bg-red-950/40 dark:text-red-300">
              {errorMsg}
            </p>
          )}
          {feedback && (
            <div className="flex items-center gap-2 rounded-lg border border-emerald-300 bg-emerald-50/70 px-3.5 py-2.5 text-xs text-emerald-800 dark:border-emerald-800 dark:bg-emerald-950/40 dark:text-emerald-200">
              <CheckCircle2 className="h-4 w-4 shrink-0" />
              <span>{feedback}</span>
            </div>
          )}

          {tab === "raindrop" && (
            <form
              onSubmit={handleRaindropSubmit}
              className="space-y-4 rounded-xl border border-zinc-200 bg-white p-5 dark:border-zinc-800 dark:bg-zinc-900"
            >
              <div className="flex items-center gap-2">
                <button
                  type="button"
                  onClick={() => setRdMode("api")}
                  className={`rounded-md px-3 py-1 text-xs ${
                    rdMode === "api"
                      ? "bg-zinc-900 text-white dark:bg-zinc-100 dark:text-zinc-900"
                      : "border border-zinc-200 text-zinc-600 dark:border-zinc-700 dark:text-zinc-300"
                  }`}
                >
                  官方 API Token
                </button>
                <button
                  type="button"
                  onClick={() => setRdMode("file")}
                  className={`rounded-md px-3 py-1 text-xs ${
                    rdMode === "file"
                      ? "bg-zinc-900 text-white dark:bg-zinc-100 dark:text-zinc-900"
                      : "border border-zinc-200 text-zinc-600 dark:border-zinc-700 dark:text-zinc-300"
                  }`}
                >
                  上传导出文件（HTML / CSV / JSON）
                </button>
              </div>

              {rdMode === "api" ? (
                <div>
                  <label htmlFor="rd-token" className="mb-1.5 block text-xs font-medium text-zinc-600 dark:text-zinc-400">
                    Raindrop Test Token / OAuth Token
                  </label>
                  <input
                    id="rd-token"
                    type="password"
                    required
                    value={rdToken}
                    onChange={(e) => setRdToken(e.target.value)}
                    placeholder="仅在导入排队期以 AES-256-GCM 加密暂存，完成后立即擦除"
                    className="w-full rounded-lg border border-zinc-200 bg-transparent px-3 py-2 font-mono text-xs outline-none focus:border-zinc-500 dark:border-zinc-800"
                  />
                </div>
              ) : (
                <div>
                  <label className="mb-1.5 block text-xs font-medium text-zinc-600 dark:text-zinc-400">
                    选择 Raindrop 导出文件（支持 HTML / CSV / JSON）
                  </label>
                  <label className="flex cursor-pointer items-center justify-center gap-2 rounded-lg border border-dashed border-zinc-300 px-4 py-6 text-xs text-zinc-500 transition hover:border-zinc-500 dark:border-zinc-700">
                    <Upload className="h-4 w-4" />
                    <span>{rdFileName || "点击选择导出文件"}</span>
                    <input
                      type="file"
                      accept=".html,.htm,.csv,.json,text/html,text/csv,application/json"
                      className="hidden"
                      onChange={(e) =>
                        handleFileRead(e, (text, name) => {
                          setRdFileContent(text);
                          setRdFileName(name);
                        })
                      }
                    />
                  </label>
                </div>
              )}

              <div className="space-y-2 text-xs text-zinc-600 dark:text-zinc-400">
                <label className="flex items-center gap-2">
                  <input
                    type="checkbox"
                    checked={rdPreserveFolders}
                    onChange={(e) => setRdPreserveFolders(e.target.checked)}
                  />
                  沿用原 Raindrop Collection 嵌套文件夹树（取消则全部进入收件箱或指定文件夹）
                </label>
                <label className="flex items-center gap-2">
                  <input
                    type="checkbox"
                    checked={rdGroupAsDraft}
                    onChange={(e) => setRdGroupAsDraft(e.target.checked)}
                  />
                  将原 Collection 名称一次性转为草稿标签（Draft Tag）
                </label>
              </div>

              {!rdPreserveFolders && (
                <div>
                  <label className="mb-1 block text-xs font-medium text-zinc-600 dark:text-zinc-400">
                    目标文件夹（可选）
                  </label>
                  <select
                    value={rdTargetFolder}
                    onChange={(e) => setRdTargetFolder(e.target.value)}
                    className="w-full max-w-sm rounded-lg border border-zinc-200 bg-white px-3 py-1.5 text-xs outline-none dark:border-zinc-800 dark:bg-zinc-950"
                  >
                    <option value="">收件箱 (Inbox)</option>
                    {folderOptions.map((f) => (
                      <option key={f.id} value={f.id}>
                        {f.path}
                      </option>
                    ))}
                  </select>
                </div>
              )}

              <div className="flex justify-end">
                <button
                  type="submit"
                  disabled={
                    raindropMutation.isPending ||
                    (rdMode === "api" ? !rdToken.trim() : !rdFileContent.trim())
                  }
                  className="rounded-lg bg-zinc-900 px-4 py-1.5 text-xs font-medium text-white disabled:opacity-50 dark:bg-zinc-100 dark:text-zinc-900"
                >
                  {raindropMutation.isPending ? "提交中…" : "开始 Raindrop 导入"}
                </button>
              </div>
            </form>
          )}

          {tab === "github" && (
            <form
              onSubmit={handleGitHubSubmit}
              className="space-y-4 rounded-xl border border-zinc-200 bg-white p-5 dark:border-zinc-800 dark:bg-zinc-900"
            >
              <div>
                <label htmlFor="gh-token" className="mb-1.5 block text-xs font-medium text-zinc-600 dark:text-zinc-400">
                  GitHub 只读 Personal Access Token（GraphQL）
                </label>
                <input
                  id="gh-token"
                  type="password"
                  required
                  value={ghToken}
                  onChange={(e) => setGhToken(e.target.value)}
                  placeholder="ghp_... 或 github_pat_...（无需写权限；执行完自动擦除）"
                  className="w-full rounded-lg border border-zinc-200 bg-transparent px-3 py-2 font-mono text-xs outline-none focus:border-zinc-500 dark:border-zinc-800"
                />
              </div>

              <div className="space-y-2 text-xs text-zinc-600 dark:text-zinc-400">
                <label className="flex items-center gap-2">
                  <input
                    type="checkbox"
                    checked={ghIncludeLists}
                    onChange={(e) => setGhIncludeLists(e.target.checked)}
                  />
                  同步拉取 GitHub Star Lists 分组信息
                </label>
                <label className="flex items-center gap-2">
                  <input
                    type="checkbox"
                    checked={ghIncludeReadme}
                    onChange={(e) => setGhIncludeReadme(e.target.checked)}
                  />
                  拉取截断 README（前 16KB UTF-8 文本，供元数据检索召回）
                </label>
                <label className="flex items-center gap-2">
                  <input
                    type="checkbox"
                    checked={ghGroupAsDraft}
                    onChange={(e) => setGhGroupAsDraft(e.target.checked)}
                  />
                  将 Star List 名称一次性转为草稿标签（整理后零残留）
                </label>
              </div>

              <div>
                <label className="mb-1 block text-xs font-medium text-zinc-600 dark:text-zinc-400">
                  目标文件夹（可选）
                </label>
                <select
                  value={ghTargetFolder}
                  onChange={(e) => setGhTargetFolder(e.target.value)}
                  className="w-full max-w-sm rounded-lg border border-zinc-200 bg-white px-3 py-1.5 text-xs outline-none dark:border-zinc-800 dark:bg-zinc-950"
                >
                  <option value="">收件箱 (Inbox)</option>
                  {folderOptions.map((f) => (
                    <option key={f.id} value={f.id}>
                      {f.path}
                    </option>
                  ))}
                </select>
              </div>

              <div className="flex justify-end">
                <button
                  type="submit"
                  disabled={!ghToken.trim() || githubMutation.isPending}
                  className="rounded-lg bg-zinc-900 px-4 py-1.5 text-xs font-medium text-white disabled:opacity-50 dark:bg-zinc-100 dark:text-zinc-900"
                >
                  {githubMutation.isPending ? "提交中…" : "开始 GitHub Stars 导入"}
                </button>
              </div>
            </form>
          )}

          {tab === "bilibili" && (
            <form
              onSubmit={handleBiliSubmit}
              className="space-y-4 rounded-xl border border-zinc-200 bg-white p-5 dark:border-zinc-800 dark:bg-zinc-900"
            >
              <div className="flex items-start gap-2.5 rounded-lg border border-zinc-200 bg-zinc-50 p-3 text-xs text-zinc-600 dark:border-zinc-800 dark:bg-zinc-950 dark:text-zinc-400">
                <ShieldAlert className="mt-0.5 h-4 w-4 shrink-0 text-zinc-500" />
                <div>
                  <p className="font-medium text-zinc-800 dark:text-zinc-200">
                    Cookie 永不上服务器
                  </p>
                  <p className="mt-0.5">
                    推荐使用 MarkHub Zen / Firefox 浏览器扩展内置的「B 站同步」功能一键采集推送（复用本机登录态与家用 IP），
                    或上传 BiliShelf 导出的 JSON / 使用仓库内{" "}
                    <code className="font-mono">scripts/export-bilibili.js</code>{" "}
                    导出的收藏夹与关注 UP 主（<code className="font-mono">kind=account</code>）JSON 文件。
                  </p>
                </div>
              </div>

              <div>
                <label className="mb-1.5 block text-xs font-medium text-zinc-600 dark:text-zinc-400">
                  上传 JSON 文件或直接粘贴内容
                </label>
                <label className="mb-2 flex cursor-pointer items-center justify-center gap-2 rounded-lg border border-dashed border-zinc-300 px-4 py-4 text-xs text-zinc-500 transition hover:border-zinc-500 dark:border-zinc-700">
                  <Upload className="h-4 w-4" />
                  <span>{biliFileName || "点击选择 B 站导出 .json 文件"}</span>
                  <input
                    type="file"
                    accept=".json,application/json"
                    className="hidden"
                    onChange={(e) =>
                      handleFileRead(e, (text, name) => {
                        setBiliJsonText(text);
                        setBiliFileName(name);
                      })
                    }
                  />
                </label>
                <textarea
                  rows={5}
                  value={biliJsonText}
                  onChange={(e) => setBiliJsonText(e.target.value)}
                  placeholder='{"folders": [...], "followings": [...]}'
                  className="w-full resize-y rounded-lg border border-zinc-200 bg-transparent px-3 py-2 font-mono text-xs outline-none focus:border-zinc-500 dark:border-zinc-800"
                />
              </div>

              <div className="space-y-2 text-xs text-zinc-600 dark:text-zinc-400">
                <label className="flex items-center gap-2">
                  <input
                    type="checkbox"
                    checked={biliPreserveFolders}
                    onChange={(e) => setBiliPreserveFolders(e.target.checked)}
                  />
                  按原收藏夹名自动创建文件夹
                </label>
                <label className="flex items-center gap-2">
                  <input
                    type="checkbox"
                    checked={biliGroupAsDraft}
                    onChange={(e) => setBiliGroupAsDraft(e.target.checked)}
                  />
                  将收藏夹名 / 关注分组名一次性转为草稿标签
                </label>
              </div>

              {!biliPreserveFolders && (
                <div>
                  <label className="mb-1 block text-xs font-medium text-zinc-600 dark:text-zinc-400">
                    目标文件夹（可选）
                  </label>
                  <select
                    value={biliTargetFolder}
                    onChange={(e) => setBiliTargetFolder(e.target.value)}
                    className="w-full max-w-sm rounded-lg border border-zinc-200 bg-white px-3 py-1.5 text-xs outline-none dark:border-zinc-800 dark:bg-zinc-950"
                  >
                    <option value="">收件箱 (Inbox)</option>
                    {folderOptions.map((f) => (
                      <option key={f.id} value={f.id}>
                        {f.path}
                      </option>
                    ))}
                  </select>
                </div>
              )}

              <div className="flex justify-end">
                <button
                  type="submit"
                  disabled={!biliJsonText.trim() || bilibiliMutation.isPending}
                  className="rounded-lg bg-zinc-900 px-4 py-1.5 text-xs font-medium text-white disabled:opacity-50 dark:bg-zinc-100 dark:text-zinc-900"
                >
                  {bilibiliMutation.isPending ? "提交中…" : "开始 B 站 JSON 导入"}
                </button>
              </div>
            </form>
          )}

          {tab === "tombstones" && (
            <div className="space-y-3 rounded-xl border border-zinc-200 bg-white p-5 dark:border-zinc-800 dark:bg-zinc-900">
              <div className="flex flex-wrap items-center justify-between gap-2">
                <div className="flex items-center gap-2">
                  <Skull className="h-4 w-4 text-zinc-500" />
                  <h2 className="text-xs font-semibold text-zinc-900 dark:text-zinc-100">
                    已由你彻底清除的条目（Tombstones）
                  </h2>
                </div>
                <select
                  aria-label="按平台筛选墓碑"
                  value={tombPlatform}
                  onChange={(e) => setTombPlatform(e.target.value)}
                  className="rounded-md border border-zinc-200 bg-white px-2.5 py-1 text-xs outline-none dark:border-zinc-800 dark:bg-zinc-950"
                >
                  <option value="">全部平台</option>
                  <option value="github">GitHub</option>
                  <option value="bilibili">B 站</option>
                  <option value="youtube">YouTube</option>
                  <option value="web">网页</option>
                </select>
              </div>
              <p className="text-xs text-zinc-500 dark:text-zinc-400">
                下列链接在后续平台查漏补缺时会被自动忽略；若需重新允许导入，可在此解除对应墓碑。
              </p>

              {tombstonesQuery.isPending ? (
                <p className="py-8 text-center text-xs text-zinc-400">加载中…</p>
              ) : tombstones.length === 0 ? (
                <p className="py-8 text-center text-xs text-zinc-400">当前无墓碑记录</p>
              ) : (
                <div className="divide-y divide-zinc-100 border-t border-zinc-100 dark:divide-zinc-800 dark:border-zinc-800">
                  {tombstones.map((tb) => {
                    const href = safeExternalHref(tb.url_snapshot);
                    return (
                      <div key={tb.id} className="flex items-center justify-between gap-3 py-3 text-xs">
                        <div className="min-w-0 flex-1">
                          <div className="flex items-center gap-2">
                            <span className="rounded bg-zinc-100 px-1.5 py-0.5 text-[10px] text-zinc-600 dark:bg-zinc-800 dark:text-zinc-300">
                              {platformLabel(tb.platform)}
                            </span>
                            {href ? (
                              <a
                                href={href}
                                target="_blank"
                                rel="noopener noreferrer"
                                className="truncate font-medium text-zinc-900 hover:underline dark:text-zinc-100"
                              >
                                {tb.title_snapshot}
                              </a>
                            ) : (
                              <span className="truncate font-medium text-zinc-900 dark:text-zinc-100">
                                {tb.title_snapshot}
                              </span>
                            )}
                          </div>
                          <div className="mt-1 flex flex-wrap gap-x-3 font-mono text-[10px] text-zinc-400">
                            <span className="truncate">{tb.canonical_key}</span>
                            <span>删除于 {formatDateTime(tb.deleted_at)}</span>
                          </div>
                        </div>

                        <button
                          type="button"
                          disabled={deleteTombstoneMutation.isPending}
                          onClick={() => deleteTombstoneMutation.mutate(tb.id)}
                          className="inline-flex shrink-0 items-center gap-1 rounded-md border border-zinc-200 px-2.5 py-1 text-[11px] text-zinc-600 transition hover:bg-zinc-50 hover:text-zinc-900 dark:border-zinc-700 dark:text-zinc-300 dark:hover:bg-zinc-800"
                        >
                          <Trash2 className="h-3 w-3" />
                          解除墓碑
                        </button>
                      </div>
                    );
                  })}
                </div>
              )}
            </div>
          )}

          {tab !== "tombstones" && (
            <section className="space-y-3">
              <h2 className="text-xs font-semibold text-zinc-700 dark:text-zinc-300">
                导入任务进度与历史记录（<span className="font-mono tabular-nums">{jobs.length}</span>）
              </h2>
              {jobsQuery.isPending ? (
                <p className="py-6 text-center text-xs text-zinc-400">加载任务记录…</p>
              ) : jobs.length === 0 ? (
                <p className="rounded-xl border border-zinc-200 bg-white px-4 py-8 text-center text-xs text-zinc-400 dark:border-zinc-800 dark:bg-zinc-900">
                  暂无导入任务记录
                </p>
              ) : (
                <div className="space-y-2.5">
                  {jobs.map((job) => (
                    <ImportJobCard key={job.id} job={job} />
                  ))}
                </div>
              )}
            </section>
          )}
        </div>
      </div>
    </div>
  );
}
