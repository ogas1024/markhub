import { useEffect, useMemo, useRef, useState, type FormEvent } from "react";
import { useMutation, useQueryClient } from "@tanstack/react-query";
import {
  AlertTriangle,
  Check,
  CheckCircle2,
  Folder,
  Link2,
  Lock,
  RefreshCw,
  Sparkles,
  X,
} from "lucide-react";
import { api, extractErrorDetail } from "../api/client";
import {
  extractDomain,
  kindLabel,
  type FlatFolderOption,
} from "../lib/format";
import type {
  AIRecommendOutput,
  AITagSuggestionDTO,
  CheckURLOutput,
  ItemDTO,
  ProbeTitleOutput,
  TagDTO,
} from "../lib/types";
import { TagInput, type SelectedTagChip } from "./TagInput";

export function QuickSaveModal({
  defaultFolderId,
  initialUrl,
  initialTitle,
  initialNote,
  bannerNotice,
  folderOptions,
  allTags,
  aiRecommendEnabled = false,
  onClose,
  onSaved,
  onOpenExisting,
}: {
  defaultFolderId?: string;
  initialUrl?: string;
  initialTitle?: string;
  initialNote?: string;
  bannerNotice?: string;
  folderOptions: FlatFolderOption[];
  allTags: TagDTO[];
  aiRecommendEnabled?: boolean;
  onClose: () => void;
  onSaved?: (item: ItemDTO) => void;
  onOpenExisting?: (item: ItemDTO) => void;
}) {
  const qc = useQueryClient();
  const [url, setUrl] = useState(initialUrl ?? "");
  const [title, setTitle] = useState(initialTitle ?? "");
  const [folderId, setFolderId] = useState(defaultFolderId ?? "");
  const [selectedTags, setSelectedTags] = useState<SelectedTagChip[]>([]);
  const [note, setNote] = useState(initialNote ?? "");
  const [checkResult, setCheckResult] = useState<CheckURLOutput | null>(null);
  const [aiSuggestion, setAiSuggestion] = useState<AIRecommendOutput | null>(null);
  const [errorMsg, setErrorMsg] = useState("");
  const [feedback, setFeedback] = useState("");
  const lastRecommendedKeyRef = useRef("");
  const recommendSeqRef = useRef(0);
  const probeSeqRef = useRef(0);
  const lastProbedUrlRef = useRef("");
  const titleRef = useRef(initialTitle ?? "");
  const folderIdRef = useRef(defaultFolderId ?? "");
  const userEditedTitleRef = useRef(Boolean((initialTitle ?? "").trim()));
  const initCheckedRef = useRef(false);

  const selectedFolderOption = useMemo(
    () => folderOptions.find((f) => f.id === folderId),
    [folderOptions, folderId],
  );
  const isPrivateTarget = Boolean(selectedFolderOption?.isPrivate);

  const tagsById = useMemo(() => {
    const map = new Map<string, TagDTO>();
    for (const t of allTags) {
      map.set(t.id, t);
    }
    return map;
  }, [allTags]);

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

  const probeTitleMutation = useMutation({
    mutationFn: async (params: { seq: number; url: string }) => {
      const { data, error } = await api.POST("/api/v1/items/probe-title", {
        body: { url: params.url },
      });
      if (error || !data) {
        return { seq: params.seq, url: params.url, data: null as ProbeTitleOutput | null };
      }
      return { seq: params.seq, url: params.url, data };
    },
    onSuccess: ({ seq, url: probedUrl, data }) => {
      if (seq !== probeSeqRef.current) return;
      if (!data?.available || !data.title) return;
      if (userEditedTitleRef.current || titleRef.current.trim() !== "") return;
      titleRef.current = data.title;
      setTitle(data.title);
      requestAIRecommendation(probedUrl, data.title, folderIdRef.current);
    },
  });

  const recommendMutation = useMutation({
    mutationFn: async (params: {
      seq: number;
      url: string;
      title: string;
      folderId: string;
    }) => {
      const { data, error } = await api.POST("/api/v1/ai/recommend", {
        body: {
          url: params.url,
          ...(params.title ? { title: params.title } : {}),
          ...(params.folderId ? { folder_id: params.folderId } : {}),
        },
      });
      if (error || !data) return { seq: params.seq, data: null as AIRecommendOutput | null };
      return { seq: params.seq, data };
    },
    onSuccess: ({ seq, data }) => {
      if (seq !== recommendSeqRef.current) return;
      if (data?.available) {
        setAiSuggestion(data);
      } else {
        // Silent graceful degradation when AI is off, unconfigured, private, or unreachable (A10).
        setAiSuggestion(null);
      }
    },
    onError: () => {
      setAiSuggestion(null);
    },
  });

  const saveMutation = useMutation({
    mutationFn: async (opts?: { appendHint?: boolean }) => {
      const tagIds = selectedTags.map((t) => t.id).filter((id): id is string => Boolean(id));
      const tagNames = selectedTags.filter((t) => !t.id).map((t) => t.name);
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
      void qc.invalidateQueries({ queryKey: ["ai-status"] });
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

  const requestAIRecommendation = (rawUrl: string, rawTitle: string, targetFolderId: string, force = false) => {
    if (!aiRecommendEnabled) return;
    const cleanUrl = rawUrl.trim();
    if (!cleanUrl || (!cleanUrl.startsWith("http://") && !cleanUrl.startsWith("https://"))) {
      setAiSuggestion(null);
      return;
    }
    const targetFolder = folderOptions.find((f) => f.id === targetFolderId);
    if (targetFolder?.isPrivate) {
      setAiSuggestion(null);
      return;
    }
    const key = `${cleanUrl}|${rawTitle.trim()}`;
    if (!force && lastRecommendedKeyRef.current === key) {
      return;
    }
    lastRecommendedKeyRef.current = key;
    const seq = ++recommendSeqRef.current;
    recommendMutation.mutate({
      seq,
      url: cleanUrl,
      title: rawTitle.trim(),
      folderId: targetFolderId,
    });
  };

  const triggerTitleProbe = (cleanUrl: string) => {
    if (userEditedTitleRef.current || titleRef.current.trim() !== "") {
      return;
    }
    if (lastProbedUrlRef.current === cleanUrl) {
      return;
    }
    lastProbedUrlRef.current = cleanUrl;
    const seq = ++probeSeqRef.current;
    probeTitleMutation.mutate({ seq, url: cleanUrl });
  };

  const triggerCheck = () => {
    const clean = url.trim();
    if (!clean || (!clean.startsWith("http://") && !clean.startsWith("https://"))) {
      setCheckResult(null);
      setAiSuggestion(null);
      return;
    }
    checkMutation.mutate(clean);
    triggerTitleProbe(clean);
    requestAIRecommendation(clean, titleRef.current, folderIdRef.current);
  };

  useEffect(() => {
    if (initCheckedRef.current) return;
    initCheckedRef.current = true;
    const clean = (initialUrl ?? "").trim();
    if (clean && (clean.startsWith("http://") || clean.startsWith("https://"))) {
      checkMutation.mutate(clean);
      const cleanTitle = (initialTitle ?? "").trim();
      if (!cleanTitle) {
        lastProbedUrlRef.current = clean;
        const probeSeq = ++probeSeqRef.current;
        probeTitleMutation.mutate({ seq: probeSeq, url: clean });
      }
      if (aiRecommendEnabled) {
        const targetFolder = folderOptions.find((f) => f.id === (defaultFolderId ?? ""));
        if (!targetFolder?.isPrivate) {
          lastRecommendedKeyRef.current = `${clean}|${cleanTitle}`;
          const seq = ++recommendSeqRef.current;
          recommendMutation.mutate({
            seq,
            url: clean,
            title: cleanTitle,
            folderId: defaultFolderId ?? "",
          });
        }
      }
    }
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);

  const toggleSuggestedTag = (suggestion: AITagSuggestionDTO) => {
    const exists = selectedTags.some((t) => t.id === suggestion.id);
    if (exists) {
      setSelectedTags(selectedTags.filter((t) => t.id !== suggestion.id));
      return;
    }
    const full = tagsById.get(suggestion.id);
    setSelectedTags([
      ...selectedTags,
      {
        id: suggestion.id,
        name: full?.name ?? suggestion.name,
        status: "formal",
        aliases: full?.aliases ?? [],
      },
    ]);
  };

  const acceptAllSuggestions = () => {
    if (!aiSuggestion) return;
    if (aiSuggestion.folder?.id) {
      setFolderId(aiSuggestion.folder.id);
    }
    const suggestedTags = aiSuggestion.tags ?? [];
    if (suggestedTags.length > 0) {
      const next = [...selectedTags];
      for (const s of suggestedTags) {
        if (next.some((t) => t.id === s.id)) continue;
        const full = tagsById.get(s.id);
        next.push({
          id: s.id,
          name: full?.name ?? s.name,
          status: "formal",
          aliases: full?.aliases ?? [],
        });
      }
      setSelectedTags(next);
    }
  };

  const handleSubmit = (e: FormEvent) => {
    e.preventDefault();
    if (!url.trim()) return;
    setErrorMsg("");
    saveMutation.mutate({});
  };

  const suggestedTags = aiSuggestion?.tags ?? [];
  const hasSuggestions = Boolean(
    aiSuggestion?.available && (aiSuggestion.folder || suggestedTags.length > 0),
  );

  return (
    <div
      className="fixed inset-0 z-50 flex items-center justify-center bg-zinc-950/40 p-3 sm:p-4 backdrop-blur-[1px]"
      onClick={onClose}
    >
      <div
        role="dialog"
        aria-modal="true"
        aria-label="保存新链接"
        className="max-h-[92dvh] w-full max-w-lg overflow-y-auto rounded-xl border border-zinc-200 bg-white p-4 sm:p-5 shadow-xl dark:border-zinc-800 dark:bg-zinc-900"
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

        {bannerNotice && (
          <div className="mb-3 rounded-lg border border-zinc-200 bg-zinc-50 px-3 py-2 text-xs text-zinc-600 dark:border-zinc-800 dark:bg-zinc-950 dark:text-zinc-300">
            {bannerNotice}
          </div>
        )}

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
              onChange={(e) => {
                const nextUrl = e.target.value;
                setUrl(nextUrl);
                if (nextUrl.trim() !== lastProbedUrlRef.current && titleRef.current.trim() === "") {
                  userEditedTitleRef.current = false;
                }
              }}
              onBlur={triggerCheck}
              className="w-full rounded-lg border border-zinc-200 bg-transparent px-3 py-2 font-mono text-xs outline-none focus:border-zinc-500 dark:border-zinc-800"
            />
            {checkResult && (
              <div className="mt-2 flex flex-wrap items-center gap-1.5 text-[11px] text-zinc-500">
                <span className="rounded bg-zinc-100 px-1.5 py-0.5 font-mono text-[11px] font-medium text-zinc-700 dark:bg-zinc-800 dark:text-zinc-300">
                  {extractDomain(checkResult.normalized_url || url)}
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

          {aiRecommendEnabled && isPrivateTarget && (
            <div className="flex items-center gap-1.5 rounded-lg border border-zinc-200 bg-zinc-50/70 px-3 py-2 text-[11px] text-zinc-500 dark:border-zinc-800 dark:bg-zinc-950 dark:text-zinc-400">
              <Lock className="h-3.5 w-3.5 shrink-0" />
              <span>已选隐私文件夹，不会向第三方 AI 发送推荐请求。</span>
            </div>
          )}

          {aiRecommendEnabled && !isPrivateTarget && recommendMutation.isPending && (
            <div className="flex items-center gap-1.5 rounded-lg border border-zinc-200 bg-zinc-50/60 px-3 py-2 text-[11px] text-zinc-500 dark:border-zinc-800 dark:bg-zinc-950/60 dark:text-zinc-400">
              <Sparkles className="h-3.5 w-3.5 animate-pulse" />
              <span>AI 正在推荐文件夹与已有正式标签…</span>
            </div>
          )}

          {aiRecommendEnabled && !isPrivateTarget && !recommendMutation.isPending && hasSuggestions && aiSuggestion && (
            <div
              aria-label="AI 归类推荐"
              className="space-y-2 rounded-lg border border-zinc-200 bg-zinc-50/80 p-3 text-xs dark:border-zinc-800 dark:bg-zinc-950/70"
            >
              <div className="flex items-center justify-between gap-2">
                <div className="flex items-center gap-1.5 text-[11px] font-medium text-zinc-700 dark:text-zinc-300">
                  <Sparkles className="h-3.5 w-3.5 text-zinc-500" />
                  <span>AI 推荐（仅限已有文件夹与正式标签）</span>
                  {aiSuggestion.model_used && (
                    <span className="font-mono text-[10px] font-normal text-zinc-400">
                      {aiSuggestion.model_used}
                    </span>
                  )}
                </div>
                <div className="flex items-center gap-1.5">
                  <button
                    type="button"
                    onClick={acceptAllSuggestions}
                    className="rounded-md border border-zinc-300 bg-white px-2 py-0.5 text-[11px] font-medium text-zinc-700 transition hover:bg-zinc-100 dark:border-zinc-700 dark:bg-zinc-900 dark:text-zinc-200 dark:hover:bg-zinc-800"
                  >
                    全部采纳
                  </button>
                  <button
                    type="button"
                    title="重新推荐"
                    aria-label="重新获取 AI 推荐"
                    onClick={() => requestAIRecommendation(url, title, folderId, true)}
                    className="rounded p-1 text-zinc-400 transition hover:bg-zinc-200/70 hover:text-zinc-700 dark:hover:bg-zinc-800 dark:hover:text-zinc-200"
                  >
                    <RefreshCw className="h-3 w-3" />
                  </button>
                </div>
              </div>

              {aiSuggestion.folder && (
                <div className="flex flex-wrap items-center gap-1.5">
                  <span className="text-[11px] text-zinc-500">文件夹：</span>
                  <button
                    type="button"
                    onClick={() => setFolderId(aiSuggestion.folder!.id)}
                    className={`inline-flex items-center gap-1 rounded-md border px-2 py-0.5 text-[11px] transition ${
                      folderId === aiSuggestion.folder.id
                        ? "border-zinc-900 bg-zinc-900 font-medium text-white dark:border-zinc-100 dark:bg-zinc-100 dark:text-zinc-900"
                        : "border-zinc-200 bg-white text-zinc-700 hover:border-zinc-400 dark:border-zinc-700 dark:bg-zinc-900 dark:text-zinc-200"
                    }`}
                  >
                    {folderId === aiSuggestion.folder.id ? (
                      <Check className="h-3 w-3" />
                    ) : (
                      <Folder className="h-3 w-3 text-zinc-400" />
                    )}
                    <span>{aiSuggestion.folder.path}</span>
                  </button>
                  {aiSuggestion.folder.reason && (
                    <span className="text-[11px] text-zinc-400">{aiSuggestion.folder.reason}</span>
                  )}
                </div>
              )}

              {suggestedTags.length > 0 && (
                <div className="flex flex-wrap items-center gap-1.5">
                  <span className="text-[11px] text-zinc-500">正式标签：</span>
                  {suggestedTags.map((t) => {
                    const picked = selectedTags.some((s) => s.id === t.id);
                    return (
                      <button
                        key={t.id}
                        type="button"
                        title={t.name}
                        onClick={() => toggleSuggestedTag(t)}
                        className={`inline-flex items-center gap-1 rounded-md border px-2 py-0.5 font-mono text-[11px] transition ${
                          picked
                            ? "border-zinc-900 bg-zinc-900 font-medium text-white dark:border-zinc-100 dark:bg-zinc-100 dark:text-zinc-900"
                            : "border-zinc-200 bg-white text-zinc-700 hover:border-zinc-400 dark:border-zinc-700 dark:bg-zinc-900 dark:text-zinc-200"
                        }`}
                      >
                        {picked && <Check className="h-3 w-3" />}
                        <span>#{t.name}</span>
                      </button>
                    );
                  })}
                </div>
              )}
            </div>
          )}

          <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
            <div>
              <div className="mb-1.5 flex items-center justify-between gap-2">
                <label htmlFor="quick-save-title" className="block text-xs font-medium text-zinc-600 dark:text-zinc-400">
                  标题（可选）
                </label>
                {probeTitleMutation.isPending && (
                  <span className="inline-flex items-center gap-1 text-[10px] text-zinc-400">
                    <RefreshCw className="h-2.5 w-2.5 animate-spin" />
                    正在获取标题…
                  </span>
                )}
              </div>
              <input
                id="quick-save-title"
                type="text"
                placeholder="留空自动获取网页标题"
                value={title}
                onChange={(e) => {
                  const next = e.target.value;
                  titleRef.current = next;
                  userEditedTitleRef.current = true;
                  setTitle(next);
                }}
                onBlur={() => {
                  if (url.trim() && titleRef.current.trim()) {
                    requestAIRecommendation(url, titleRef.current, folderIdRef.current);
                  }
                }}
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
                onChange={(e) => {
                  const nextId = e.target.value;
                  folderIdRef.current = nextId;
                  setFolderId(nextId);
                  const nextOpt = folderOptions.find((f) => f.id === nextId);
                  if (nextOpt?.isPrivate) {
                    setAiSuggestion(null);
                  }
                }}
                className="w-full rounded-lg border border-zinc-200 bg-white px-3 py-1.5 text-xs outline-none focus:border-zinc-500 dark:border-zinc-800 dark:bg-zinc-950"
              >
                <option value="">收件箱 (Inbox)</option>
                {folderOptions.map((f) => (
                  <option key={f.id} value={f.id}>
                    {f.isPrivate ? `${f.path}（隐私）` : f.path}
                  </option>
                ))}
              </select>
            </div>
          </div>

          <div>
            <label htmlFor="quick-save-tags" className="mb-1.5 block text-xs font-medium text-zinc-600 dark:text-zinc-400">
              标签（无候选回车即建草稿）
            </label>
            <TagInput
              inputId="quick-save-tags"
              allTags={allTags}
              selected={selectedTags}
              onChange={setSelectedTags}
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
