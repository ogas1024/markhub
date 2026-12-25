import { useState, type FormEvent } from "react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import {
  Camera,
  CheckCircle2,
  ChevronDown,
  ChevronRight,
  History,
  RotateCcw,
  ShieldCheck,
} from "lucide-react";
import { api, extractErrorDetail } from "../../api/client";
import { PlanDiffBody } from "../../components/DiffView";
import { MarkdownView } from "../../components/MarkdownView";
import { formatDateTime } from "../../lib/format";
import type { RestoreSnapshotOutput, SnapshotSummaryDTO } from "../../lib/types";

const TRIGGER_LABELS: Record<SnapshotSummaryDTO["trigger"], string> = {
  plan_apply: "计划应用前",
  manual: "手动快照",
  pre_rollback: "回滚前自动备份",
};

export function SnapshotsPage({
  initialSnapshotId,
  onNavigate,
}: {
  initialSnapshotId?: string;
  onNavigate: (to: string) => void;
}) {
  const qc = useQueryClient();
  const [manualLabel, setManualLabel] = useState("");
  const [showCreate, setShowCreate] = useState(false);
  const [restoreGuide, setRestoreGuide] = useState(false);
  const [preRollbackLabel, setPreRollbackLabel] = useState("");
  const [confirmRestore, setConfirmRestore] = useState(false);
  const [guideOpen, setGuideOpen] = useState(false);
  const [restoreResult, setRestoreResult] = useState<RestoreSnapshotOutput | null>(null);
  const [errorMsg, setErrorMsg] = useState("");

  const listQuery = useQuery({
    queryKey: ["snapshots"],
    queryFn: async () => {
      const { data, error } = await api.GET("/api/v1/snapshots", {
        params: { query: { limit: 100 } },
      });
      if (error || !data) throw error ?? new Error("加载结构快照失败");
      return data;
    },
  });

  const snapshots = listQuery.data?.snapshots ?? [];
  const activeSnapshotId = initialSnapshotId ?? snapshots[0]?.id;

  const diffQuery = useQuery({
    queryKey: ["snapshot-diff", activeSnapshotId],
    enabled: Boolean(activeSnapshotId),
    queryFn: async () => {
      const { data, error } = await api.GET("/api/v1/snapshots/{id}/diff", {
        params: { path: { id: activeSnapshotId! } },
      });
      if (error || !data) throw error ?? new Error("加载快照差异失败");
      return data;
    },
  });

  const createMutation = useMutation({
    mutationFn: async () => {
      const { data, error } = await api.POST("/api/v1/snapshots", {
        body: manualLabel.trim() ? { label: manualLabel.trim() } : {},
      });
      if (error || !data) throw error ?? new Error("创建快照失败");
      return data;
    },
    onSuccess: (snap) => {
      setManualLabel("");
      setShowCreate(false);
      setErrorMsg("");
      onNavigate(`/snapshots/${encodeURIComponent(snap.id)}`);
      void qc.invalidateQueries({ queryKey: ["snapshots"] });
    },
    onError: (err) => setErrorMsg(extractErrorDetail(err)),
  });

  const restoreMutation = useMutation({
    mutationFn: async (id: string) => {
      const { data, error } = await api.POST("/api/v1/snapshots/{id}/restore", {
        params: { path: { id } },
        body: {
          restore_guide: restoreGuide,
          ...(preRollbackLabel.trim() ? { label: preRollbackLabel.trim() } : {}),
        },
      });
      if (error || !data) throw error ?? new Error("恢复快照失败");
      return data;
    },
    onSuccess: (res) => {
      setConfirmRestore(false);
      setRestoreResult(res);
      setErrorMsg("");
      void qc.invalidateQueries({ queryKey: ["snapshots"] });
      void qc.invalidateQueries({ queryKey: ["snapshot-diff"] });
      void qc.invalidateQueries({ queryKey: ["folders"] });
      void qc.invalidateQueries({ queryKey: ["tags"] });
      void qc.invalidateQueries({ queryKey: ["items"] });
      void qc.invalidateQueries({ queryKey: ["smartlists"] });
      void qc.invalidateQueries({ queryKey: ["smartlist-items"] });
      void qc.invalidateQueries({ queryKey: ["guide"] });
    },
    onError: (err) => setErrorMsg(extractErrorDetail(err)),
  });

  const handleCreateManual = (e: FormEvent) => {
    e.preventDefault();
    createMutation.mutate();
  };

  return (
    <div className="flex h-full flex-1 flex-col overflow-hidden">
      <header className="flex shrink-0 flex-wrap items-center justify-between gap-3 border-b border-zinc-200 bg-white px-4 py-3 sm:px-6 sm:py-3.5 dark:border-zinc-800 dark:bg-zinc-950">
        <div>
          <div className="flex items-center gap-2">
            <History className="h-4 w-4 text-zinc-500" />
            <h1 className="text-sm font-semibold tracking-tight text-zinc-950 dark:text-zinc-50">
              结构快照与一键回滚（Structure Snapshots）
            </h1>
          </div>
          <p className="mt-0.5 text-xs text-zinc-500 dark:text-zinc-400">
            每次结构重构前自动保存文件夹树、标签与条目归属快照；回滚绝不影响个人笔记或新增条目内容。
          </p>
        </div>

        <button
          type="button"
          onClick={() => setShowCreate((v) => !v)}
          className="inline-flex items-center gap-1.5 rounded-lg bg-zinc-900 px-3 py-1.5 text-xs font-medium text-white transition hover:bg-zinc-800 dark:bg-zinc-100 dark:text-zinc-900 dark:hover:bg-zinc-200"
        >
          <Camera className="h-3.5 w-3.5" />
          创建手动快照
        </button>
      </header>

      {showCreate && (
        <form
          onSubmit={handleCreateManual}
          className="flex shrink-0 flex-wrap items-center gap-2 border-b border-zinc-200 bg-zinc-50 px-4 py-3 sm:px-6 dark:border-zinc-800 dark:bg-zinc-900"
        >
          <input
            type="text"
            autoFocus
            value={manualLabel}
            onChange={(e) => setManualLabel(e.target.value)}
            placeholder="快照备注（例如：重构技术目录前备份）"
            className="w-full min-w-0 flex-1 rounded-lg border border-zinc-200 bg-white px-3 py-1.5 text-xs outline-none focus:border-zinc-500 sm:min-w-64 dark:border-zinc-800 dark:bg-zinc-950"
          />
          <button
            type="button"
            onClick={() => setShowCreate(false)}
            className="rounded-lg border border-zinc-200 px-3 py-1.5 text-xs text-zinc-600 dark:border-zinc-700 dark:text-zinc-300"
          >
            取消
          </button>
          <button
            type="submit"
            disabled={createMutation.isPending}
            className="rounded-lg bg-zinc-900 px-3.5 py-1.5 text-xs font-medium text-white disabled:opacity-50 dark:bg-zinc-100 dark:text-zinc-900"
          >
            {createMutation.isPending ? "保存中…" : "立即保存快照"}
          </button>
        </form>
      )}

      <div className="flex min-h-0 flex-1 flex-col overflow-hidden lg:flex-row">
        <div className="max-h-56 shrink-0 overflow-y-auto border-b border-zinc-200 bg-zinc-50/50 p-3 lg:max-h-none lg:w-80 lg:border-r lg:border-b-0 dark:border-zinc-800 dark:bg-zinc-950/60">
          {listQuery.isPending ? (
            <p className="py-12 text-center text-xs text-zinc-400">正在加载时间线…</p>
          ) : snapshots.length === 0 ? (
            <p className="px-3 py-12 text-center text-xs text-zinc-400">
              尚无历史结构快照。点击右上角可手动留存当前结构。
            </p>
          ) : (
            <div className="space-y-2">
              {snapshots.map((snap) => {
                const active = snap.id === activeSnapshotId;
                return (
                  <button
                    key={snap.id}
                    type="button"
                    onClick={() => {
                      setConfirmRestore(false);
                      setRestoreResult(null);
                      onNavigate(`/snapshots/${encodeURIComponent(snap.id)}`);
                    }}
                    className={`w-full rounded-xl border p-3 text-left transition ${
                      active
                        ? "border-zinc-900 bg-white shadow-xs dark:border-zinc-300 dark:bg-zinc-900"
                        : "border-zinc-200/80 bg-white/70 hover:border-zinc-300 dark:border-zinc-800 dark:bg-zinc-900/50 dark:hover:border-zinc-700"
                    }`}
                  >
                    <div className="flex items-center justify-between gap-2">
                      <span className="truncate text-xs font-medium text-zinc-900 dark:text-zinc-100">
                        {snap.label}
                      </span>
                      <span className="shrink-0 font-mono text-[10px] tabular-nums text-zinc-400">
                        v{snap.structure_version}
                      </span>
                    </div>
                    <div className="mt-1.5 flex items-center justify-between gap-2 text-[10px] text-zinc-500">
                      <span className="inline-flex shrink-0 items-center whitespace-nowrap rounded bg-zinc-100 px-1.5 py-0.5 dark:bg-zinc-800 dark:text-zinc-300">
                        {TRIGGER_LABELS[snap.trigger] ?? snap.trigger}
                      </span>
                      <span className="font-mono tabular-nums">{formatDateTime(snap.created_at)}</span>
                    </div>
                    <div className="mt-2 flex flex-wrap gap-x-2.5 font-mono text-[10px] tabular-nums text-zinc-400">
                      <span>{snap.stats.folder_count} 文件夹</span>
                      <span>{snap.stats.tag_count} 标签</span>
                      <span>{snap.stats.item_count} 条目</span>
                    </div>
                  </button>
                );
              })}
            </div>
          )}
        </div>

        <div className="flex-1 overflow-y-auto px-4 py-4 sm:px-6 sm:py-5">
          <div className="mx-auto max-w-4xl space-y-5">
            {errorMsg && (
              <p role="alert" className="rounded-lg border border-red-200 bg-red-50 px-3 py-2 text-xs text-red-700 dark:border-red-900 dark:bg-red-950/40 dark:text-red-300">
                {errorMsg}
              </p>
            )}

            {restoreResult && (
              <div className="rounded-xl border border-emerald-300 bg-emerald-50/70 p-4 text-xs text-emerald-900 dark:border-emerald-800 dark:bg-emerald-950/40 dark:text-emerald-200">
                <div className="flex items-center gap-2 font-medium">
                  <CheckCircle2 className="h-4 w-4 shrink-0" />
                  <span>
                    已恢复至快照「{restoreResult.restored_snapshot.label}」（新结构版本 v
                    {restoreResult.structure_version}）
                  </span>
                </div>
                <p className="mt-1 opacity-85">
                  已自动保存回滚前快照 <code className="font-mono">{restoreResult.pre_rollback_snapshot.id}</code>；
                  保留了 {restoreResult.items_preserved_count} 条新增条目，所有个人笔记均完整保留。
                </p>
              </div>
            )}

            {!activeSnapshotId ? (
              <div className="py-16 text-center text-xs text-zinc-400">请在左侧选择一条快照查看差异</div>
            ) : diffQuery.isPending ? (
              <div className="py-16 text-center text-xs text-zinc-400">正在计算与当前结构的差异…</div>
            ) : diffQuery.isError ? (
              <div className="rounded-xl border border-red-200 bg-red-50/70 p-4 text-xs text-red-700 dark:border-red-900 dark:bg-red-950/40 dark:text-red-300">
                {extractErrorDetail(diffQuery.error, "加载差异失败")}
              </div>
            ) : diffQuery.data ? (
              <>
                <div className="rounded-xl border border-zinc-200 bg-white p-4 dark:border-zinc-800 dark:bg-zinc-900">
                  <div className="flex flex-wrap items-start justify-between gap-3">
                    <div>
                      <div className="flex items-center gap-2">
                        <h2 className="text-sm font-semibold text-zinc-900 dark:text-zinc-100">
                          {diffQuery.data.snapshot.label}
                        </h2>
                        <span className="rounded bg-zinc-100 px-1.5 py-0.5 font-mono text-[10px] text-zinc-600 dark:bg-zinc-800 dark:text-zinc-300">
                          v{diffQuery.data.snapshot.structure_version} → 当前 v
                          {diffQuery.data.current_structure_version}
                        </span>
                      </div>
                      <p className="mt-1 font-mono text-[11px] tabular-nums text-zinc-400">
                        {diffQuery.data.snapshot.id} · {formatDateTime(diffQuery.data.snapshot.created_at)}
                        {diffQuery.data.items_added_since_count > 0 &&
                          ` · 快照后新增 ${diffQuery.data.items_added_since_count} 条（恢复时保留）`}
                        {diffQuery.data.guide_changed && " · Guide 规则有差异"}
                      </p>
                    </div>

                    {!confirmRestore ? (
                      <button
                        type="button"
                        onClick={() => setConfirmRestore(true)}
                        className="inline-flex items-center gap-1.5 rounded-lg bg-zinc-900 px-3.5 py-1.5 text-xs font-medium text-white transition hover:bg-zinc-800 dark:bg-zinc-100 dark:text-zinc-900 dark:hover:bg-zinc-200"
                      >
                        <RotateCcw className="h-3.5 w-3.5" />
                        一键恢复此快照
                      </button>
                    ) : null}
                  </div>

                  {confirmRestore && (
                    <div className="mt-4 space-y-3 rounded-lg border border-zinc-200 bg-zinc-50 p-3.5 text-xs dark:border-zinc-800 dark:bg-zinc-950">
                      <div className="flex items-center gap-2 text-zinc-700 dark:text-zinc-300">
                        <ShieldCheck className="h-4 w-4 shrink-0 text-emerald-600 dark:text-emerald-400" />
                        <span>
                          恢复前会自动打一次 <code className="font-mono">pre_rollback</code>{" "}
                          快照，绝不修改任何条目的个人 Note 与元数据。
                        </span>
                      </div>
                      <div className="flex flex-wrap items-center gap-3">
                        <label className="flex items-center gap-1.5 text-zinc-600 dark:text-zinc-400">
                          <input
                            type="checkbox"
                            checked={restoreGuide}
                            onChange={(e) => setRestoreGuide(e.target.checked)}
                          />
                          同时恢复快照存档的 Guide 整理规则
                        </label>
                        <input
                          type="text"
                          value={preRollbackLabel}
                          onChange={(e) => setPreRollbackLabel(e.target.value)}
                          placeholder="回滚前自动快照备注（可选）"
                          className="min-w-52 flex-1 rounded-md border border-zinc-200 bg-white px-2.5 py-1 text-xs outline-none dark:border-zinc-800 dark:bg-zinc-900"
                        />
                      </div>
                      <div className="flex justify-end gap-2">
                        <button
                          type="button"
                          onClick={() => setConfirmRestore(false)}
                          className="rounded-lg border border-zinc-200 px-3 py-1.5 text-xs text-zinc-600 dark:border-zinc-700 dark:text-zinc-300"
                        >
                          取消
                        </button>
                        <button
                          type="button"
                          disabled={restoreMutation.isPending}
                          onClick={() => restoreMutation.mutate(diffQuery.data.snapshot.id)}
                          className="rounded-lg bg-zinc-900 px-3.5 py-1.5 text-xs font-medium text-white disabled:opacity-50 dark:bg-zinc-100 dark:text-zinc-900"
                        >
                          {restoreMutation.isPending ? "正在恢复…" : "确认恢复结构"}
                        </button>
                      </div>
                    </div>
                  )}
                </div>

                <PlanDiffBody
                  diff={diffQuery.data.diff}
                  beforeLabel="当前线上文件夹树"
                  afterLabel="恢复后的快照文件夹树"
                />

                <div className="rounded-xl border border-zinc-200 bg-white dark:border-zinc-800 dark:bg-zinc-900">
                  <button
                    type="button"
                    onClick={() => setGuideOpen((v) => !v)}
                    className="flex w-full items-center justify-between px-4 py-3 text-xs font-medium text-zinc-700 dark:text-zinc-300"
                  >
                    <span>快照存档的 Guide 整理规则副本</span>
                    {guideOpen ? <ChevronDown className="h-4 w-4" /> : <ChevronRight className="h-4 w-4" />}
                  </button>
                  {guideOpen && (
                    <div className="border-t border-zinc-100 p-4 dark:border-zinc-800">
                      <MarkdownView
                        content={diffQuery.data.snapshot.guide_markdown}
                        emptyText="该快照创建时尚未编写 Guide"
                      />
                    </div>
                  )}
                </div>
              </>
            ) : null}
          </div>
        </div>
      </div>
    </div>
  );
}
