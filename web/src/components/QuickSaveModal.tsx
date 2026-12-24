import { useState, type FormEvent } from "react";
import { useMutation, useQueryClient } from "@tanstack/react-query";
import { AlertTriangle, CheckCircle2, Link2, X } from "lucide-react";
import { api, extractErrorDetail } from "../api/client";
import { kindLabel, platformLabel, type FlatFolderOption } from "../lib/format";
import type { CheckURLOutput, ItemDTO, TagDTO, TagDisplayMode } from "../lib/types";
import { TagInput, type SelectedTagChip } from "./TagInput";

export function QuickSaveModal({
  defaultFolderId,
  folderOptions,
  allTags,
  tagDisplay,
  onClose,
  onSaved,
  onOpenExisting,
}: {
  defaultFolderId?: string;
  folderOptions: FlatFolderOption[];
  allTags: TagDTO[];
  tagDisplay: TagDisplayMode;
  onClose: () => void;
  onSaved?: (item: ItemDTO) => void;
  onOpenExisting?: (item: ItemDTO) => void;
}) {
  const qc = useQueryClient();
  const [url, setUrl] = useState("");
  const [title, setTitle] = useState("");
  const [folderId, setFolderId] = useState(defaultFolderId ?? "");
  const [selectedTags, setSelectedTags] = useState<SelectedTagChip[]>([]);
  const [note, setNote] = useState("");
  const [checkResult, setCheckResult] = useState<CheckURLOutput | null>(null);
  const [errorMsg, setErrorMsg] = useState("");
  const [feedback, setFeedback] = useState("");

  const checkMutation = useMutation({
    mutationFn: async (rawUrl: string) => {
      const { data, error } = await api.POST("/api/v1/items/check-url", {
        body: { url: rawUrl },
      });
      if (error || !data) throw error ?? new Error("URL 检查失败");
      return data;
    },
    onSuccess: (data) => {
      setCheckResult(data);
      setErrorMsg("");
    },
    onError: () => {
      setCheckResult(null);
    },
  });

  const saveMutation = useMutation({
    mutationFn: async (opts?: { appendHint?: boolean }) => {
      const tagIds = selectedTags.map((t) => t.id).filter((id): id is string => Boolean(id));
      const tagNames = selectedTags.filter((t) => !t.id).map((t) => t.name_en);
      const { data, error } = await api.POST("/api/v1/items", {
        body: {
          url: url.trim(),
          ...(title.trim() ? { title: title.trim() } : {}),
          ...(note.trim() ? { note: note.trim() } : {}),
          ...(folderId ? { folder_id: folderId } : {}),
          ...(tagIds.length > 0 ? { tag_ids: tagIds } : {}),
          ...(tagNames.length > 0 ? { tag_names: tagNames } : {}),
          capture_channel: "web",
          ...(opts?.appendHint ? { append_hint_to_note: true } : {}),
        },
      });
      if (error || !data) throw error ?? new Error("保存条目失败");
      return data;
    },
    onSuccess: (res, vars) => {
      void qc.invalidateQueries({ queryKey: ["items"] });
      void qc.invalidateQueries({ queryKey: ["folders"] });
      void qc.invalidateQueries({ queryKey: ["tags"] });
      void qc.invalidateQueries({ queryKey: ["smartlists"] });
      void qc.invalidateQueries({ queryKey: ["smartlist-items"] });
      void qc.invalidateQueries({ queryKey: ["tombstones"] });
      if (res.duplicate && res.suggested_note_append && !vars?.appendHint) {
        setCheckResult({
          normalized_url: res.item.url,
          canonical_key: res.item.canonical_key,
          platform: res.item.platform,
          kind: res.item.kind,
          hints: res.hints,
          suggested_note_append: res.suggested_note_append,
          exists: true,
          existing_item: res.item,
          tombstoned: false,
        });
        setFeedback("该链接已收藏，可一键将当前分 P / 时间点追加到已有笔记。");
        return;
      }
      if (res.duplicate && !vars?.appendHint) {
        onOpenExisting?.(res.item);
        onClose();
        return;
      }
      onSaved?.(res.item);
      onClose();
    },
    onError: (err) => setErrorMsg(extractErrorDetail(err)),
  });

  const triggerCheck = () => {
    const clean = url.trim();
    if (!clean || (!clean.startsWith("http://") && !clean.startsWith("https://"))) {
      setCheckResult(null);
      return;
    }
    checkMutation.mutate(clean);
  };

  const handleSubmit = (e: FormEvent) => {
    e.preventDefault();
    if (!url.trim()) return;
    setErrorMsg("");
    saveMutation.mutate({});
  };

  return (
    <div
      className="fixed inset-0 z-50 flex items-center justify-center bg-zinc-950/40 p-4 backdrop-blur-[1px]"
      onClick={onClose}
    >
      <div
        role="dialog"
        aria-modal="true"
        aria-label="保存新链接"
        className="w-full max-w-lg rounded-xl border border-zinc-200 bg-white p-5 shadow-xl dark:border-zinc-800 dark:bg-zinc-900"
        onClick={(e) => e.stopPropagation()}
      >
        <div className="mb-4 flex items-center justify-between">
          <div className="flex items-center gap-2">
            <Link2 className="h-4 w-4 text-zinc-500" />
            <h2 className="text-sm font-semibold text-zinc-900 dark:text-zinc-100">保存链接</h2>
          </div>
          <button
            type="button"
            onClick={onClose}
            aria-label="关闭弹窗"
            className="rounded-md p-1 text-zinc-400 transition hover:bg-zinc-100 hover:text-zinc-700 dark:hover:bg-zinc-800 dark:hover:text-zinc-200"
          >
            <X className="h-4 w-4" />
          </button>
        </div>

        <form onSubmit={handleSubmit} className="space-y-4">
          <div>
            <label htmlFor="quick-save-url" className="mb-1.5 block text-xs font-medium text-zinc-600 dark:text-zinc-400">
              URL
            </label>
            <input
              id="quick-save-url"
              type="url"
              autoFocus
              required
              placeholder="https://www.bilibili.com/video/BV..."
              value={url}
              onChange={(e) => setUrl(e.target.value)}
              onBlur={triggerCheck}
              className="w-full rounded-lg border border-zinc-200 bg-transparent px-3 py-2 font-mono text-xs outline-none focus:border-zinc-500 dark:border-zinc-800"
            />
            {checkResult && (
              <div className="mt-2 flex flex-wrap items-center gap-1.5 text-[11px] text-zinc-500">
                <span className="rounded bg-zinc-100 px-1.5 py-0.5 font-medium text-zinc-700 dark:bg-zinc-800 dark:text-zinc-300">
                  {platformLabel(checkResult.platform)}
                </span>
                <span className="rounded bg-zinc-100 px-1.5 py-0.5 text-zinc-600 dark:bg-zinc-800 dark:text-zinc-300">
                  {kindLabel(checkResult.kind)}
                </span>
                <code className="truncate font-mono text-[10px] text-zinc-400">
                  {checkResult.canonical_key}
                </code>
              </div>
            )}
          </div>

          {checkResult?.exists && checkResult.existing_item && (
            <div className="rounded-lg border border-amber-300/80 bg-amber-50/70 p-3 text-xs dark:border-amber-800/70 dark:bg-amber-950/30">
              <div className="flex items-start gap-2">
                <CheckCircle2 className="mt-0.5 h-4 w-4 shrink-0 text-amber-700 dark:text-amber-300" />
                <div className="min-w-0 flex-1">
                  <p className="font-medium text-amber-900 dark:text-amber-200">
                    该链接已收藏：{checkResult.existing_item.title}
                  </p>
                  <p className="mt-0.5 text-[11px] text-amber-800/80 dark:text-amber-300/80">
                    当前位置：{checkResult.existing_item.folder_name || "收件箱 (Inbox)"}
                  </p>
                  <div className="mt-2 flex flex-wrap gap-2">
                    <button
                      type="button"
                      onClick={() => {
                        if (checkResult.existing_item) {
                          onOpenExisting?.(checkResult.existing_item);
                          onClose();
                        }
                      }}
                      className="rounded-md border border-amber-400/70 bg-white px-2.5 py-1 text-[11px] font-medium text-amber-900 transition hover:bg-amber-50 dark:border-amber-700 dark:bg-zinc-900 dark:text-amber-200"
                    >
                      查看已有条目
                    </button>
                    {checkResult.suggested_note_append && (
                      <button
                        type="button"
                        disabled={saveMutation.isPending}
                        onClick={() => saveMutation.mutate({ appendHint: true })}
                        className="rounded-md bg-zinc-900 px-2.5 py-1 text-[11px] font-medium text-white transition hover:bg-zinc-800 dark:bg-zinc-100 dark:text-zinc-900"
                      >
                        追加定位到已有笔记（{checkResult.suggested_note_append}）
                      </button>
                    )}
                  </div>
                </div>
              </div>
            </div>
          )}

          {checkResult?.tombstoned && !checkResult.exists && (
            <div className="flex items-start gap-2 rounded-lg border border-zinc-200 bg-zinc-50 p-3 text-xs text-zinc-600 dark:border-zinc-800 dark:bg-zinc-950 dark:text-zinc-400">
              <AlertTriangle className="mt-0.5 h-4 w-4 shrink-0 text-zinc-500" />
              <span>该链接曾被彻底清除并记入墓碑；手动重新保存将自动解除对应墓碑。</span>
            </div>
          )}

          <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
            <div>
              <label htmlFor="quick-save-title" className="mb-1.5 block text-xs font-medium text-zinc-600 dark:text-zinc-400">
                标题（可选）
              </label>
              <input
                id="quick-save-title"
                type="text"
                placeholder="留空自动使用规范化地址"
                value={title}
                onChange={(e) => setTitle(e.target.value)}
                className="w-full rounded-lg border border-zinc-200 bg-transparent px-3 py-1.5 text-xs outline-none focus:border-zinc-500 dark:border-zinc-800"
              />
            </div>

            <div>
              <label htmlFor="quick-save-folder" className="mb-1.5 block text-xs font-medium text-zinc-600 dark:text-zinc-400">
                文件夹
              </label>
              <select
                id="quick-save-folder"
                value={folderId}
                onChange={(e) => setFolderId(e.target.value)}
                className="w-full rounded-lg border border-zinc-200 bg-white px-3 py-1.5 text-xs outline-none focus:border-zinc-500 dark:border-zinc-800 dark:bg-zinc-950"
              >
                <option value="">收件箱 (Inbox)</option>
                {folderOptions.map((f) => (
                  <option key={f.id} value={f.id}>
                    {f.path}
                  </option>
                ))}
              </select>
            </div>
          </div>

          <div>
            <label htmlFor="quick-save-tags" className="mb-1.5 block text-xs font-medium text-zinc-600 dark:text-zinc-400">
              双语标签（无候选回车即建草稿）
            </label>
            <TagInput
              inputId="quick-save-tags"
              allTags={allTags}
              selected={selectedTags}
              onChange={setSelectedTags}
              displayMode={tagDisplay}
            />
          </div>

          <div>
            <label htmlFor="quick-save-note" className="mb-1.5 block text-xs font-medium text-zinc-600 dark:text-zinc-400">
              个人笔记（Markdown）
            </label>
            <textarea
              id="quick-save-note"
              rows={3}
              placeholder="记录收藏原因、视频分 P / 时间点或关键线索…"
              value={note}
              onChange={(e) => setNote(e.target.value)}
              className="w-full resize-y rounded-lg border border-zinc-200 bg-transparent px-3 py-2 text-xs outline-none focus:border-zinc-500 dark:border-zinc-800"
            />
          </div>

          {errorMsg && (
            <p role="alert" className="text-xs text-red-600 dark:text-red-400">
              {errorMsg}
            </p>
          )}
          {feedback && <p className="text-xs text-zinc-500">{feedback}</p>}

          <div className="flex justify-end gap-2 pt-1">
            <button
              type="button"
              onClick={onClose}
              className="rounded-lg border border-zinc-200 px-3 py-1.5 text-xs font-medium text-zinc-700 transition hover:bg-zinc-50 dark:border-zinc-800 dark:text-zinc-300 dark:hover:bg-zinc-800"
            >
              取消
            </button>
            <button
              type="submit"
              disabled={!url.trim() || saveMutation.isPending}
              className="rounded-lg bg-zinc-900 px-3.5 py-1.5 text-xs font-medium text-white transition hover:bg-zinc-800 disabled:opacity-50 dark:bg-zinc-100 dark:text-zinc-900 dark:hover:bg-zinc-200"
            >
              {saveMutation.isPending ? "保存中…" : "保存条目"}
            </button>
          </div>
        </form>
      </div>
    </div>
  );
}
