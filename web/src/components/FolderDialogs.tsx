import { useState, type FormEvent } from "react";
import { useMutation, useQueryClient } from "@tanstack/react-query";
import { X } from "lucide-react";
import { api, extractErrorDetail } from "../api/client";
import type { FlatFolderOption } from "../lib/format";
import type { FolderDTO } from "../lib/types";

export type FolderDialogState =
  | { mode: "create"; parentId?: string }
  | { mode: "edit"; folder: FolderDTO }
  | { mode: "merge"; folder: FolderDTO };

export function FolderDialog({
  dialog,
  folderOptions,
  onClose,
}: {
  dialog: FolderDialogState;
  folderOptions: FlatFolderOption[];
  onClose: () => void;
}) {
  const qc = useQueryClient();
  const [name, setName] = useState(dialog.mode === "edit" ? dialog.folder.name : "");
  const [parentId, setParentId] = useState<string>(
    dialog.mode === "create"
      ? (dialog.parentId ?? "")
      : dialog.mode === "edit"
        ? (dialog.folder.parent_id ?? "")
        : "",
  );
  const [isPrivate, setIsPrivate] = useState(dialog.mode === "edit" ? dialog.folder.is_private : false);
  const [mergeTargetId, setMergeTargetId] = useState<string>(() => {
    if (dialog.mode !== "merge") return "";
    return folderOptions.find((f) => f.id !== dialog.folder.id)?.id ?? "";
  });
  const [errorMsg, setErrorMsg] = useState("");

  const createMutation = useMutation({
    mutationFn: async () => {
      const { data, error } = await api.POST("/api/v1/folders", {
        body: {
          name: name.trim(),
          ...(parentId ? { parent_id: parentId } : {}),
          is_private: isPrivate,
        },
      });
      if (error || !data) throw error ?? new Error("创建文件夹失败");
      return data;
    },
    onSuccess: () => {
      void qc.invalidateQueries({ queryKey: ["folders"] });
      onClose();
    },
    onError: (err) => setErrorMsg(extractErrorDetail(err)),
  });

  const editMutation = useMutation({
    mutationFn: async () => {
      if (dialog.mode !== "edit") return;
      const { data, error } = await api.PATCH("/api/v1/folders/{id}", {
        params: { path: { id: dialog.folder.id } },
        body: {
          name: name.trim(),
          parent_id: parentId ? parentId : null,
          is_private: isPrivate,
        },
      });
      if (error || !data) throw error ?? new Error("更新文件夹失败");
      return data;
    },
    onSuccess: () => {
      void qc.invalidateQueries({ queryKey: ["folders"] });
      void qc.invalidateQueries({ queryKey: ["items"] });
      void qc.invalidateQueries({ queryKey: ["smartlists"] });
      void qc.invalidateQueries({ queryKey: ["smartlist-items"] });
      onClose();
    },
    onError: (err) => setErrorMsg(extractErrorDetail(err)),
  });

  const mergeMutation = useMutation({
    mutationFn: async () => {
      if (dialog.mode !== "merge") return;
      const { data, error } = await api.POST("/api/v1/folders/{id}/merge", {
        params: { path: { id: dialog.folder.id } },
        body: { target_folder_id: mergeTargetId },
      });
      if (error || !data) throw error ?? new Error("合并文件夹失败");
      return data;
    },
    onSuccess: () => {
      void qc.invalidateQueries({ queryKey: ["folders"] });
      void qc.invalidateQueries({ queryKey: ["items"] });
      void qc.invalidateQueries({ queryKey: ["smartlists"] });
      void qc.invalidateQueries({ queryKey: ["smartlist-items"] });
      onClose();
    },
    onError: (err) => setErrorMsg(extractErrorDetail(err)),
  });

  const handleSubmit = (e: FormEvent) => {
    e.preventDefault();
    setErrorMsg("");
    if (dialog.mode === "create") {
      if (!name.trim()) return;
      createMutation.mutate();
    } else if (dialog.mode === "edit") {
      if (!name.trim()) return;
      editMutation.mutate();
    } else {
      if (!mergeTargetId) return;
      mergeMutation.mutate();
    }
  };

  const busy = createMutation.isPending || editMutation.isPending || mergeMutation.isPending;

  return (
    <div
      className="fixed inset-0 z-50 flex items-center justify-center bg-zinc-950/40 p-4 backdrop-blur-[1px]"
      onClick={onClose}
    >
      <div
        role="dialog"
        aria-modal="true"
        className="w-full max-w-md rounded-xl border border-zinc-200 bg-white p-5 shadow-xl dark:border-zinc-800 dark:bg-zinc-900"
        onClick={(e) => e.stopPropagation()}
      >
        <div className="mb-4 flex items-center justify-between">
          <h2 className="text-sm font-semibold text-zinc-900 dark:text-zinc-100">
            {dialog.mode === "create"
              ? "新建文件夹"
              : dialog.mode === "edit"
                ? `编辑文件夹 · ${dialog.folder.name}`
                : `合并文件夹 · ${dialog.folder.name}`}
          </h2>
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
          {dialog.mode !== "merge" ? (
            <>
              <div>
                <label className="mb-1.5 block text-xs font-medium text-zinc-600 dark:text-zinc-400">
                  名称
                </label>
                <input
                  type="text"
                  autoFocus
                  required
                  maxLength={128}
                  value={name}
                  onChange={(e) => setName(e.target.value)}
                  placeholder="例如：家庭网络"
                  className="w-full rounded-lg border border-zinc-200 bg-transparent px-3 py-2 text-sm outline-none focus:border-zinc-500 dark:border-zinc-800"
                />
              </div>

              <div>
                <label className="mb-1.5 block text-xs font-medium text-zinc-600 dark:text-zinc-400">
                  上级文件夹
                </label>
                <select
                  value={parentId}
                  onChange={(e) => setParentId(e.target.value)}
                  className="w-full rounded-lg border border-zinc-200 bg-white px-3 py-2 text-xs outline-none focus:border-zinc-500 dark:border-zinc-800 dark:bg-zinc-950"
                >
                  <option value="">（根目录）</option>
                  {folderOptions
                    .filter((f) => dialog.mode !== "edit" || f.id !== dialog.folder.id)
                    .map((f) => (
                      <option key={f.id} value={f.id}>
                        {f.path}
                      </option>
                    ))}
                </select>
              </div>

              <label className="flex items-center gap-2 text-xs text-zinc-600 dark:text-zinc-400">
                <input
                  type="checkbox"
                  checked={isPrivate}
                  onChange={(e) => setIsPrivate(e.target.checked)}
                  className="rounded border-zinc-300 dark:border-zinc-700"
                />
                设为隐私文件夹（其下条目绝不发送给第三方 AI API）
              </label>
            </>
          ) : (
            <div>
              <p className="mb-3 text-xs text-zinc-500 dark:text-zinc-400">
                将 <strong className="text-zinc-800 dark:text-zinc-200">{dialog.folder.name}</strong> 及其条目与子文件夹并入目标文件夹，原文件夹随后删除。
              </p>
              <label className="mb-1.5 block text-xs font-medium text-zinc-600 dark:text-zinc-400">
                目标文件夹
              </label>
              <select
                required
                value={mergeTargetId}
                onChange={(e) => setMergeTargetId(e.target.value)}
                className="w-full rounded-lg border border-zinc-200 bg-white px-3 py-2 text-xs outline-none focus:border-zinc-500 dark:border-zinc-800 dark:bg-zinc-950"
              >
                {folderOptions
                  .filter((f) => f.id !== dialog.folder.id)
                  .map((f) => (
                    <option key={f.id} value={f.id}>
                      {f.path}
                    </option>
                  ))}
              </select>
            </div>
          )}

          {errorMsg && (
            <p role="alert" className="text-xs text-red-600 dark:text-red-400">
              {errorMsg}
            </p>
          )}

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
              disabled={busy}
              className="rounded-lg bg-zinc-900 px-3.5 py-1.5 text-xs font-medium text-white transition hover:bg-zinc-800 disabled:opacity-50 dark:bg-zinc-100 dark:text-zinc-900 dark:hover:bg-zinc-200"
            >
              {busy ? "提交中…" : dialog.mode === "merge" ? "确认合并" : "保存"}
            </button>
          </div>
        </form>
      </div>
    </div>
  );
}
