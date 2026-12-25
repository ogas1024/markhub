import { useEffect, useRef, useState, type FormEvent } from "react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import {
  ChevronDown,
  ChevronRight,
  Download,
  FileCode2,
  GitPullRequest,
  History,
} from "lucide-react";
import { api, downloadAuthenticatedFile, extractErrorDetail } from "../../api/client";
import { formatDateTime } from "../../lib/format";
import type { PendingPlanSummaryDTO } from "../../lib/types";
import { PLAN_STATUS_BADGE } from "./planMeta";
import { PlanActionFooter, PlanReviewBody } from "./PlanReviewView";

export function PlansListPage({ onNavigate }: { onNavigate: (to: string) => void }) {
  const qc = useQueryClient();
  const [showSubmit, setShowSubmit] = useState(false);
  const [historyOpen, setHistoryOpen] = useState(false);
  const [planTitle, setPlanTitle] = useState("");
  const [yamlText, setYamlText] = useState("");
  const [submitError, setSubmitError] = useState("");
  const [actionError, setActionError] = useState("");
  const [justAppliedPlanId, setJustAppliedPlanId] = useState<string | null>(null);
  const [appliedSnapshotId, setAppliedSnapshotId] = useState<string | null>(null);
  const lastSyncedVersionRef = useRef<number | null>(null);
  const lastSyncedPendingSigRef = useRef<string | null>(null);

  const plansQuery = useQuery({
    queryKey: ["plans", ""],
    queryFn: async () => {
      const { data, error } = await api.GET("/api/v1/plans", {
        params: {
          query: {
            limit: 50,
          },
        },
      });
      if (error || !data) throw error ?? new Error("加载变更计划失败");
      return data;
    },
  });

  const plans = plansQuery.data?.plans ?? [];
  const currentVersion = plansQuery.data?.current_structure_version ?? 0;

  const activePendingSummary =
    plans.find((p) => p.status === "pending" && !p.is_stale) ??
    plans.find((p) => p.status === "pending") ??
    null;
  const historyPlans = plans.filter((p) => p.status !== "pending");
  const reviewPlanId = activePendingSummary?.id ?? justAppliedPlanId;

  const activePlanQuery = useQuery({
    queryKey: ["plan", reviewPlanId],
    enabled: Boolean(reviewPlanId),
    queryFn: async () => {
      const { data, error } = await api.GET("/api/v1/plans/{id}", {
        params: { path: { id: reviewPlanId! } },
      });
      if (error || !data) throw error ?? new Error("加载待审计划详情失败");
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
  }, [plansQuery.data, qc]);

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
      setSubmitError("");
      setActionError("");
      setJustAppliedPlanId(null);
      setAppliedSnapshotId(null);
      qc.setQueryData(["plan", created.id], created);
      void qc.invalidateQueries({ queryKey: ["plans"] });
    },
    onError: (err) => setSubmitError(extractErrorDetail(err)),
  });

  const applyMutation = useMutation({
    mutationFn: async (planId: string) => {
      const { data, error } = await api.POST("/api/v1/plans/{id}/apply", {
        params: { path: { id: planId } },
      });
      if (error || !data) throw error ?? new Error("应用计划失败");
      return data;
    },
    onSuccess: (res) => {
      setActionError("");
      setJustAppliedPlanId(res.plan.id);
      setAppliedSnapshotId(res.snapshot.id);
      qc.setQueryData(["plan", res.plan.id], res.plan);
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
    mutationFn: async (planId: string) => {
      const { data, error } = await api.POST("/api/v1/plans/{id}/discard", {
        params: { path: { id: planId } },
      });
      if (error || !data) throw error ?? new Error("放弃计划失败");
      return data;
    },
    onSuccess: (updated) => {
      setActionError("");
      setJustAppliedPlanId(null);
      setAppliedSnapshotId(null);
      qc.setQueryData(["plan", updated.id], updated);
      void qc.invalidateQueries({ queryKey: ["plans"] });
    },
    onError: (err) => setActionError(extractErrorDetail(err)),
  });

  const handleCreate = (e: FormEvent) => {
    e.preventDefault();
    if (!yamlText.trim()) return;
    setSubmitError("");
    createPlanMutation.mutate();
  };

  const handleDownloadStructure = async () => {
    try {
      await downloadAuthenticatedFile("/api/v1/export/structure", "structure.yaml");
    } catch (err) {
      setSubmitError(extractErrorDetail(err));
    }
  };

  const activePlan = activePlanQuery.data;
  const headerPlanTitle = activePlan?.title ?? activePendingSummary?.title;
  const headerStatusKey = activePlan
    ? activePlan.status === "pending" && activePlan.is_stale
      ? "stale"
      : activePlan.status
    : activePendingSummary
      ? activePendingSummary.is_stale
        ? "stale"
        : activePendingSummary.status
      : null;
  const headerBadge = headerStatusKey ? PLAN_STATUS_BADGE[headerStatusKey] : null;

  return (
    <div className="flex h-full flex-1 flex-col overflow-hidden">
      <header className="flex shrink-0 flex-wrap items-center justify-between gap-3 border-b border-zinc-200 bg-white px-4 py-3 sm:px-6 sm:py-3.5 dark:border-zinc-800 dark:bg-zinc-950">
        <div className="min-w-0">
          {reviewPlanId && headerPlanTitle ? (
            <>
              <div className="flex flex-wrap items-center gap-2">
                <GitPullRequest className="h-4 w-4 shrink-0 text-zinc-500" />
                <h1 className="truncate text-sm font-semibold tracking-tight text-zinc-950 dark:text-zinc-50">
                  {headerPlanTitle}
                </h1>
                {headerBadge && (
                  <span
                    className={`inline-flex shrink-0 items-center whitespace-nowrap rounded border px-1.5 py-0.5 text-[10px] font-medium ${headerBadge.cls}`}
                  >
                    {headerBadge.label}
                  </span>
                )}
              </div>
              {activePlan && (
                <div className="mt-0.5 flex flex-wrap items-center gap-x-3 font-mono text-[11px] tabular-nums text-zinc-400">
                  <span>{activePlan.id}</span>
                  <span>提交者：{activePlan.actor}</span>
                  <span>基线 v{activePlan.base_version}</span>
                  <span>模式：{activePlan.diff.item_mode}</span>
                  <span>创建于 {formatDateTime(activePlan.created_at)}</span>
                </div>
              )}
            </>
          ) : (
            <>
              <div className="flex items-center gap-2">
                <GitPullRequest className="h-4 w-4 text-zinc-500" />
                <h1 className="text-sm font-semibold tracking-tight text-zinc-950 dark:text-zinc-50">
                  待审变更计划
                </h1>
              </div>
              <p className="mt-0.5 text-xs text-zinc-500 dark:text-zinc-400">
                单活跃草稿模式：外部 Agent 或手动提交新方案时会自动替换未应用的旧草稿；应用前自动保存完整结构快照。
              </p>
            </>
          )}
        </div>

        <div className="flex items-center gap-2">
          {justAppliedPlanId && !activePendingSummary && (
            <button
              type="button"
              onClick={() => {
                setJustAppliedPlanId(null);
                setAppliedSnapshotId(null);
              }}
              className="rounded-lg border border-zinc-200 bg-white px-3 py-1.5 text-xs font-medium text-zinc-700 transition hover:bg-zinc-50 dark:border-zinc-800 dark:bg-zinc-900 dark:text-zinc-200 dark:hover:bg-zinc-800"
            >
              完成审阅
            </button>
          )}
          <button
            type="button"
            onClick={() => void handleDownloadStructure()}
            className="inline-flex items-center gap-1.5 rounded-lg border border-zinc-200 bg-white px-3 py-1.5 text-xs font-medium text-zinc-700 transition hover:bg-zinc-50 dark:border-zinc-800 dark:bg-zinc-900 dark:text-zinc-200 dark:hover:bg-zinc-800"
          >
            <Download className="h-3.5 w-3.5" />
            导出 structure.yaml
          </button>
          <button
            type="button"
            onClick={() => setShowSubmit((v) => !v)}
            className="inline-flex items-center gap-1.5 rounded-lg bg-zinc-900 px-3 py-1.5 text-xs font-medium text-white transition hover:bg-zinc-800 dark:bg-zinc-100 dark:text-zinc-900 dark:hover:bg-zinc-200"
          >
            <FileCode2 className="h-3.5 w-3.5" />
            {showSubmit ? "收起 YAML 提交" : activePendingSummary ? "提交新 YAML" : "提交 structure.yaml"}
          </button>
        </div>
      </header>

      <div className="flex-1 overflow-y-auto px-4 py-4 sm:px-6 sm:py-5">
        <div className="mx-auto max-w-5xl space-y-5">
          {showSubmit && (
            <form
              onSubmit={handleCreate}
              className="space-y-3 rounded-xl border border-zinc-200 bg-white p-4 dark:border-zinc-800 dark:bg-zinc-900"
            >
              <div className="flex flex-wrap items-center justify-between gap-2">
                <h2 className="text-xs font-semibold text-zinc-900 dark:text-zinc-100">
                  提交目标 structure.yaml（Dry-run 校验）
                </h2>
                <span className="font-mono text-[11px] text-zinc-400">
                  需匹配 base_version: {currentVersion}
                </span>
              </div>
              {activePendingSummary && (
                <p className="text-[11px] text-zinc-500 dark:text-zinc-400">
                  当前存在未应用的待审草稿，提交新方案通过校验后将自动替换旧草稿。
                </p>
              )}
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
              {submitError && (
                <p role="alert" className="text-xs text-red-600 dark:text-red-400">
                  {submitError}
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

          {plansQuery.isPending ? (
            <div className="py-16 text-center text-xs text-zinc-400">正在加载待审计划…</div>
          ) : plansQuery.isError ? (
            <div className="rounded-xl border border-red-200 bg-red-50/70 p-4 text-xs text-red-700 dark:border-red-900 dark:bg-red-950/40 dark:text-red-300">
              {extractErrorDetail(plansQuery.error, "加载待审计划失败")}
            </div>
          ) : reviewPlanId ? (
            activePlanQuery.isPending ? (
              <div className="py-16 text-center text-xs text-zinc-400">正在加载变更计划详情…</div>
            ) : activePlanQuery.isError ? (
              <div className="rounded-xl border border-red-200 bg-red-50/70 p-4 text-xs text-red-700 dark:border-red-900 dark:bg-red-950/40 dark:text-red-300">
                {extractErrorDetail(activePlanQuery.error, "无法加载计划详情")}
              </div>
            ) : activePlan ? (
              <PlanReviewBody
                plan={activePlan}
                appliedSnapshotId={appliedSnapshotId}
                actionError={actionError}
                isDiscarding={discardMutation.isPending}
                onDiscardStale={() => discardMutation.mutate(activePlan.id)}
                onNavigate={onNavigate}
              />
            ) : null
          ) : (
            <div className="rounded-xl border border-zinc-200 bg-white px-6 py-14 text-center dark:border-zinc-800 dark:bg-zinc-900">
              <p className="text-sm font-medium text-zinc-800 dark:text-zinc-200">
                当前无待审变更计划
              </p>
              <p className="mx-auto mt-1.5 max-w-xl text-xs leading-relaxed text-zinc-500 dark:text-zinc-400">
                在终端运行 <code className="font-mono">markhub plan apply structure.yaml</code> 或经 MCP 调用{" "}
                <code className="font-mono">propose_structure_plan</code> 后，方案会直接在此进入审阅。
                已应用的结构差异与一键回滚随时可在「结构快照」查看。
              </p>
              <div className="mt-5 flex flex-wrap items-center justify-center gap-2">
                <button
                  type="button"
                  onClick={() => void handleDownloadStructure()}
                  className="inline-flex items-center gap-1.5 rounded-lg border border-zinc-200 bg-white px-3 py-1.5 text-xs font-medium text-zinc-700 transition hover:bg-zinc-50 dark:border-zinc-800 dark:bg-zinc-950 dark:text-zinc-200 dark:hover:bg-zinc-800"
                >
                  <Download className="h-3.5 w-3.5" />
                  导出当前 structure.yaml
                </button>
                <button
                  type="button"
                  onClick={() => setShowSubmit(true)}
                  className="inline-flex items-center gap-1.5 rounded-lg bg-zinc-900 px-3 py-1.5 text-xs font-medium text-white transition hover:bg-zinc-800 dark:bg-zinc-100 dark:text-zinc-900 dark:hover:bg-zinc-200"
                >
                  <FileCode2 className="h-3.5 w-3.5" />
                  手动提交 YAML
                </button>
                <button
                  type="button"
                  onClick={() => onNavigate("/snapshots")}
                  className="inline-flex items-center gap-1.5 rounded-lg border border-zinc-200 px-3 py-1.5 text-xs font-medium text-zinc-600 transition hover:bg-zinc-50 dark:border-zinc-800 dark:text-zinc-300 dark:hover:bg-zinc-800"
                >
                  <History className="h-3.5 w-3.5" />
                  查看结构快照
                </button>
              </div>
            </div>
          )}

          {historyPlans.length > 0 && (
            <section className="rounded-xl border border-zinc-200 bg-white dark:border-zinc-800 dark:bg-zinc-900">
              <button
                type="button"
                aria-expanded={historyOpen}
                onClick={() => setHistoryOpen((v) => !v)}
                className="flex w-full items-center justify-between gap-2 px-4 py-3 text-left text-xs font-medium text-zinc-700 transition hover:bg-zinc-50 dark:text-zinc-300 dark:hover:bg-zinc-800/40"
              >
                <span className="flex items-center gap-2">
                  <span>历史计划记录（{historyPlans.length}）</span>
                  <span className="font-normal text-[11px] text-zinc-400">
                    完整结构差异与一键回滚请前往「结构快照」
                  </span>
                </span>
                {historyOpen ? (
                  <ChevronDown className="h-4 w-4 shrink-0 text-zinc-400" />
                ) : (
                  <ChevronRight className="h-4 w-4 shrink-0 text-zinc-400" />
                )}
              </button>

              {historyOpen && (
                <div className="divide-y divide-zinc-100 border-t border-zinc-100 dark:divide-zinc-800 dark:border-zinc-800">
                  {historyPlans.map((p) => {
                    const badge = PLAN_STATUS_BADGE[p.status];
                    return (
                      <button
                        key={p.id}
                        type="button"
                        onClick={() => onNavigate(`/plans/${encodeURIComponent(p.id)}`)}
                        className="flex w-full items-center justify-between gap-4 px-4 py-3 text-left transition hover:bg-zinc-50 dark:hover:bg-zinc-800/40"
                      >
                        <div className="min-w-0 flex-1">
                          <div className="flex flex-wrap items-center gap-2">
                            <span
                              className={`inline-flex shrink-0 items-center whitespace-nowrap rounded border px-1.5 py-0.5 text-[10px] font-medium ${badge.cls}`}
                            >
                              {badge.label}
                            </span>
                            <span className="truncate text-xs font-medium text-zinc-900 dark:text-zinc-100">
                              {p.title}
                            </span>
                          </div>
                          <div className="mt-1 flex flex-wrap items-center gap-x-3 gap-y-0.5 font-mono text-[11px] tabular-nums text-zinc-500 dark:text-zinc-400">
                            <span>{p.id}</span>
                            <span>提交者: {p.actor}</span>
                            <span>
                              文件夹 +{p.summary.folders_created}/~{p.summary.folders_updated}/-
                              {p.summary.folders_deleted}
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
            </section>
          )}
        </div>
      </div>

      {activePlan && (
        <PlanActionFooter
          plan={activePlan}
          isApplying={applyMutation.isPending}
          isDiscarding={discardMutation.isPending}
          onApply={() => applyMutation.mutate(activePlan.id)}
          onDiscard={() => discardMutation.mutate(activePlan.id)}
        />
      )}
    </div>
  );
}
