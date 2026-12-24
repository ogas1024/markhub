import { useState } from "react";
import { useMutation, useQueryClient } from "@tanstack/react-query";
import { ArrowUpCircle, Check, Copy, GitMerge, Trash2 } from "lucide-react";
import { api, extractErrorDetail } from "../../api/client";
import { formatRelativeDate } from "../../lib/format";
import type { DraftTagStatsDTO, TagDTO } from "../../lib/types";

const AGENT_CLEANUP_PROMPT = `请帮我整理 MarkHub 当前积压的草稿标签（Draft Tags）：
1. 调用 list_draft_tags（或运行 \`markhub tags list --draft\`）与 get_guide（\`markhub guide get\`）了解我的标签命名规范；
2. 导出当前结构 export_structure_yaml（\`markhub export-structure > structure.yaml\`）；
3. 针对每个草稿标签，决定：升格为 formal 并补齐规范 name_en / name_zh / aliases、通过 tag_merges 并入已有 formal 标签（开启 add_as_alias）、或清理无意义草稿；
4. 调用 propose_structure_plan（\`markhub plan apply structure.yaml\`）生成 Dry-run 变更计划供我审核。`;

export function DraftTagsPanel({
  tags,
  stats,
  onSelectTagFilter,
}: {
  tags: TagDTO[];
  stats?: DraftTagStatsDTO;
  onSelectTagFilter: (tagId: string) => void;
}) {
  const qc = useQueryClient();
  const [copied, setCopied] = useState(false);
  const [editingId, setEditingId] = useState<string | null>(null);
  const [editNameEN, setEditNameEN] = useState("");
  const [editNameZH, setEditNameZH] = useState("");
  const [editAliases, setEditAliases] = useState("");
  const [mergingId, setMergingId] = useState<string | null>(null);
  const [mergeTargetId, setMergeTargetId] = useState("");
  const [mergeAddAlias, setMergeAddAlias] = useState(true);
  const [errorMsg, setErrorMsg] = useState("");

  const draftTags = tags.filter((t) => t.status === "draft");
  const formalTags = tags.filter((t) => t.status === "formal");

  const promoteMutation = useMutation({
    mutationFn: async (input: { id: string; name_en: string; name_zh: string; aliases: string[] }) => {
      const { data, error } = await api.PATCH("/api/v1/tags/{id}", {
        params: { path: { id: input.id } },
        body: {
          status: "formal",
          name_en: input.name_en.trim(),
          name_zh: input.name_zh.trim(),
          aliases: input.aliases,
        },
      });
      if (error || !data) throw error ?? new Error("升格标签失败");
      return data;
    },
    onSuccess: () => {
      setEditingId(null);
      setErrorMsg("");
      void qc.invalidateQueries({ queryKey: ["tags"] });
      void qc.invalidateQueries({ queryKey: ["items"] });
      void qc.invalidateQueries({ queryKey: ["smartlists"] });
      void qc.invalidateQueries({ queryKey: ["smartlist-items"] });
    },
    onError: (err) => setErrorMsg(extractErrorDetail(err)),
  });

  const mergeMutation = useMutation({
    mutationFn: async (input: { sourceId: string; targetId: string; addAsAlias: boolean }) => {
      const { data, error } = await api.POST("/api/v1/tags/{id}/merge", {
        params: { path: { id: input.sourceId } },
        body: { target_tag_id: input.targetId, add_as_alias: input.addAsAlias },
      });
      if (error || !data) throw error ?? new Error("合并标签失败");
      return data;
    },
    onSuccess: () => {
      setMergingId(null);
      setErrorMsg("");
      void qc.invalidateQueries({ queryKey: ["tags"] });
      void qc.invalidateQueries({ queryKey: ["items"] });
      void qc.invalidateQueries({ queryKey: ["smartlists"] });
      void qc.invalidateQueries({ queryKey: ["smartlist-items"] });
    },
    onError: (err) => setErrorMsg(extractErrorDetail(err)),
  });

  const deleteMutation = useMutation({
    mutationFn: async (id: string) => {
      const { error } = await api.DELETE("/api/v1/tags/{id}", {
        params: { path: { id } },
      });
      if (error) throw error;
    },
    onSuccess: () => {
      setErrorMsg("");
      void qc.invalidateQueries({ queryKey: ["tags"] });
      void qc.invalidateQueries({ queryKey: ["items"] });
      void qc.invalidateQueries({ queryKey: ["smartlists"] });
      void qc.invalidateQueries({ queryKey: ["smartlist-items"] });
    },
    onError: (err) => setErrorMsg(extractErrorDetail(err)),
  });

  const handleCopyPrompt = async () => {
    try {
      await navigator.clipboard.writeText(AGENT_CLEANUP_PROMPT);
      setCopied(true);
      setTimeout(() => setCopied(false), 2000);
    } catch {
      setErrorMsg("剪贴板不可用，请手动复制 CLI 命令：markhub tags list --draft");
    }
  };

  const openPromote = (tag: TagDTO) => {
    setMergingId(null);
    setEditingId(tag.id);
    setEditNameEN(tag.name_en);
    setEditNameZH(tag.name_zh);
    setEditAliases((tag.aliases ?? []).join(", "));
    setErrorMsg("");
  };

  const openMerge = (tag: TagDTO) => {
    setEditingId(null);
    setMergingId(tag.id);
    setMergeTargetId(formalTags[0]?.id ?? tags.find((t) => t.id !== tag.id)?.id ?? "");
    setMergeAddAlias(true);
    setErrorMsg("");
  };

  return (
    <div className="space-y-4">
      <div
        className={`rounded-xl border p-4 ${
          stats?.needs_cleanup
            ? "border-amber-300/80 bg-amber-50/50 dark:border-amber-800/70 dark:bg-amber-950/20"
            : "border-zinc-200 bg-white dark:border-zinc-800 dark:bg-zinc-900"
        }`}
      >
        <div className="flex flex-wrap items-start justify-between gap-3">
          <div>
            <div className="flex items-center gap-2">
              <h2 className="text-sm font-semibold text-zinc-900 dark:text-zinc-100">
                草稿标签待整理队列（<span className="font-mono tabular-nums">{draftTags.length}</span>）
              </h2>
              {stats?.overdue_draft_count ? (
                <span className="rounded-md border border-amber-300 bg-amber-100 px-1.5 py-0.5 font-mono text-[10px] text-amber-800 dark:border-amber-800 dark:bg-amber-950 dark:text-amber-200">
                  {stats.overdue_draft_count} 个已超 14 天
                </span>
              ) : null}
            </div>
            <p className="mt-1 text-xs text-zinc-500 dark:text-zinc-400">
              保存或导入时零压力产生的临时标签可立即检索，建议定期交由外部 Agent 批量升格、补全双语或合并入正式词表（当前正式标签{" "}
              <span className="font-mono tabular-nums">{stats?.formal_count ?? formalTags.length}</span> 个）。
            </p>
          </div>

          <button
            type="button"
            onClick={() => void handleCopyPrompt()}
            className="inline-flex shrink-0 items-center gap-1.5 rounded-lg bg-zinc-900 px-3 py-1.5 text-xs font-medium text-white transition hover:bg-zinc-800 dark:bg-zinc-100 dark:text-zinc-900 dark:hover:bg-zinc-200"
          >
            {copied ? <Check className="h-3.5 w-3.5" /> : <Copy className="h-3.5 w-3.5" />}
            {copied ? "已复制整理指令" : "一键复制 Agent 整理指令"}
          </button>
        </div>
      </div>

      {errorMsg && (
        <p role="alert" className="text-xs text-red-600 dark:text-red-400">
          {errorMsg}
        </p>
      )}

      {draftTags.length === 0 ? (
        <div className="rounded-xl border border-zinc-200 bg-white px-6 py-12 text-center text-xs text-zinc-400 dark:border-zinc-800 dark:bg-zinc-900">
          当前没有待整理的草稿标签，词表非常整洁。
        </div>
      ) : (
        <div className="divide-y divide-zinc-100 rounded-xl border border-zinc-200 bg-white dark:divide-zinc-800 dark:border-zinc-800 dark:bg-zinc-900">
          {draftTags.map((tag) => (
            <div key={tag.id} className="p-3.5">
              <div className="flex flex-wrap items-center justify-between gap-2">
                <div className="flex min-w-0 items-center gap-2">
                  <button
                    type="button"
                    onClick={() => onSelectTagFilter(tag.id)}
                    className="truncate rounded-md border border-dashed border-amber-400/80 bg-amber-50/70 px-2 py-0.5 font-mono text-xs text-amber-900 hover:underline dark:border-amber-700 dark:bg-amber-950/30 dark:text-amber-200"
                  >
                    #{tag.name_en}
                  </button>
                  {tag.name_zh && tag.name_zh !== tag.name_en && (
                    <span className="text-xs text-zinc-500 dark:text-zinc-400">{tag.name_zh}</span>
                  )}
                  <span className="font-mono text-[11px] tabular-nums text-zinc-400">
                    {tag.total_item_count ?? tag.item_count ?? 0} 条 · {formatRelativeDate(tag.created_at)}
                  </span>
                </div>

                <div className="flex items-center gap-1.5">
                  <button
                    type="button"
                    onClick={() => openPromote(tag)}
                    className="inline-flex items-center gap-1 rounded-md border border-zinc-200 px-2 py-1 text-[11px] font-medium text-zinc-700 transition hover:bg-zinc-50 dark:border-zinc-700 dark:text-zinc-200 dark:hover:bg-zinc-800"
                  >
                    <ArrowUpCircle className="h-3 w-3" />
                    升格为正式
                  </button>
                  {tags.length > 1 && (
                    <button
                      type="button"
                      onClick={() => openMerge(tag)}
                      className="inline-flex items-center gap-1 rounded-md border border-zinc-200 px-2 py-1 text-[11px] font-medium text-zinc-700 transition hover:bg-zinc-50 dark:border-zinc-700 dark:text-zinc-200 dark:hover:bg-zinc-800"
                    >
                      <GitMerge className="h-3 w-3" />
                      合并
                    </button>
                  )}
                  <button
                    type="button"
                    aria-label={`删除草稿标签 ${tag.name_en}`}
                    onClick={() => deleteMutation.mutate(tag.id)}
                    className="rounded-md p-1 text-zinc-400 transition hover:bg-red-50 hover:text-red-600 dark:hover:bg-red-950/40 dark:hover:text-red-400"
                  >
                    <Trash2 className="h-3.5 w-3.5" />
                  </button>
                </div>
              </div>

              {editingId === tag.id && (
                <div className="mt-3 grid grid-cols-1 gap-2 rounded-lg border border-zinc-200 bg-zinc-50 p-3 sm:grid-cols-3 dark:border-zinc-800 dark:bg-zinc-950">
                  <input
                    type="text"
                    value={editNameEN}
                    onChange={(e) => setEditNameEN(e.target.value)}
                    placeholder="英文规范名（如 tech/soft-router）"
                    className="rounded-md border border-zinc-200 bg-white px-2.5 py-1.5 font-mono text-xs outline-none dark:border-zinc-800 dark:bg-zinc-900"
                  />
                  <input
                    type="text"
                    value={editNameZH}
                    onChange={(e) => setEditNameZH(e.target.value)}
                    placeholder="中文展示名（如 软路由）"
                    className="rounded-md border border-zinc-200 bg-white px-2.5 py-1.5 text-xs outline-none dark:border-zinc-800 dark:bg-zinc-900"
                  />
                  <input
                    type="text"
                    value={editAliases}
                    onChange={(e) => setEditAliases(e.target.value)}
                    placeholder="别名（逗号分隔）"
                    className="rounded-md border border-zinc-200 bg-white px-2.5 py-1.5 text-xs outline-none dark:border-zinc-800 dark:bg-zinc-900"
                  />
                  <div className="flex justify-end gap-2 sm:col-span-3">
                    <button
                      type="button"
                      onClick={() => setEditingId(null)}
                      className="rounded-md border border-zinc-200 px-2.5 py-1 text-xs text-zinc-600 dark:border-zinc-700 dark:text-zinc-300"
                    >
                      取消
                    </button>
                    <button
                      type="button"
                      disabled={!editNameEN.trim() || promoteMutation.isPending}
                      onClick={() =>
                        promoteMutation.mutate({
                          id: tag.id,
                          name_en: editNameEN,
                          name_zh: editNameZH,
                          aliases: editAliases
                            .split(/[,，]/)
                            .map((s) => s.trim())
                            .filter(Boolean),
                        })
                      }
                      className="rounded-md bg-zinc-900 px-3 py-1 text-xs font-medium text-white dark:bg-zinc-100 dark:text-zinc-900"
                    >
                      确认升格
                    </button>
                  </div>
                </div>
              )}

              {mergingId === tag.id && (
                <div className="mt-3 flex flex-wrap items-center gap-2 rounded-lg border border-zinc-200 bg-zinc-50 p-3 text-xs dark:border-zinc-800 dark:bg-zinc-950">
                  <span className="text-zinc-500">合并至：</span>
                  <select
                    value={mergeTargetId}
                    onChange={(e) => setMergeTargetId(e.target.value)}
                    className="rounded-md border border-zinc-200 bg-white px-2.5 py-1 font-mono text-xs outline-none dark:border-zinc-800 dark:bg-zinc-900"
                  >
                    {tags
                      .filter((t) => t.id !== tag.id)
                      .map((t) => (
                        <option key={t.id} value={t.id}>
                          {t.name_en} {t.name_zh ? `(${t.name_zh})` : ""} [{t.status}]
                        </option>
                      ))}
                  </select>
                  <label className="flex items-center gap-1.5 text-zinc-600 dark:text-zinc-400">
                    <input
                      type="checkbox"
                      checked={mergeAddAlias}
                      onChange={(e) => setMergeAddAlias(e.target.checked)}
                    />
                    原名转为别名
                  </label>
                  <div className="ml-auto flex gap-2">
                    <button
                      type="button"
                      onClick={() => setMergingId(null)}
                      className="rounded-md border border-zinc-200 px-2.5 py-1 text-xs text-zinc-600 dark:border-zinc-700 dark:text-zinc-300"
                    >
                      取消
                    </button>
                    <button
                      type="button"
                      disabled={!mergeTargetId || mergeMutation.isPending}
                      onClick={() =>
                        mergeMutation.mutate({
                          sourceId: tag.id,
                          targetId: mergeTargetId,
                          addAsAlias: mergeAddAlias,
                        })
                      }
                      className="rounded-md bg-zinc-900 px-3 py-1 text-xs font-medium text-white dark:bg-zinc-100 dark:text-zinc-900"
                    >
                      确认合并
                    </button>
                  </div>
                </div>
              )}
            </div>
          ))}
        </div>
      )}
    </div>
  );
}
