import { useEffect, useRef, useState } from "react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import {
  AlertTriangle,
  ArrowLeft,
  CheckCircle2,
  ChevronDown,
  ChevronRight,
  History,
  ShieldCheck,
  XCircle,
} from "lucide-react";
import { api, extractErrorDetail } from "../../api/client";
import { PlanDiffBody } from "../../components/DiffView";
import { formatDateTime } from "../../lib/format";
import type { PendingPlanSummaryDTO } from "../../lib/types";

export function PlanPreviewPage({
  planId,
  onNavigate,
}: {
  planId: string;
  onNavigate: (to: string) => void;
}) {
  const qc = useQueryClient();
  const [yamlOpen, setYamlOpen] = useState(false);
  const [confirmDiscard, setConfirmDiscard] = useState(false);
  const [appliedSnapshotId, setAppliedSnapshotId] = useState<string | null>(null);
  const [actionError, setActionError] = useState("");
  const lastSyncedVersionRef = useRef<number | null>(null);
  const lastSyncedPlanSigRef = useRef<string | null>(null);

  const planQuery = useQuery({
    queryKey: ["plan", planId],
    queryFn: async () => {
      const { data, error } = await api.GET("/api/v1/plans/{id}", {
        params: { path: { id: planId } },
      });
      if (error || !data) throw error ?? new Error("未找到该变更计划");
      return data;
    },
  });

  useEffect(() => {
    const loaded = planQuery.data;
    if (!loaded) return;

    const observedVersion = loaded.current_structure_version;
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

    const pendingCache = qc.getQueryData<{
      current_structure_version?: number;
      plans?: PendingPlanSummaryDTO[] | null;
    }>(["plans", "pending"]);
    if (pendingCache !== undefined) {
      const cachedMatch = (pendingCache.plans ?? []).find((p) => p.id === loaded.id);
      const versionMismatch = pendingCache.current_structure_version !== observedVersion;
      const presenceMismatch =
        loaded.status === "pending"
          ? !cachedMatch || cachedMatch.is_stale !== loaded.is_stale
          : Boolean(cachedMatch);
      const sig = `${observedVersion}|${loaded.id}:${loaded.status}:${loaded.is_stale ? 1 : 0}`;
      if ((versionMismatch || presenceMismatch) && lastSyncedPlanSigRef.current !== sig) {
        lastSyncedPlanSigRef.current = sig;
        void qc.invalidateQueries({ queryKey: ["plans", "pending"] });
      }
    }
  }, [planQuery.data, qc]);

  const applyMutation = useMutation({
    mutationFn: async () => {
      const { data, error } = await api.POST("/api/v1/plans/{id}/apply", {
        params: { path: { id: planId } },
      });
      if (error || !data) throw error ?? new Error("应用计划失败");
      return data;
    },
    onSuccess: (res) => {
      setActionError("");
      setAppliedSnapshotId(res.snapshot.id);
      qc.setQueryData(["plan", planId], res.plan);
      void qc.invalidateQueries({ queryKey: ["plans"] });
      void qc.invalidateQueries({ queryKey: ["folders"] });
      void qc.invalidateQueries({ queryKey: ["tags"] });
      void qc.invalidateQueries({ queryKey: ["items"] });
      void qc.invalidateQueries({ queryKey: ["smartlists"] });
      void qc.invalidateQueries({ queryKey: ["smartlist-items"] });
      void qc.invalidateQueries({ queryKey: ["snapshots"] });
    },
    onError: (err) => setActionError(extractErrorDetail(err)),
  });

  const discardMutation = useMutation({
    mutationFn: async () => {
      const { data, error } = await api.POST("/api/v1/plans/{id}/discard", {
        params: { path: { id: planId } },
      });
      if (error || !data) throw error ?? new Error("放弃计划失败");
      return data;
    },
    onSuccess: (updated) => {
      setActionError("");
      setConfirmDiscard(false);
      qc.setQueryData(["plan", planId], updated);
      void qc.invalidateQueries({ queryKey: ["plans"] });
    },
    onError: (err) => setActionError(extractErrorDetail(err)),
  });

  const plan = planQuery.data;

  return (
    <div className="flex h-full flex-1 flex-col overflow-hidden">
      <header className="flex shrink-0 flex-wrap items-center justify-between gap-3 border-b border-zinc-200 bg-white px-4 py-3 sm:px-6 sm:py-3.5 dark:border-zinc-800 dark:bg-zinc-950">
        <div className="flex min-w-0 items-center gap-3">
          <button
            type="button"
            onClick={() => onNavigate("/plans")}
            aria-label="返回待审计划列表"
            className="rounded-lg border border-zinc-200 p-1.5 text-zinc-600 transition hover:bg-zinc-50 dark:border-zinc-800 dark:text-zinc-300 dark:hover:bg-zinc-900"
          >
            <ArrowLeft className="h-4 w-4" />
          </button>
          <div className="min-w-0">
            <div className="flex flex-wrap items-center gap-2">
              <h1 className="truncate text-sm font-semibold tracking-tight text-zinc-950 dark:text-zinc-50">
                {plan?.title ?? `计划 ${planId}`}
              </h1>
              {plan && (
                <span
                  className={`inline-flex shrink-0 items-center whitespace-nowrap rounded border px-1.5 py-0.5 text-[10px] font-medium ${
                    plan.status === "pending"
                      ? "border-amber-300 bg-amber-50 text-amber-800 dark:border-amber-800 dark:bg-amber-950/50 dark:text-amber-200"
                      : plan.status === "applied"
                        ? "border-emerald-300 bg-emerald-50 text-emerald-700 dark:border-emerald-800 dark:bg-emerald-950/50 dark:text-emerald-300"
                        : "border-zinc-200 bg-zinc-100 text-zinc-500 dark:border-zinc-700 dark:bg-zinc-800 dark:text-zinc-400"
                  }`}
                >
                  {plan.status === "pending" ? "待审" : plan.status === "applied" ? "已应用" : "已放弃"}
                </span>
              )}
            </div>
            {plan && (
              <div className="mt-0.5 flex flex-wrap items-center gap-x-3 font-mono text-[11px] tabular-nums text-zinc-400">
                <span>{plan.id}</span>
                <span>提交者：{plan.actor}</span>
                <span>
                  基线 v{plan.base_version} / 当前 v{plan.current_structure_version}
                </span>
                <span>模式：{plan.diff.item_mode}</span>
                <span>创建于 {formatDateTime(plan.created_at)}</span>
              </div>
            )}
          </div>
        </div>

        {(appliedSnapshotId || plan?.snapshot_id) && (
          <button
            type="button"
            onClick={() =>
              onNavigate(`/snapshots/${encodeURIComponent(appliedSnapshotId ?? plan!.snapshot_id!)}`)
            }
            className="inline-flex items-center gap-1.5 rounded-lg border border-zinc-200 bg-white px-3 py-1.5 text-xs font-medium text-zinc-700 transition hover:bg-zinc-50 dark:border-zinc-800 dark:bg-zinc-900 dark:text-zinc-200 dark:hover:bg-zinc-800"
          >
            <History className="h-3.5 w-3.5" />
            查看应用前结构快照
          </button>
        )}
      </header>

      <div className="flex-1 overflow-y-auto px-4 py-4 sm:px-6 sm:py-5">
        <div className="mx-auto max-w-5xl space-y-5">
          {planQuery.isPending && (
            <div className="py-16 text-center text-xs text-zinc-400">正在加载变更计划详情…</div>
          )}

          {planQuery.isError && (
            <div className="rounded-xl border border-red-200 bg-red-50/70 p-4 text-xs text-red-700 dark:border-red-900 dark:bg-red-950/40 dark:text-red-300">
              {extractErrorDetail(planQuery.error, "无法加载计划详情")}
            </div>
          )}

          {plan && (
            <>
              {plan.diff.intent && (
                <div className="rounded-xl border border-zinc-200 bg-white px-4 py-3 text-xs dark:border-zinc-800 dark:bg-zinc-900">
                  <span className="font-medium text-zinc-500 dark:text-zinc-400">重构意图：</span>
                  <span className="text-zinc-900 dark:text-zinc-100">{plan.diff.intent}</span>
                </div>
              )}

              {plan.status === "pending" && plan.is_stale && (
                <div className="flex items-start gap-2.5 rounded-xl border border-red-300 bg-red-50/70 p-4 text-xs text-red-800 dark:border-red-900 dark:bg-red-950/40 dark:text-red-200">
                  <AlertTriangle className="mt-0.5 h-4 w-4 shrink-0" />
                  <div>
                    <p className="font-medium">
                      该计划基线版本（v{plan.base_version}）已落后于当前库结构版本（v
                      {plan.current_structure_version}）。
                    </p>
                    <p className="mt-0.5 opacity-80">
                      为防止盲目覆盖期间产生的手工改动，系统已锁定应用；请重新导出最新{" "}
                      <code className="font-mono">structure.yaml</code> 并生成新计划。
                    </p>
                  </div>
                </div>
              )}

              {appliedSnapshotId && (
                <div className="flex items-center justify-between gap-3 rounded-xl border border-emerald-300 bg-emerald-50/70 px-4 py-3 text-xs text-emerald-900 dark:border-emerald-800 dark:bg-emerald-950/40 dark:text-emerald-200">
                  <span className="flex items-center gap-2 font-medium">
                    <CheckCircle2 className="h-4 w-4 shrink-0" />
                    变更计划已原子应用！执行前快照 <code className="font-mono">{appliedSnapshotId}</code>{" "}
                    已自动留存，随时可一键回滚。
                  </span>
                </div>
              )}

              {actionError && (
                <p role="alert" className="rounded-lg border border-red-200 bg-red-50 px-3 py-2 text-xs text-red-700 dark:border-red-900 dark:bg-red-950/40 dark:text-red-300">
                  {actionError}
                </p>
              )}

              <PlanDiffBody diff={plan.diff} />

              <div className="rounded-xl border border-zinc-200 bg-white dark:border-zinc-800 dark:bg-zinc-900">
                <button
                  type="button"
                  onClick={() => setYamlOpen((v) => !v)}
                  className="flex w-full items-center justify-between px-4 py-3 text-xs font-medium text-zinc-700 dark:text-zinc-300"
                >
                  <span>查看原始 structure.yaml</span>
                  {yamlOpen ? <ChevronDown className="h-4 w-4" /> : <ChevronRight className="h-4 w-4" />}
                </button>
                {yamlOpen && (
                  <pre className="max-h-96 overflow-auto border-t border-zinc-100 bg-zinc-50 p-4 font-mono text-[11px] leading-relaxed text-zinc-700 dark:border-zinc-800 dark:bg-zinc-950 dark:text-zinc-300">
                    {plan.plan_yaml}
                  </pre>
                )}
              </div>
            </>
          )}
        </div>
      </div>

      {plan && plan.status === "pending" && (
        <footer className="shrink-0 border-t border-zinc-200 bg-white px-6 py-3 dark:border-zinc-800 dark:bg-zinc-950">
          <div className="mx-auto flex max-w-5xl flex-wrap items-center justify-between gap-3">
            <div className="flex items-center gap-2 text-xs text-zinc-500 dark:text-zinc-400">
              <ShieldCheck className="h-4 w-4 shrink-0 text-emerald-600 dark:text-emerald-400" />
              <span>确认执行前将自动保存完整结构快照；绝不修改个人笔记或删除条目。</span>
            </div>

            <div className="flex items-center gap-2">
              {confirmDiscard ? (
                <>
                  <span className="text-xs text-zinc-500">确认放弃该计划？</span>
                  <button
                    type="button"
                    onClick={() => setConfirmDiscard(false)}
                    className="rounded-lg border border-zinc-200 px-3 py-1.5 text-xs text-zinc-600 dark:border-zinc-700 dark:text-zinc-300"
                  >
                    取消
                  </button>
                  <button
                    type="button"
                    disabled={discardMutation.isPending}
                    onClick={() => discardMutation.mutate()}
                    className="rounded-lg bg-red-600 px-3 py-1.5 text-xs font-medium text-white hover:bg-red-700 disabled:opacity-50"
                  >
                    {discardMutation.isPending ? "处理中…" : "确认放弃"}
                  </button>
                </>
              ) : (
                <>
                  <button
                    type="button"
                    onClick={() => setConfirmDiscard(true)}
                    className="inline-flex items-center gap-1.5 rounded-lg border border-zinc-200 px-3.5 py-1.5 text-xs font-medium text-zinc-700 transition hover:bg-zinc-50 dark:border-zinc-800 dark:text-zinc-300 dark:hover:bg-zinc-900"
                  >
                    <XCircle className="h-3.5 w-3.5" />
                    放弃计划
                  </button>
                  <button
                    type="button"
                    disabled={plan.is_stale || applyMutation.isPending}
                    onClick={() => applyMutation.mutate()}
                    className="inline-flex items-center gap-1.5 rounded-lg bg-zinc-900 px-4 py-1.5 text-xs font-medium text-white transition hover:bg-zinc-800 disabled:opacity-40 dark:bg-zinc-100 dark:text-zinc-900 dark:hover:bg-zinc-200"
                  >
                    <CheckCircle2 className="h-3.5 w-3.5" />
                    {applyMutation.isPending ? "正在快照并应用…" : "确认执行计划"}
                  </button>
                </>
              )}
            </div>
          </div>
        </footer>
      )}
    </div>
  );
}
