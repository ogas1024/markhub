import { useEffect, useRef, useState, type KeyboardEvent } from "react";
import { useMutation, useQueryClient } from "@tanstack/react-query";
import {
  ChevronDown,
  ChevronRight,
  ExternalLink,
  Image as ImageIcon,
  Lock,
  RefreshCw,
  RotateCcw,
  Save,
  Sparkles,
  Star,
  Trash2,
  X,
} from "lucide-react";
import { api, extractErrorDetail } from "../../api/client";
import { MarkdownView } from "../../components/MarkdownView";
import { TagInput, type SelectedTagChip } from "../../components/TagInput";
import {
  extractDomain,
  formatCompactNumber,
  formatDateTime,
  formatDuration,
  kindLabel,
  metaBoolean,
  metaNumber,
  metaString,
  safeExternalHref,
  type FlatFolderOption,
} from "../../lib/format";
import {
  buildThumbnailUrl,
  isIconThumbnail,
  triggerMissingThumbnailRefresh,
} from "../../lib/thumbnail";
import type { ItemDTO, TagDTO } from "../../lib/types";

class UrlFieldError extends Error {
  constructor(message: string) {
    super(message);
    this.name = "UrlFieldError";
  }
}

function formatTitleProbeFailure(reason?: string): string {
  switch (reason) {
    case "timeout":
      return "获取网页标题超时，目标站点响应过慢";
    case "http_error":
      return "目标站点拒绝访问或返回错误，未能获取标题";
    case "blocked":
      return "目标地址受安全策略限制，无法抓取标题";
    case "no_title":
      return "网页未包含可用标题";
    case "unsupported_content_type":
      return "该链接不是网页文档，无法提取标题";
    default:
      return "未能获取网页标题，请手动输入";
  }
}

export function ItemDetailDrawer({
  item,
  folderOptions,
  allTags,
  aiConfigured = false,
  onClose,
  onUpdated,
  onRemoved,
}: {
  item: ItemDTO;
  folderOptions: FlatFolderOption[];
  allTags: TagDTO[];
  aiConfigured?: boolean;
  onClose: () => void;
  onUpdated: (updated: ItemDTO) => void;
  onRemoved: () => void;
}) {
  const qc = useQueryClient();
  const [title, setTitle] = useState(item.title);
  const [url, setUrl] = useState(item.url);
  const [folderId, setFolderId] = useState(item.folder_id ?? "");
  const [selectedTags, setSelectedTags] = useState<SelectedTagChip[]>(() =>
    (item.tags ?? []).map((t) => ({
      id: t.id,
      name: t.name,
      status: t.status,
      aliases: t.aliases ?? [],
    })),
  );
  const [note, setNote] = useState(item.note);
  const [noteMode, setNoteMode] = useState<"edit" | "preview">("edit");
  const [metaOpen, setMetaOpen] = useState(false);
  const [confirmPurge, setConfirmPurge] = useState(false);
  const [thumbFailedUrl, setThumbFailedUrl] = useState<string | null>(null);
  const [feedback, setFeedback] = useState("");
  const [errorMsg, setErrorMsg] = useState("");
  const [urlError, setUrlError] = useState("");
  const [titleProbeNotice, setTitleProbeNotice] = useState("");
  const [titleProbeError, setTitleProbeError] = useState("");
  const pollTimersRef = useRef<number[]>([]);

  useEffect(() => {
    return () => {
      for (const timer of pollTimersRef.current) {
        window.clearTimeout(timer);
      }
      pollTimersRef.current = [];
    };
  }, []);

  const isTrashed = Boolean(item.deleted_at);
  const href = safeExternalHref(item.url);
  const thumbUrl = buildThumbnailUrl(item);
  const thumbFailed = thumbFailedUrl === thumbUrl;
  const isIconThumb = isIconThumbnail(item);
  const effectiveFolderPrivate = Boolean(
    folderOptions.find((f) => f.id === (item.folder_id ?? ""))?.isPrivate,
  );

  const clearPollTimers = () => {
    for (const timer of pollTimersRef.current) {
      window.clearTimeout(timer);
    }
    pollTimersRef.current = [];
  };

  const invalidateLibrary = () => {
    void qc.invalidateQueries({ queryKey: ["items"] });
    void qc.invalidateQueries({ queryKey: ["folders"] });
    void qc.invalidateQueries({ queryKey: ["tags"] });
    void qc.invalidateQueries({ queryKey: ["smartlists"] });
    void qc.invalidateQueries({ queryKey: ["smartlist-items"] });
    void qc.invalidateQueries({ queryKey: ["tombstones"] });
    void qc.invalidateQueries({ queryKey: ["ai-status"] });
  };

  const refreshTitleMutation = useMutation({
    mutationFn: async () => {
      const targetUrl = url.trim() || item.url;
      const { data, error } = await api.POST("/api/v1/items/probe-title", {
        body: { url: targetUrl },
      });
      if (error || !data) throw error ?? new Error("获取网页标题失败");
      return data;
    },
    onSuccess: (res) => {
      if (res.available && res.title) {
        setTitle(res.title);
        setTitleProbeError("");
        setTitleProbeNotice("已获取网页标题，请确认后点击「保存更改」");
      } else {
        setTitleProbeNotice("");
        setTitleProbeError(formatTitleProbeFailure(res.reason));
      }
    },
    onError: (err) => {
      setTitleProbeNotice("");
      setTitleProbeError(extractErrorDetail(err, "获取网页标题失败"));
    },
  });

  const refreshThumbnailMutation = useMutation({
    mutationFn: async () => {
      const { data, error } = await api.POST("/api/v1/items/{id}/thumbnail/refresh", {
        params: { path: { id: item.id } },
        body: { force: true },
      });
      if (error || !data) throw error ?? new Error("刷新缩略图失败");
      return data;
    },
    onSuccess: (res) => {
      setErrorMsg("");
      setThumbFailedUrl(null);
      if (res.status === "already_present") {
        setFeedback("当前缩略图已存在");
        return;
      }
      setFeedback("已加入缩略图刷新队列，后台抓取完成后将自动更新");
      invalidateLibrary();

      clearPollTimers();
      const baselineUpdatedAt = item.updated_at;
      const baselineThumbPath = item.thumbnail_path ?? "";
      let resolved = false;
      const delays = [1200, 3000, 6000];
      for (const delay of delays) {
        const timer = window.setTimeout(() => {
          if (resolved) return;
          void api
            .GET("/api/v1/items/{id}", {
              params: { path: { id: item.id } },
            })
            .then(({ data }) => {
              if (!data || resolved) return;
              if (
                data.updated_at !== baselineUpdatedAt ||
                (data.thumbnail_path ?? "") !== baselineThumbPath
              ) {
                resolved = true;
                clearPollTimers();
                setThumbFailedUrl(null);
                setFeedback("缩略图已更新");
                onUpdated(data);
                invalidateLibrary();
              }
            })
            .catch(() => {
              // ignore transient poll errors
            });
        }, delay);
        pollTimersRef.current.push(timer);
      }
    },
    onError: (err) => setErrorMsg(extractErrorDetail(err)),
  });

  const enrichMutation = useMutation({
    mutationFn: async () => {
      const { data, error } = await api.POST("/api/v1/ai/items/{id}/enrich", {
        params: { path: { id: item.id } },
        body: { force: true },
      });
      if (error || !data) throw error ?? new Error("生成中文用途摘要失败");
      return data;
    },
    onSuccess: (res) => {
      setErrorMsg("");
      if (res.result.status === "skipped_private") {
        setFeedback("该条目位于隐私文件夹，已跳过第三方 AI 处理。");
      } else if (res.result.status === "skipped_disabled") {
        setFeedback("AI 尚未启用或未配置主 API。");
      } else {
        setFeedback("已更新中文用途摘要与检索关键词");
      }
      setTimeout(() => setFeedback(""), 2600);
      onUpdated(res.item);
      invalidateLibrary();
    },
    onError: (err) => setErrorMsg(extractErrorDetail(err)),
  });

  const saveMutation = useMutation({
    mutationFn: async () => {
      const trimmedUrl = url.trim();
      if (!trimmedUrl) {
        throw new UrlFieldError("链接 URL 不能为空");
      }
      const urlChanged = trimmedUrl !== item.url;
      if (urlChanged) {
        let parsed: URL;
        try {
          parsed = new URL(trimmedUrl);
        } catch {
          throw new UrlFieldError("请输入有效的 http:// 或 https:// 链接");
        }
        if (parsed.protocol !== "http:" && parsed.protocol !== "https:") {
          throw new UrlFieldError("链接必须以 http:// 或 https:// 开头");
        }
      }

      const tagIds = selectedTags.map((t) => t.id).filter((id): id is string => Boolean(id));
      const tagNames = selectedTags.filter((t) => !t.id).map((t) => t.name);
      const { data, error, response } = await api.PATCH("/api/v1/items/{id}", {
        params: { path: { id: item.id } },
        body: {
          ...(urlChanged ? { url: trimmedUrl } : {}),
          title: title.trim() || item.title,
          folder_id: folderId ? folderId : null,
          note,
          tag_ids: tagIds,
          tag_names: tagNames,
        },
      });
      if (error || !data) {
        const detail = extractErrorDetail(error, "保存失败");
        if (response?.status === 409 || (urlChanged && response?.status === 422)) {
          throw new UrlFieldError(detail);
        }
        throw error ?? new Error(detail);
      }
      return data;
    },
    onSuccess: (updated) => {
      setErrorMsg("");
      setUrlError("");
      setTitleProbeNotice("");
      setTitleProbeError("");
      setUrl(updated.url);
      setFeedback("已保存更改");
      setTimeout(() => setFeedback(""), 2200);
      setSelectedTags(
        (updated.tags ?? []).map((t) => ({
          id: t.id,
          name: t.name,
          status: t.status,
          aliases: t.aliases ?? [],
        })),
      );
      onUpdated(updated);
      invalidateLibrary();
    },
    onError: (err) => {
      if (err instanceof UrlFieldError) {
        setUrlError(err.message);
        setErrorMsg("");
        return;
      }
      setUrlError("");
      setErrorMsg(extractErrorDetail(err));
    },
  });

  const softDeleteMutation = useMutation({
    mutationFn: async () => {
      const { error } = await api.DELETE("/api/v1/items/{id}", {
        params: { path: { id: item.id } },
      });
      if (error) throw error;
    },
    onSuccess: () => {
      invalidateLibrary();
      onRemoved();
    },
    onError: (err) => setErrorMsg(extractErrorDetail(err)),
  });

  const restoreMutation = useMutation({
    mutationFn: async () => {
      const { data, error } = await api.POST("/api/v1/items/{id}/restore", {
        params: { path: { id: item.id } },
      });
      if (error || !data) throw error ?? new Error("还原失败");
      return data;
    },
    onSuccess: () => {
      invalidateLibrary();
      onRemoved();
    },
    onError: (err) => setErrorMsg(extractErrorDetail(err)),
  });

  const purgeMutation = useMutation({
    mutationFn: async () => {
      const { error } = await api.DELETE("/api/v1/items/{id}/purge", {
        params: { path: { id: item.id } },
      });
      if (error) throw error;
    },
    onSuccess: () => {
      invalidateLibrary();
      onRemoved();
    },
    onError: (err) => setErrorMsg(extractErrorDetail(err)),
  });

  const handleShortcutSave = (e: KeyboardEvent) => {
    if ((e.metaKey || e.ctrlKey) && e.key.toLowerCase() === "s") {
      e.preventDefault();
      if (!isTrashed && !saveMutation.isPending) {
        saveMutation.mutate();
      }
    }
  };

  const readme = metaString(item.meta, "readme");
  const description = metaString(item.meta, "description") || metaString(item.meta, "bio");
  const uploader = metaString(item.meta, "uploader") || metaString(item.meta, "nickname");
  const duration = formatDuration(metaNumber(item.meta, "duration"));
  const stars = metaNumber(item.meta, "stars");
  const primaryLang = metaString(item.meta, "primary_language");
  const isArchived = metaBoolean(item.meta, "archived");
  const isInvalid = metaBoolean(item.meta, "is_invalid");

  return (
    <aside
      aria-label="条目详情"
      onKeyDown={handleShortcutSave}
      className="safe-bottom flex h-full w-full flex-col border-l border-zinc-200 bg-white lg:w-[420px] lg:shrink-0 dark:border-zinc-800 dark:bg-zinc-900"
    >
      <div className="flex h-13 shrink-0 items-center justify-between gap-2 border-b border-zinc-200 px-4 dark:border-zinc-800">
        <div className="flex min-w-0 items-center gap-1.5 text-xs">
          <span
            title={extractDomain(item.url)}
            className="truncate rounded bg-zinc-100 px-1.5 py-0.5 font-mono text-[11px] font-medium text-zinc-700 dark:bg-zinc-800 dark:text-zinc-200"
          >
            {extractDomain(item.url)}
          </span>
          <span className="shrink-0 rounded bg-zinc-100 px-1.5 py-0.5 text-zinc-600 dark:bg-zinc-800 dark:text-zinc-300">
            {kindLabel(item.kind)}
          </span>
          {isTrashed && (
            <span className="shrink-0 rounded bg-red-50 px-1.5 py-0.5 text-[11px] text-red-600 dark:bg-red-950/50 dark:text-red-300">
              回收站
            </span>
          )}
        </div>
        <div className="flex shrink-0 items-center gap-1">
          {href && (
            <a
              href={href}
              target="_blank"
              rel="noopener noreferrer"
              onClick={() => triggerMissingThumbnailRefresh(item)}
              title="在新标签页打开原始链接"
              className="inline-flex items-center gap-1 rounded-md border border-zinc-200 px-2 py-1 text-[11px] text-zinc-600 transition hover:bg-zinc-50 hover:text-zinc-900 dark:border-zinc-700 dark:text-zinc-300 dark:hover:bg-zinc-800"
            >
              <ExternalLink className="h-3 w-3" />
              访问
            </a>
          )}
          <button
            type="button"
            onClick={onClose}
            aria-label="关闭详情抽屉"
            className="rounded-md p-1 text-zinc-400 transition hover:bg-zinc-100 hover:text-zinc-700 dark:hover:bg-zinc-800 dark:hover:text-zinc-200"
          >
            <X className="h-4 w-4" />
          </button>
        </div>
      </div>

      <div className="flex-1 space-y-4 overflow-y-auto p-4">
        {item.thumbnail_path && !thumbFailed ? (
          <div className="overflow-hidden rounded-lg border border-zinc-200 bg-zinc-100 dark:border-zinc-800 dark:bg-zinc-950">
            {isIconThumb ? (
              <div className="flex h-28 w-full items-center justify-center bg-zinc-50 dark:bg-zinc-950">
                <div className="flex h-14 w-14 items-center justify-center rounded-xl border border-zinc-200/80 bg-white p-2.5 shadow-2xs dark:border-zinc-800 dark:bg-zinc-900">
                  <img
                    src={thumbUrl}
                    alt=""
                    onError={() => setThumbFailedUrl(thumbUrl)}
                    className="max-h-full max-w-full object-contain"
                  />
                </div>
              </div>
            ) : (
              <img
                src={thumbUrl}
                alt=""
                onError={() => setThumbFailedUrl(thumbUrl)}
                className="aspect-video w-full object-cover"
              />
            )}
            {!isTrashed && (
              <div className="flex items-center justify-between border-t border-zinc-200/80 bg-white px-3 py-1.5 dark:border-zinc-800 dark:bg-zinc-900">
                <span className="inline-flex items-center gap-1 text-[11px] text-zinc-500 dark:text-zinc-400">
                  <ImageIcon className="h-3 w-3" />
                  {isIconThumb ? "站点图标" : "本地封面"}
                </span>
                <button
                  type="button"
                  disabled={refreshThumbnailMutation.isPending}
                  onClick={() => refreshThumbnailMutation.mutate()}
                  className="inline-flex items-center gap-1 rounded-md border border-zinc-200 bg-white px-2 py-0.5 text-[11px] font-medium text-zinc-700 transition hover:bg-zinc-100 disabled:opacity-50 dark:border-zinc-700 dark:bg-zinc-900 dark:text-zinc-200 dark:hover:bg-zinc-800"
                >
                  <RefreshCw
                    className={`h-3 w-3 ${refreshThumbnailMutation.isPending ? "animate-spin" : ""}`}
                  />
                  {refreshThumbnailMutation.isPending ? "刷新中…" : "刷新缩略图"}
                </button>
              </div>
            )}
          </div>
        ) : (
          !isTrashed && (
            <div className="flex items-center justify-between rounded-lg border border-dashed border-zinc-200 bg-zinc-50/70 px-3 py-2 dark:border-zinc-800 dark:bg-zinc-950/60">
              <span className="inline-flex items-center gap-1.5 text-[11px] text-zinc-500 dark:text-zinc-400">
                <ImageIcon className="h-3.5 w-3.5 text-zinc-400" />
                暂无本地缩略图
              </span>
              <button
                type="button"
                disabled={refreshThumbnailMutation.isPending}
                onClick={() => refreshThumbnailMutation.mutate()}
                className="inline-flex items-center gap-1 rounded-md border border-zinc-200 bg-white px-2 py-0.5 text-[11px] font-medium text-zinc-700 transition hover:bg-zinc-100 disabled:opacity-50 dark:border-zinc-700 dark:bg-zinc-900 dark:text-zinc-200 dark:hover:bg-zinc-800"
              >
                <RefreshCw
                  className={`h-3 w-3 ${refreshThumbnailMutation.isPending ? "animate-spin" : ""}`}
                />
                {refreshThumbnailMutation.isPending ? "刷新中…" : "刷新缩略图"}
              </button>
            </div>
          )
        )}

        <div>
          <div className="mb-1 flex items-center justify-between gap-2">
            <label
              htmlFor="detail-title"
              className="block text-[11px] font-medium text-zinc-500 dark:text-zinc-400"
            >
              自定义标题
            </label>
            {!isTrashed && (
              <button
                type="button"
                disabled={refreshTitleMutation.isPending || !(url.trim() || item.url)}
                onClick={() => refreshTitleMutation.mutate()}
                className="inline-flex items-center gap-1 rounded-md border border-zinc-200 bg-white px-2 py-0.5 text-[11px] font-medium text-zinc-700 transition hover:bg-zinc-100 disabled:opacity-50 dark:border-zinc-700 dark:bg-zinc-900 dark:text-zinc-200 dark:hover:bg-zinc-800"
              >
                <RefreshCw
                  className={`h-3 w-3 ${refreshTitleMutation.isPending ? "animate-spin" : ""}`}
                />
                {refreshTitleMutation.isPending ? "获取中…" : "刷新标题"}
              </button>
            )}
          </div>
          <input
            id="detail-title"
            type="text"
            disabled={isTrashed}
            value={title}
            onChange={(e) => {
              setTitle(e.target.value);
              if (titleProbeNotice) setTitleProbeNotice("");
              if (titleProbeError) setTitleProbeError("");
            }}
            className="w-full rounded-lg border border-zinc-200 bg-transparent px-3 py-1.5 text-sm font-medium text-zinc-900 outline-none focus:border-zinc-500 disabled:opacity-60 dark:border-zinc-800 dark:text-zinc-100"
          />
          {titleProbeNotice && (
            <p className="mt-1 text-[11px] text-emerald-600 dark:text-emerald-400">
              {titleProbeNotice}
            </p>
          )}
          {titleProbeError && (
            <p role="alert" className="mt-1 text-[11px] text-amber-600 dark:text-amber-400">
              {titleProbeError}
            </p>
          )}
          {item.original_title && item.original_title !== title && (
            <p className="mt-1 truncate text-[11px] text-zinc-400" title={item.original_title}>
              原标题：{item.original_title}
            </p>
          )}
        </div>

        <div>
          <div className="mb-1 flex items-center justify-between gap-2">
            <label
              htmlFor="detail-url"
              className="text-[11px] font-medium text-zinc-500 dark:text-zinc-400"
            >
              链接 URL
            </label>
            {href && (
              <a
                href={href}
                target="_blank"
                rel="noopener noreferrer"
                onClick={() => triggerMissingThumbnailRefresh(item)}
                title="在新标签页打开当前已保存的链接"
                className="inline-flex items-center gap-0.5 text-[11px] text-zinc-400 transition hover:text-zinc-700 dark:hover:text-zinc-200"
              >
                <ExternalLink className="h-3 w-3" />
                打开
              </a>
            )}
          </div>
          <input
            id="detail-url"
            type="url"
            disabled={isTrashed}
            value={url}
            onChange={(e) => {
              setUrl(e.target.value);
              if (urlError) setUrlError("");
            }}
            placeholder="https://example.com/..."
            aria-invalid={Boolean(urlError)}
            aria-describedby={urlError ? "detail-url-error" : undefined}
            className={`w-full rounded-lg border bg-transparent px-3 py-1.5 font-mono text-xs text-zinc-900 outline-none disabled:opacity-60 dark:text-zinc-100 ${
              urlError
                ? "border-red-400 focus:border-red-500 dark:border-red-700 dark:focus:border-red-500"
                : "border-zinc-200 focus:border-zinc-500 dark:border-zinc-800"
            }`}
          />
          {urlError && (
            <p
              id="detail-url-error"
              role="alert"
              className="mt-1 text-[11px] text-red-600 dark:text-red-400"
            >
              {urlError}
            </p>
          )}
        </div>

        {(uploader || duration || stars !== undefined || primaryLang || isArchived || isInvalid) && (
          <div className="flex flex-wrap items-center gap-2 rounded-lg border border-zinc-200/80 bg-zinc-50/80 px-3 py-2 text-[11px] text-zinc-600 dark:border-zinc-800 dark:bg-zinc-950 dark:text-zinc-400">
            {uploader && <span>创作者：{uploader}</span>}
            {duration && <span className="font-mono tabular-nums">时长：{duration}</span>}
            {primaryLang && <span className="font-mono">{primaryLang}</span>}
            {stars !== undefined && (
              <span className="inline-flex items-center gap-1 font-mono tabular-nums">
                <Star className="h-3 w-3" />
                {formatCompactNumber(stars)}
              </span>
            )}
            {isArchived && <span className="text-amber-600 dark:text-amber-400">已归档</span>}
            {isInvalid && <span className="text-red-600 dark:text-red-400">原视频已失效</span>}
          </div>
        )}

        <div>
          <label
            htmlFor="detail-folder"
            className="mb-1 block text-[11px] font-medium text-zinc-500 dark:text-zinc-400"
          >
            所属文件夹
          </label>
          <select
            id="detail-folder"
            disabled={isTrashed}
            value={folderId}
            onChange={(e) => setFolderId(e.target.value)}
            className="w-full rounded-lg border border-zinc-200 bg-white px-3 py-1.5 text-xs outline-none focus:border-zinc-500 disabled:opacity-60 dark:border-zinc-800 dark:bg-zinc-950"
          >
            <option value="">收件箱 (Inbox)</option>
            {folderOptions.map((f) => (
              <option key={f.id} value={f.id}>
                {f.path}
              </option>
            ))}
          </select>
        </div>

        <div>
          <label
            htmlFor="detail-tags"
            className="mb-1 block text-[11px] font-medium text-zinc-500 dark:text-zinc-400"
          >
            标签（虚线为草稿标签，输入新词回车即创建）
          </label>
          <TagInput
            inputId="detail-tags"
            allTags={allTags}
            selected={selectedTags}
            onChange={setSelectedTags}
            disabled={isTrashed}
          />
        </div>

        <div>
          <div className="mb-1.5 flex items-center justify-between">
            <label
              htmlFor="detail-note"
              className="text-[11px] font-medium text-zinc-500 dark:text-zinc-400"
            >
              个人笔记（Markdown，重构与导入永不覆盖）
            </label>
            <div className="inline-flex rounded-md border border-zinc-200 p-0.5 text-[10px] dark:border-zinc-800">
              <button
                type="button"
                onClick={() => setNoteMode("edit")}
                className={`rounded px-2 py-0.5 ${
                  noteMode === "edit"
                    ? "bg-zinc-900 text-white dark:bg-zinc-100 dark:text-zinc-900"
                    : "text-zinc-500"
                }`}
              >
                编辑
              </button>
              <button
                type="button"
                onClick={() => setNoteMode("preview")}
                className={`rounded px-2 py-0.5 ${
                  noteMode === "preview"
                    ? "bg-zinc-900 text-white dark:bg-zinc-100 dark:text-zinc-900"
                    : "text-zinc-500"
                }`}
              >
                预览
              </button>
            </div>
          </div>

          {noteMode === "edit" ? (
            <textarea
              id="detail-note"
              rows={7}
              disabled={isTrashed}
              value={note}
              onChange={(e) => setNote(e.target.value)}
              placeholder="记录收藏理由、视频分 P / 时间点或备忘…"
              className="w-full resize-y rounded-lg border border-zinc-200 bg-transparent px-3 py-2 font-mono text-xs leading-relaxed outline-none focus:border-zinc-500 disabled:opacity-60 dark:border-zinc-800"
            />
          ) : (
            <div className="min-h-36 rounded-lg border border-zinc-200 bg-zinc-50/60 p-3 dark:border-zinc-800 dark:bg-zinc-950/60">
              <MarkdownView content={note} emptyText="尚未填写个人笔记" />
            </div>
          )}
        </div>

        {(item.ai_summary || item.keywords || (!isTrashed && (aiConfigured || effectiveFolderPrivate))) && (
          <div className="space-y-2 rounded-lg border border-zinc-200/90 bg-zinc-50/70 p-3 text-xs dark:border-zinc-800 dark:bg-zinc-950/70">
            <div className="flex items-center justify-between gap-2">
              <span className="inline-flex items-center gap-1.5 text-[11px] font-medium text-zinc-600 dark:text-zinc-300">
                <Sparkles className="h-3.5 w-3.5 text-zinc-400" />
                AI 中文用途摘要
              </span>
              {!isTrashed && effectiveFolderPrivate ? (
                <span className="inline-flex items-center gap-1 text-[10px] text-zinc-400">
                  <Lock className="h-3 w-3" />
                  隐私文件夹 · 不发给第三方 AI
                </span>
              ) : (
                !isTrashed &&
                aiConfigured && (
                  <button
                    type="button"
                    disabled={enrichMutation.isPending}
                    onClick={() => enrichMutation.mutate()}
                    className="rounded-md border border-zinc-200 bg-white px-2 py-0.5 text-[11px] font-medium text-zinc-700 transition hover:bg-zinc-100 disabled:opacity-50 dark:border-zinc-700 dark:bg-zinc-900 dark:text-zinc-200 dark:hover:bg-zinc-800"
                  >
                    {enrichMutation.isPending
                      ? "生成中…"
                      : item.ai_summary
                        ? "重新生成摘要"
                        : "生成中文摘要"}
                  </button>
                )
              )}
            </div>
            {item.ai_summary ? (
              <p className="leading-relaxed text-zinc-700 dark:text-zinc-300">{item.ai_summary}</p>
            ) : (
              !effectiveFolderPrivate &&
              aiConfigured && (
                <p className="text-[11px] text-zinc-400">
                  尚未生成中文用途摘要；点击右上角可立即生成以强化中文检索召回。
                </p>
              )
            )}
            {item.keywords && (
              <div>
                <div className="text-[10px] text-zinc-400">检索关键词（仅用于搜索召回，不入标签表）</div>
                <p className="mt-0.5 font-mono text-[11px] text-zinc-600 dark:text-zinc-400">
                  {item.keywords}
                </p>
              </div>
            )}
          </div>
        )}

        {(description || readme) && (
          <div className="rounded-lg border border-zinc-200 dark:border-zinc-800">
            <button
              type="button"
              onClick={() => setMetaOpen((v) => !v)}
              className="flex w-full items-center justify-between px-3 py-2 text-xs font-medium text-zinc-600 dark:text-zinc-300"
            >
              <span>平台元数据与 README 摘录</span>
              {metaOpen ? <ChevronDown className="h-3.5 w-3.5" /> : <ChevronRight className="h-3.5 w-3.5" />}
            </button>
            {metaOpen && (
              <div className="space-y-2.5 border-t border-zinc-100 px-3 py-2.5 text-xs dark:border-zinc-800">
                {description && (
                  <div>
                    <div className="text-[10px] font-medium text-zinc-400">简介</div>
                    <p className="mt-0.5 whitespace-pre-wrap text-zinc-600 dark:text-zinc-400">
                      {description}
                    </p>
                  </div>
                )}
                {readme && (
                  <div>
                    <div className="text-[10px] font-medium text-zinc-400">截断 README（≤ 16KB）</div>
                    <pre className="mt-1 max-h-56 overflow-auto rounded-md border border-zinc-200 bg-zinc-50 p-2 font-mono text-[11px] whitespace-pre-wrap text-zinc-700 dark:border-zinc-800 dark:bg-zinc-950 dark:text-zinc-300">
                      {readme}
                    </pre>
                  </div>
                )}
              </div>
            )}
          </div>
        )}

        <div className="space-y-1 border-t border-zinc-100 pt-3 font-mono text-[10px] text-zinc-400 dark:border-zinc-800">
          <div className="truncate">ID: {item.id}</div>
          <div className="truncate">Key: {item.canonical_key}</div>
          <div className="truncate">
            Platform: {item.platform} · Kind: {item.kind}
          </div>
          <div>
            收录：{formatDateTime(item.created_at)} · 渠道：{item.capture_channel}
          </div>
          {item.source_created_at && <div>原平台时间：{formatDateTime(item.source_created_at)}</div>}
        </div>
      </div>

      <div className="shrink-0 space-y-2 border-t border-zinc-200 bg-zinc-50/70 p-3.5 dark:border-zinc-800 dark:bg-zinc-950/70">
        {errorMsg && (
          <p role="alert" className="text-xs text-red-600 dark:text-red-400">
            {errorMsg}
          </p>
        )}
        {!errorMsg && urlError && (
          <p className="text-xs text-red-600 dark:text-red-400">
            链接 URL 校验未通过，请查看上方提示
          </p>
        )}
        {feedback && <p className="text-xs text-emerald-600 dark:text-emerald-400">{feedback}</p>}

        {isTrashed ? (
          <div className="space-y-2">
            {confirmPurge ? (
              <div className="rounded-lg border border-red-300 bg-red-50/80 p-2.5 text-xs dark:border-red-900 dark:bg-red-950/40">
                <p className="font-medium text-red-800 dark:text-red-200">
                  确认彻底清除？将同时写入墓碑，阻止后续平台查漏补缺重新导入。
                </p>
                <div className="mt-2 flex justify-end gap-2">
                  <button
                    type="button"
                    onClick={() => setConfirmPurge(false)}
                    className="rounded-md border border-zinc-200 bg-white px-2.5 py-1 text-xs text-zinc-700 dark:border-zinc-700 dark:bg-zinc-900 dark:text-zinc-300"
                  >
                    取消
                  </button>
                  <button
                    type="button"
                    disabled={purgeMutation.isPending}
                    onClick={() => purgeMutation.mutate()}
                    className="rounded-md bg-red-600 px-2.5 py-1 text-xs font-medium text-white hover:bg-red-700 disabled:opacity-50"
                  >
                    {purgeMutation.isPending ? "清除中…" : "确认彻底清除"}
                  </button>
                </div>
              </div>
            ) : (
              <div className="flex items-center justify-between gap-2">
                <button
                  type="button"
                  disabled={restoreMutation.isPending}
                  onClick={() => restoreMutation.mutate()}
                  className="inline-flex flex-1 items-center justify-center gap-1.5 rounded-lg bg-zinc-900 px-3 py-1.5 text-xs font-medium text-white transition hover:bg-zinc-800 dark:bg-zinc-100 dark:text-zinc-900"
                >
                  <RotateCcw className="h-3.5 w-3.5" />
                  还原条目
                </button>
                <button
                  type="button"
                  onClick={() => setConfirmPurge(true)}
                  className="inline-flex items-center gap-1.5 rounded-lg border border-red-200 px-3 py-1.5 text-xs font-medium text-red-600 transition hover:bg-red-50 dark:border-red-900 dark:text-red-400 dark:hover:bg-red-950/40"
                >
                  <Trash2 className="h-3.5 w-3.5" />
                  彻底清除
                </button>
              </div>
            )}
          </div>
        ) : (
          <div className="flex items-center justify-between gap-2">
            <button
              type="button"
              disabled={softDeleteMutation.isPending}
              onClick={() => softDeleteMutation.mutate()}
              className="inline-flex items-center gap-1.5 rounded-lg border border-zinc-200 px-3 py-1.5 text-xs text-zinc-600 transition hover:border-red-300 hover:bg-red-50 hover:text-red-600 dark:border-zinc-800 dark:text-zinc-400 dark:hover:border-red-900 dark:hover:bg-red-950/40 dark:hover:text-red-400"
            >
              <Trash2 className="h-3.5 w-3.5" />
              移入回收站
            </button>
            <button
              type="button"
              disabled={saveMutation.isPending}
              onClick={() => saveMutation.mutate()}
              className="inline-flex items-center gap-1.5 rounded-lg bg-zinc-900 px-3.5 py-1.5 text-xs font-medium text-white transition hover:bg-zinc-800 disabled:opacity-50 dark:bg-zinc-100 dark:text-zinc-900 dark:hover:bg-zinc-200"
            >
              <Save className="h-3.5 w-3.5" />
              {saveMutation.isPending ? "保存中…" : "保存更改"}
            </button>
          </div>
        )}
      </div>
    </aside>
  );
}
