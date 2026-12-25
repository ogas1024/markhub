import { useEffect, useRef, useState, type FormEvent } from "react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { AlertTriangle, ChevronRight, Download, FileCode2, GitPullRequest } from "lucide-react";
import { api, downloadAuthenticatedFile, extractErrorDetail } from "../../api/client";
import { formatDateTime } from "../../lib/format";
import type { PendingPlanSummaryDTO } from "../../lib/types";

const STATUS_BADGE: Record<PendingPlanSummaryDTO["status"], { label: string; cls: string }> = {
  pending: {
    label: "待审",
    cls: "border-amber-300 bg-amber-50 text-amber-800 dark:border-amber-800 dark:bg-amber-950/50 dark:text-amber-200",
  },
  applied: {
    label: "已应用",
    cls: "border-emerald-300 bg-emerald-50 text-emerald-700 dark:border-emerald-800 dark:bg-emerald-950/50 dark:text-emerald-300",
  },
  discarded: {
    label: "已放弃",
    cls: "border-zinc-200 bg-zinc-100 text-zinc-500 dark:border-zinc-700 dark:bg-zinc-800 dark:text-zinc-400",
  },
};

export function PlansListPage({ onNavigate }: { onNavigate: (to: string) => void }) {
  const qc = useQueryClient();
  const [statusFilter, setStatusFilter] = useState<"" | "pending" | "applied" | "discarded">("");
  const [showSubmit, setShowSubmit] = useState(false);
  const [planTitle, setPlanTitle] = useState("");
  const [yamlText, setYamlText] = useState("");
  const [errorMsg, setErrorMsg] = useState("");
  const lastSyncedVersionRef = useRef<number | null>(null);
  const lastSyncedPendingSigRef = useRef<string | null>(null);

  const plansQuery = useQuery({
    queryKey: ["plans", statusFilter],
    queryFn: async () => {
      const { data, error } = await api.GET("/api/v1/plans", {
        params: {
          query: {
            ...(statusFilter ? { status: statusFilter } : {}),
            limit: 50,
          },
        },
      });
      if (error || !data) throw error ?? new Error("加载变更计划失败");
      return data;
    },
  });

  useEffect(() => {
    const data = plansQuery.data;
    if (!data) return;

    const observedVersion = data.current_structure_version;
    const foldersCache = qc.getQueryData<{ structure_version?: number }>(["folders"]);
    if (
      foldersCache !== undefined &&
      foldersCache.structure_version !== observedVersion &&
      lastSyncedVersionRef.current !== observedVersion
    ) {
      lastSyncedVersionRef.current = observedVersion;
      void qc.invalidateQueries({ queryKey: ["folders"] });
      void qc.invalidateQueries({ queryKey: ["tags"] });
      void qc.invalidateQueries({ queryKey: ["smartlists"] });
      void qc.invalidateQueries({ queryKey: ["items"] });
    }

    if (statusFilter === "") {
      const loadedPending = (data.plans ?? []).filter((p) => p.status === "pending");
      const loadedSig = `${observedVersion}|${loadedPending
        .map((p) => `${p.id}:${p.is_stale ? 1 : 0}`)
        .join(",")}`;
      const pendingCache = qc.getQueryData<{
        current_structure_version?: number;
        plans?: PendingPlanSummaryDTO[] | null;
      }>(["plans", "pending"]);
      if (pendingCache !== undefined) {
        const cachedPending = (pendingCache.plans ?? []).filter((p) => p.status === "pending");
        const cachedSig = `${pendingCache.current_structure_version ?? ""}|${cachedPending
          .map((p) => `${p.id}:${p.is_stale ? 1 : 0}`)
          .join(",")}`;
        if (cachedSig !== loadedSig && lastSyncedPendingSigRef.current !== loadedSig) {
          lastSyncedPendingSigRef.current = loadedSig;
          void qc.invalidateQueries({ queryKey: ["plans", "pending"] });
        }
      }
    }
  }, [plansQuery.data, qc, statusFilter]);

  const createPlanMutation = useMutation({
    mutationFn: async () => {
      const { data, error } = await api.POST("/api/v1/plans", {
        body: {
          yaml: yamlText,
          ...(planTitle.trim() ? { title: planTitle.trim() } : {}),
        },
      });
      if (error || !data) throw error ?? new Error("校验 YAML 失败");
      return data;
    },
    onSuccess: (created) => {
      setYamlText("");
      setPlanTitle("");
      setShowSubmit(false);
      setErrorMsg("");
      void qc.invalidateQueries({ queryKey: ["plans"] });
      onNavigate(`/plans/${encodeURIComponent(created.id)}`);
    },
    onError: (err) => setErrorMsg(extractErrorDetail(err)),
  });

  const handleCreate = (e: FormEvent) => {
    e.preventDefault();
    if (!yamlText.trim()) return;
    setErrorMsg("");
    createPlanMutation.mutate();
  };

  const handleDownloadStructure = async () => {
    try {
      await downloadAuthenticatedFile("/api/v1/export/structure", "structure.yaml");
    } catch (err) {
      setErrorMsg(extractErrorDetail(err));
    }
  };

  const plans = plansQuery.data?.plans ?? [];
  const currentVersion = plansQuery.data?.current_structure_version ?? 0;

  return (
    <div className="flex h-full flex-1 flex-col overflow-hidden">
      <header className="flex shrink-0 flex-wrap items-center justify-between gap-3 border-b border-zinc-200 bg-white px-4 py-3 sm:px-6 sm:py-3.5 dark:border-zinc-800 dark:bg-zinc-950">
        <div>
          <div className="flex items-center gap-2">
            <GitPullRequest className="h-4 w-4 text-zinc-500" />
            <h1 className="text-sm font-semibold tracking-tight text-zinc-950 dark:text-zinc-50">
              待审变更计划（Pending Plans）
            </h1>
            <span className="shrink-0 whitespace-nowrap rounded border border-zinc-200 px-1.5 py-0 font-mono text-[11px] tabular-nums text-zinc-500 dark:border-zinc-800">
              当前结构 v{currentVersion}
            </span>
          </div>
          <p className="mt-0.5 text-xs text-zinc-500 dark:text-zinc-400">
            由外部 Agent（CLI / MCP）或手动提交的 Dry-run 结构重构方案；应用前自动保存完整结构快照。
          </p>
        </div>

        <div className="flex items-center gap-2">
          <button
            type="button"
            onClick={() => void handleDownloadStructure()}
            className="inline-flex items-center gap-1.5 rounded-lg border border-zinc-200 bg-white px-3 py-1.5 text-xs font-medium text-zinc-700 transition hover:bg-zinc-50 dark:border-zinc-800 dark:bg-zinc-900 dark:text-zinc-200 dark:hover:bg-zinc-800"
          >
            <Download className="h-3.5 w-3.5" />
            导出当前 structure.yaml
          </button>
          <button
            type="button"
            onClick={() => setShowSubmit((v) => !v)}
            className="inline-flex items-center gap-1.5 rounded-lg bg-zinc-900 px-3 py-1.5 text-xs font-medium text-white transition hover:bg-zinc-800 dark:bg-zinc-100 dark:text-zinc-900 dark:hover:bg-zinc-200"
          >
            <FileCode2 className="h-3.5 w-3.5" />
            {showSubmit ? "收起 YAML 提交" : "提交 structure.yaml"}
          </button>
        </div>
      </header>

      <div className="flex-1 overflow-y-auto px-6 py-5">
        <div className="mx-auto max-w-5xl space-y-5">
          {showSubmit && (
            <form
              onSubmit={handleCreate}
              className="space-y-3 rounded-xl border border-zinc-200 bg-white p-4 dark:border-zinc-800 dark:bg-zinc-900"
            >
              <div className="flex items-center justify-between">
                <h2 className="text-xs font-semibold text-zinc-900 dark:text-zinc-100">
                  提交目标 structure.yaml（Dry-run 校验）
                </h2>
                <span className="font-mono text-[11px] text-zinc-400">
                  需匹配 base_version: {currentVersion}
                </span>
              </div>
              <input
                type="text"
                value={planTitle}
                onChange={(e) => setPlanTitle(e.target.value)}
                placeholder="计划标题（可选，默认取 YAML intent）"
                className="w-full rounded-lg border border-zinc-200 bg-transparent px-3 py-1.5 text-xs outline-none focus:border-zinc-500 dark:border-zinc-800"
              />
              <textarea
                rows={8}
                required
                value={yamlText}
                onChange={(e) => setYamlText(e.target.value)}
                placeholder="schema_version: 1&#10;base_version: ..."
                className="w-full resize-y rounded-lg border border-zinc-200 bg-zinc-50/70 px-3 py-2 font-mono text-xs outline-none focus:border-zinc-500 dark:border-zinc-800 dark:bg-zinc-950"
              />
              {errorMsg && (
                <p role="alert" className="text-xs text-red-600 dark:text-red-400">
                  {errorMsg}
                </p>
              )}
              <div className="flex justify-end gap-2">
                <button
                  type="button"
                  onClick={() => setShowSubmit(false)}
                  className="rounded-lg border border-zinc-200 px-3 py-1.5 text-xs text-zinc-600 dark:border-zinc-700 dark:text-zinc-300"
                >
                  取消
                </button>
                <button
                  type="submit"
                  disabled={!yamlText.trim() || createPlanMutation.isPending}
                  className="rounded-lg bg-zinc-900 px-3.5 py-1.5 text-xs font-medium text-white disabled:opacity-50 dark:bg-zinc-100 dark:text-zinc-900"
                >
                  {createPlanMutation.isPending ? "校验生成中…" : "生成 Dry-run 预览"}
                </button>
              </div>
            </form>
          )}

          <div className="flex items-center gap-1.5">
            {(
              [
                { id: "", label: "全部" },
                { id: "pending", label: "待审" },
                { id: "applied", label: "已应用" },
                { id: "discarded", label: "已放弃" },
              ] as const
            ).map((tab) => (
              <button
                key={tab.id || "all"}
                type="button"
                onClick={() => setStatusFilter(tab.id)}
                className={`rounded-lg px-3 py-1.5 text-xs transition ${
                  statusFilter === tab.id
                    ? "bg-zinc-900 font-medium text-white dark:bg-zinc-100 dark:text-zinc-900"
                    : "border border-zinc-200 bg-white text-zinc-600 hover:bg-zinc-50 dark:border-zinc-800 dark:bg-zinc-900 dark:text-zinc-400 dark:hover:bg-zinc-800"
                }`}
              >
                {tab.label}
              </button>
            ))}
          </div>

          {plansQuery.isPending ? (
            <div className="py-16 text-center text-xs text-zinc-400">正在加载计划列表…</div>
          ) : plans.length === 0 ? (
            <div className="rounded-xl border border-zinc-200 bg-white px-6 py-14 text-center dark:border-zinc-800 dark:bg-zinc-900">
              <p className="text-sm font-medium text-zinc-700 dark:text-zinc-300">暂无变更计划</p>
              <p className="mt-1 text-xs text-zinc-400">
                在终端运行 <code className="font-mono">markhub plan apply structure.yaml</code> 或经 MCP 调用{" "}
                <code className="font-mono">propose_structure_plan</code> 后，计划会出现在此处。
              </p>
            </div>
          ) : (
            <div className="divide-y divide-zinc-100 overflow-hidden rounded-xl border border-zinc-200 bg-white dark:divide-zinc-800 dark:border-zinc-800 dark:bg-zinc-900">
              {plans.map((p) => {
                const badge = STATUS_BADGE[p.status];
                return (
                  <button
                    key={p.id}
                    type="button"
                    onClick={() => onNavigate(`/plans/${encodeURIComponent(p.id)}`)}
                    className="flex w-full items-center justify-between gap-4 px-5 py-4 text-left transition hover:bg-zinc-50 dark:hover:bg-zinc-800/40"
                  >
                    <div className="min-w-0 flex-1">
                      <div className="flex flex-wrap items-center gap-2">
                        <span className={`inline-flex shrink-0 items-center whitespace-nowrap rounded border px-1.5 py-0.5 text-[10px] font-medium ${badge.cls}`}>
                          {badge.label}
                        </span>
                        <span className="truncate text-sm font-medium text-zinc-900 dark:text-zinc-100">
                          {p.title}
                        </span>
                        {p.status === "pending" && p.is_stale && (
                          <span className="inline-flex shrink-0 items-center gap-1 whitespace-nowrap rounded border border-red-300 bg-red-50 px-1.5 py-0.5 text-[10px] text-red-700 dark:border-red-900 dark:bg-red-950/50 dark:text-red-300">
                            <AlertTriangle className="h-3 w-3" />
                            已过期（基线 v{p.base_version} ≠ v{p.current_structure_version}）
                          </span>
                        )}
                      </div>

                      <div className="mt-1.5 flex flex-wrap items-center gap-x-3 gap-y-1 font-mono text-[11px] tabular-nums text-zinc-500 dark:text-zinc-400">
                        <span>{p.id}</span>
                        <span>提交者: {p.actor}</span>
                        <span>
                          文件夹 +{p.summary.folders_created}/~{p.summary.folders_updated}/-{p.summary.folders_deleted}
                        </span>
                        <span>
                          标签 ↑{p.summary.tags_promoted} ⇄{p.summary.tags_merged} +{p.summary.tags_created}
                        </span>
                        <span>搬迁 {p.summary.items_moved} 条</span>
                        <span>{formatDateTime(p.created_at)}</span>
                      </div>
                    </div>

                    <ChevronRight className="h-4 w-4 shrink-0 text-zinc-400" />
                  </button>
                );
              })}
            </div>
          )}
        </div>
      </div>
    </div>
  );
}
