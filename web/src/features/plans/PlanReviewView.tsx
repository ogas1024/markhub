import { useState } from "react";
import {
  AlertTriangle,
  CheckCircle2,
  ChevronDown,
  ChevronRight,
  History,
  Info,
  ShieldCheck,
  XCircle,
} from "lucide-react";
import { PlanDiffBody } from "../../components/DiffView";
import type { PendingPlanDTO } from "../../lib/types";
import { formatPlanWarning } from "./planMeta";

export function PlanReviewBody({
  plan,
  appliedSnapshotId,
  actionError,
  isDiscarding,
  onDiscardStale,
  onNavigate,
}: {
  plan: PendingPlanDTO;
  appliedSnapshotId: string | null;
  actionError: string;
  isDiscarding: boolean;
  onDiscardStale: () => void;
  onNavigate: (to: string) => void;
}) {
  const [yamlOpen, setYamlOpen] = useState(false);
  const warnings = plan.diff.warnings ?? [];
  const isApplied = plan.status === "applied";

  return (
    <>
      {plan.diff.intent && (
        <div className="rounded-xl border border-zinc-200 bg-white px-4 py-3 text-xs dark:border-zinc-800 dark:bg-zinc-900">
          <span className="font-medium text-zinc-500 dark:text-zinc-400">重构意图：</span>
          <span className="text-zinc-900 dark:text-zinc-100">{plan.diff.intent}</span>
        </div>
      )}

      {plan.status === "pending" && plan.is_stale && (
        <div
          role="alert"
          className="flex flex-wrap items-start justify-between gap-3 rounded-xl border border-red-300 bg-red-50/70 p-4 text-xs text-red-800 dark:border-red-900 dark:bg-red-950/40 dark:text-red-200"
        >
          <div className="flex min-w-0 flex-1 items-start gap-2.5">
            <AlertTriangle className="mt-0.5 h-4 w-4 shrink-0" />
            <div>
              <p className="font-medium">
                该计划已过期（基线 v{plan.base_version} ≠ 当前结构 v{plan.current_structure_version}）。
              </p>
              <p className="mt-0.5 opacity-80">
                为防止覆盖期间产生的手工改动，系统已锁定应用；请重新导出最新{" "}
                <code className="font-mono">structure.yaml</code> 并生成新计划，或直接放弃此过期草稿。
              </p>
            </div>
          </div>
          <button
            type="button"
            disabled={isDiscarding}
            onClick={onDiscardStale}
            className="inline-flex shrink-0 items-center gap-1.5 rounded-lg bg-red-600 px-3 py-1.5 text-xs font-medium text-white transition hover:bg-red-700 disabled:opacity-50"
          >
            <XCircle className="h-3.5 w-3.5" />
            {isDiscarding ? "正在放弃…" : "一键放弃过期计划"}
          </button>
        </div>
      )}

      {warnings.length > 0 && (
        <div
          role="status"
          className="rounded-xl border border-amber-300/90 bg-amber-50/70 p-4 text-xs text-amber-900 dark:border-amber-800/80 dark:bg-amber-950/35 dark:text-amber-200"
        >
          <div className="flex items-center gap-2 font-medium">
            <Info className="h-4 w-4 shrink-0 text-amber-600 dark:text-amber-400" />
            <span>
              {isApplied
                ? `执行期间已自动处理 ${warnings.length} 项库内变更`
                : `执行前实时变更提醒（${warnings.length}）`}
            </span>
          </div>
          <ul className="mt-2 list-disc space-y-1 pl-5 text-[11px] leading-relaxed opacity-90">
            {warnings.map((w, idx) => (
              <li key={`${w.code}-${w.item_id ?? idx}`}>{formatPlanWarning(w, isApplied)}</li>
            ))}
          </ul>
        </div>
      )}

      {appliedSnapshotId && (
        <div className="flex flex-wrap items-center justify-between gap-3 rounded-xl border border-emerald-300 bg-emerald-50/70 px-4 py-3 text-xs text-emerald-900 dark:border-emerald-800 dark:bg-emerald-950/40 dark:text-emerald-200">
          <span className="flex items-center gap-2 font-medium">
            <CheckCircle2 className="h-4 w-4 shrink-0" />
            变更计划已原子应用！执行前快照 <code className="font-mono">{appliedSnapshotId}</code>{" "}
            已自动留存，随时可一键回滚。
          </span>
          <button
            type="button"
            onClick={() => onNavigate(`/snapshots/${encodeURIComponent(appliedSnapshotId)}`)}
            className="inline-flex shrink-0 items-center gap-1.5 rounded-lg border border-emerald-300 bg-white/80 px-2.5 py-1 text-xs font-medium text-emerald-800 transition hover:bg-white dark:border-emerald-700 dark:bg-emerald-950/60 dark:text-emerald-200"
          >
            <History className="h-3.5 w-3.5" />
            查看快照
          </button>
        </div>
      )}

      {actionError && (
        <p
          role="alert"
          className="rounded-lg border border-red-200 bg-red-50 px-3 py-2 text-xs text-red-700 dark:border-red-900 dark:bg-red-950/40 dark:text-red-300"
        >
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
  );
}

export function PlanActionFooter({
  plan,
  isApplying,
  isDiscarding,
  onApply,
  onDiscard,
}: {
  plan: PendingPlanDTO;
  isApplying: boolean;
  isDiscarding: boolean;
  onApply: () => void;
  onDiscard: () => void;
}) {
  const [confirmDiscard, setConfirmDiscard] = useState(false);

  if (plan.status !== "pending") {
    return null;
  }

  return (
    <footer className="shrink-0 border-t border-zinc-200 bg-white px-6 py-3 dark:border-zinc-800 dark:bg-zinc-950">
      <div className="mx-auto flex max-w-5xl flex-wrap items-center justify-between gap-3">
        <div className="flex items-center gap-2 text-xs text-zinc-500 dark:text-zinc-400">
          <ShieldCheck className="h-4 w-4 shrink-0 text-emerald-600 dark:text-emerald-400" />
          <span>确认执行前将自动保存完整结构快照；绝不修改个人笔记或删除条目。</span>
        </div>

        <div className="flex items-center gap-2">
          {plan.is_stale ? (
            <>
              <button
                type="button"
                disabled={isDiscarding}
                onClick={onDiscard}
                className="inline-flex items-center gap-1.5 rounded-lg border border-red-200 bg-red-50 px-3.5 py-1.5 text-xs font-medium text-red-700 transition hover:bg-red-100 disabled:opacity-50 dark:border-red-900 dark:bg-red-950/50 dark:text-red-300"
              >
                <XCircle className="h-3.5 w-3.5" />
                {isDiscarding ? "处理中…" : "放弃过期计划"}
              </button>
              <button
                type="button"
                disabled
                className="inline-flex items-center gap-1.5 rounded-lg bg-zinc-900 px-4 py-1.5 text-xs font-medium text-white opacity-40 dark:bg-zinc-100 dark:text-zinc-900"
              >
                <CheckCircle2 className="h-3.5 w-3.5" />
                确认执行计划
              </button>
            </>
          ) : confirmDiscard ? (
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
                disabled={isDiscarding}
                onClick={() => {
                  setConfirmDiscard(false);
                  onDiscard();
                }}
                className="rounded-lg bg-red-600 px-3 py-1.5 text-xs font-medium text-white hover:bg-red-700 disabled:opacity-50"
              >
                {isDiscarding ? "处理中…" : "确认放弃"}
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
                disabled={isApplying}
                onClick={onApply}
                className="inline-flex items-center gap-1.5 rounded-lg bg-zinc-900 px-4 py-1.5 text-xs font-medium text-white transition hover:bg-zinc-800 disabled:opacity-40 dark:bg-zinc-100 dark:text-zinc-900 dark:hover:bg-zinc-200"
              >
                <CheckCircle2 className="h-3.5 w-3.5" />
                {isApplying ? "正在快照并应用…" : "确认执行计划"}
              </button>
            </>
          )}
        </div>
      </div>
    </footer>
  );
}
