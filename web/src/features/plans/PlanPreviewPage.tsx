import { useEffect, useRef, useState } from "react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { ArrowLeft, History } from "lucide-react";
import { api, extractErrorDetail } from "../../api/client";
import { formatDateTime } from "../../lib/format";
import type { PendingPlanSummaryDTO } from "../../lib/types";
import { PLAN_STATUS_BADGE } from "./planMeta";
import { PlanActionFooter, PlanReviewBody } from "./PlanReviewView";

export function PlanPreviewPage({
  planId,
  onNavigate,
}: {
  planId: string;
  onNavigate: (to: string) => void;
}) {
  const qc = useQueryClient();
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
      qc.setQueryData(["plan", planId], updated);
      void qc.invalidateQueries({ queryKey: ["plans"] });
    },
    onError: (err) => setActionError(extractErrorDetail(err)),
  });

  const plan = planQuery.data;
  const statusBadge = plan
    ? plan.status === "pending" && plan.is_stale
      ? PLAN_STATUS_BADGE.stale
      : PLAN_STATUS_BADGE[plan.status]
    : null;

  return (
    <div className="flex h-full flex-1 flex-col overflow-hidden">
      <header className="flex shrink-0 flex-wrap items-center justify-between gap-3 border-b border-zinc-200 bg-white px-4 py-3 sm:px-6 sm:py-3.5 dark:border-zinc-800 dark:bg-zinc-950">
        <div className="flex min-w-0 items-center gap-3">
          <button
            type="button"
            onClick={() => onNavigate("/plans")}
            aria-label="返回待审计划"
            className="rounded-lg border border-zinc-200 p-1.5 text-zinc-600 transition hover:bg-zinc-50 dark:border-zinc-800 dark:text-zinc-300 dark:hover:bg-zinc-900"
          >
            <ArrowLeft className="h-4 w-4" />
          </button>
          <div className="min-w-0">
            <div className="flex flex-wrap items-center gap-2">
              <h1 className="truncate text-sm font-semibold tracking-tight text-zinc-950 dark:text-zinc-50">
                {plan?.title ?? `计划 ${planId}`}
              </h1>
              {statusBadge && (
                <span
                  className={`inline-flex shrink-0 items-center whitespace-nowrap rounded border px-1.5 py-0.5 text-[10px] font-medium ${statusBadge.cls}`}
                >
                  {statusBadge.label}
                </span>
              )}
            </div>
            {plan && (
              <div className="mt-0.5 flex flex-wrap items-center gap-x-3 font-mono text-[11px] tabular-nums text-zinc-400">
                <span>{plan.id}</span>
                <span>提交者：{plan.actor}</span>
                <span>基线 v{plan.base_version}</span>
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
            <PlanReviewBody
              plan={plan}
              appliedSnapshotId={appliedSnapshotId}
              actionError={actionError}
              isDiscarding={discardMutation.isPending}
              onDiscardStale={() => discardMutation.mutate()}
              onNavigate={onNavigate}
            />
          )}
        </div>
      </div>

      {plan && (
        <PlanActionFooter
          plan={plan}
          isApplying={applyMutation.isPending}
          isDiscarding={discardMutation.isPending}
          onApply={() => applyMutation.mutate()}
          onDiscard={() => discardMutation.mutate()}
        />
      )}
    </div>
  );
}
