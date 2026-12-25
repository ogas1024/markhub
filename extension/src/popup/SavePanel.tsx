import { useEffect, useMemo, useRef, useState, type FormEvent } from "react";
import {
  BookmarkCheck,
  Camera,
  Check,
  ExternalLink,
  Folder,
  Lock,
  Plus,
  RefreshCw,
  Settings,
  Sparkles,
} from "lucide-react";
import { kindLabel, platformLabel } from "../shared/format";
import type {
  AIRecommendResponse,
  ExtMessage,
  ItemDetailResponse,
  LocalLookupResult,
  PageMetadata,
  SaveItemResponse,
} from "../shared/messages";
import type {
  AITagSuggestionDTO,
  CachedAIStatus,
  CachedFolder,
  ExtensionSettings,
  ItemDTO,
  TagDTO,
} from "../shared/types";
import { TagInput, type SelectedTagChip } from "./TagInput";

export interface SavePanelProps {
  tabId?: number;
  pageMeta: PageMetadata;
  lookup: LocalLookupResult;
  settings: ExtensionSettings;
  folders: CachedFolder[];
  tags: TagDTO[];
  aiStatus: CachedAIStatus;
  sendMessage: (msg: ExtMessage) => Promise<unknown>;
  onOpenSettings: () => void;
  onItemMutated: (item: ItemDTO) => void;
}

export function SavePanel({
  tabId,
  pageMeta,
  lookup,
  settings,
  folders,
  tags,
  aiStatus,
  sendMessage,
  onOpenSettings,
  onItemMutated,
}: SavePanelProps) {
  const [existingItem, setExistingItem] = useState<ItemDTO | null>(null);
  const [loadedExistingId, setLoadedExistingId] = useState<string | null>(null);
  const loadingExisting = Boolean(
    lookup.saved && lookup.itemId && lookup.configured && loadedExistingId !== lookup.itemId,
  );

  const [title, setTitle] = useState(pageMeta.title || pageMeta.url);
  const [folderId, setFolderId] = useState(lookup.folderId ?? "");
  const [selectedTags, setSelectedTags] = useState<SelectedTagChip[]>([]);
  const [note, setNote] = useState("");

  const [aiSuggestion, setAiSuggestion] = useState<AIRecommendResponse | null>(null);
  const [aiLoading, setAiLoading] = useState(false);
  const [saving, setSaving] = useState(false);
  const [appendingHint, setAppendingHint] = useState(false);
  const [capturingThumbnail, setCapturingThumbnail] = useState(false);
  const [feedback, setFeedback] = useState("");
  const [errorMsg, setErrorMsg] = useState("");
  const [suggestedAppend, setSuggestedAppend] = useState(lookup.suggestedNoteAppend ?? "");

  const recommendSeqRef = useRef(0);
  const initialAiTriggeredRef = useRef(false);

  const isSaved = Boolean(existingItem || lookup.saved);
  const effectiveItemId = existingItem?.id ?? lookup.itemId;
  const hasThumbnail = existingItem
    ? Boolean(existingItem.thumbnail_path)
    : lookup.hasThumbnail === true;

  const tagsById = useMemo(() => {
    const map = new Map<string, TagDTO>();
    for (const t of tags) map.set(t.id, t);
    return map;
  }, [tags]);

  const selectedFolder = useMemo(
    () => folders.find((f) => f.id === folderId),
    [folders, folderId],
  );
  const isPrivateTarget = Boolean(selectedFolder?.isPrivate);

  const canUseAI = Boolean(
    settings.aiRecommendEnabled &&
      aiStatus.recommendEnabled &&
      lookup.configured &&
      lookup.supported &&
      !isSaved &&
      !isPrivateTarget,
  );

  // Hydrate existing item detail when user explicitly opens popup on an already-saved page.
  useEffect(() => {
    if (!lookup.saved || !lookup.itemId || !lookup.configured) return;
    const itemId = lookup.itemId;
    let cancelled = false;
    void sendMessage({ type: "GET_ITEM_DETAIL", itemId })
      .then((raw) => {
        if (cancelled) return;
        const res = raw as ItemDetailResponse | undefined;
        if (res?.ok && res.item) {
          setExistingItem(res.item);
          setTitle(res.item.title);
          setFolderId(res.item.folder_id ?? "");
          setNote(res.item.note ?? "");
          setSelectedTags(
            (res.item.tags ?? []).map((t) => ({
              id: t.id,
              name: t.name,
              status: t.status,
              aliases: t.aliases ?? [],
            })),
          );
        }
      })
      .finally(() => {
        if (!cancelled) setLoadedExistingId(itemId);
      });
    return () => {
      cancelled = true;
    };
  }, [lookup.saved, lookup.itemId, lookup.configured, sendMessage]);

  const requestAIRecommendation = async (targetFolderId = folderId) => {
    if (!settings.aiRecommendEnabled || !aiStatus.recommendEnabled || !lookup.supported) {
      setAiSuggestion(null);
      return;
    }
    const targetFolder = folders.find((f) => f.id === targetFolderId);
    if (targetFolder?.isPrivate) {
      setAiSuggestion(null);
      return;
    }
    const seq = ++recommendSeqRef.current;
    setAiLoading(true);
    try {
      const raw = (await sendMessage({
        type: "GET_AI_RECOMMEND",
        payload: {
          url: pageMeta.url,
          title: title.trim() || pageMeta.title,
          ...(pageMeta.description ? { description: pageMeta.description } : {}),
          ...(lookup.platform ? { platform: lookup.platform } : {}),
          ...(lookup.kind ? { kind: lookup.kind } : {}),
          ...(targetFolderId ? { folder_id: targetFolderId } : {}),
        },
      })) as AIRecommendResponse | undefined;
      if (seq !== recommendSeqRef.current) return;
      if (raw?.available && (raw.folder || (raw.tags && raw.tags.length > 0))) {
        setAiSuggestion(raw);
      } else {
        // Silent graceful degradation when AI is off, unconfigured, private, or unreachable (A10).
        setAiSuggestion(null);
      }
    } catch {
      if (seq === recommendSeqRef.current) {
        setAiSuggestion(null);
      }
    } finally {
      if (seq === recommendSeqRef.current) {
        setAiLoading(false);
      }
    }
  };

  // Trigger asynchronous non-blocking AI recommendation once on unsaved pages.
  useEffect(() => {
    if (initialAiTriggeredRef.current || !canUseAI) return;
    initialAiTriggeredRef.current = true;
    void requestAIRecommendation(folderId);
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [canUseAI]);

  if (!lookup.configured) {
    return (
      <div className="mh-stack" style={{ padding: "14px 4px" }}>
        <div className="mh-card-subtle mh-stack" style={{ gap: 8 }}>
          <div style={{ fontWeight: 600 }}>欢迎使用 MarkHub 扩展</div>
          <p className="mh-muted" style={{ margin: 0 }}>
            请先配置你的 MarkHub 服务器地址和 <code className="mh-mono">read_write</code> API
            Token。扩展将同步规范化键哈希到本地，实现零上报即时已收藏识别、一键保存与 B 站一键同步。
          </p>
          <div>
            <button type="button" className="mh-btn mh-btn-primary" onClick={onOpenSettings}>
              <Settings size={13} />
              前往配置连接
            </button>
          </div>
        </div>
      </div>
    );
  }

  if (!lookup.supported) {
    return (
      <div className="mh-stack" style={{ padding: "12px 4px" }}>
        <div className="mh-card-subtle mh-stack" style={{ gap: 8 }}>
          <div style={{ fontWeight: 600 }}>当前标签页不是可收藏网页</div>
          <p className="mh-muted" style={{ margin: 0 }}>
            仅支持 <code className="mh-mono">http://</code> 与{" "}
            <code className="mh-mono">https://</code> 页面。你可以在顶部切换到「B 站同步」或直接打开
            MarkHub 工作台。
          </p>
          <div>
            <button
              type="button"
              className="mh-btn"
              onClick={() => void sendMessage({ type: "OPEN_MARKHUB" })}
            >
              <ExternalLink size={13} />
              打开 MarkHub
            </button>
          </div>
        </div>
      </div>
    );
  }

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
    if (aiSuggestion.tags.length > 0) {
      const next = [...selectedTags];
      for (const s of aiSuggestion.tags) {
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

  const handleAppendHint = async () => {
    if (!effectiveItemId || !suggestedAppend) return;
    setAppendingHint(true);
    setErrorMsg("");
    try {
      const res = (await sendMessage({
        type: "UPDATE_ITEM",
        itemId: effectiveItemId,
        payload: { append_note: suggestedAppend },
        tabId,
      })) as ItemDetailResponse | undefined;
      if (!res?.ok || !res.item) {
        setErrorMsg(res?.error || "追加定位笔记失败");
        return;
      }
      setExistingItem(res.item);
      setNote(res.item.note ?? "");
      setSuggestedAppend("");
      setFeedback("已将当前分 P / 时间点 / 楼层追加到笔记");
      onItemMutated(res.item);
    } finally {
      setAppendingHint(false);
    }
  };

  const handleCaptureThumbnail = async () => {
    if (!effectiveItemId || capturingThumbnail) return;
    setCapturingThumbnail(true);
    setErrorMsg("");
    setFeedback("");
    try {
      const res = (await sendMessage({
        type: "CAPTURE_ITEM_THUMBNAIL",
        itemId: effectiveItemId,
        tabId,
      })) as ItemDetailResponse | undefined;
      if (!res?.ok || !res.item) {
        setErrorMsg(res?.error || "截取并上传缩略图失败");
        return;
      }
      setExistingItem(res.item);
      setFeedback("已截取当前页并更新缩略图");
      onItemMutated(res.item);
    } finally {
      setCapturingThumbnail(false);
    }
  };

  const handleSubmit = async (e: FormEvent) => {
    e.preventDefault();
    setSaving(true);
    setErrorMsg("");
    setFeedback("");

    const tagIds = selectedTags.map((t) => t.id).filter((id): id is string => Boolean(id));
    const tagNames = selectedTags.filter((t) => !t.id).map((t) => t.name);

    try {
      if (isSaved && effectiveItemId) {
        const res = (await sendMessage({
          type: "UPDATE_ITEM",
          itemId: effectiveItemId,
          payload: {
            title: title.trim() || pageMeta.title,
            note,
            folder_id: folderId || null,
            tag_ids: tagIds,
            tag_names: tagNames,
          },
          tabId,
        })) as ItemDetailResponse | undefined;
        if (!res?.ok || !res.item) {
          setErrorMsg(res?.error || "更新条目失败");
          return;
        }
        setExistingItem(res.item);
        setFeedback("已更新条目");
        onItemMutated(res.item);
        return;
      }

      const res = (await sendMessage({
        type: "SAVE_ITEM",
        payload: {
          url: pageMeta.url,
          title: title.trim() || pageMeta.title,
          ...(note.trim() ? { note: note.trim() } : {}),
          ...(folderId ? { folder_id: folderId } : {}),
          ...(tagIds.length > 0 ? { tag_ids: tagIds } : {}),
          ...(tagNames.length > 0 ? { tag_names: tagNames } : {}),
          ...(pageMeta.thumbnailUrl ? { thumbnail_source_url: pageMeta.thumbnailUrl } : {}),
          capture_channel: "extension",
        },
        tabId,
      })) as SaveItemResponse | undefined;

      if (!res?.ok || !res.result) {
        setErrorMsg(res?.error || "保存条目失败");
        return;
      }

      const item = res.result.item;
      setExistingItem(item);
      setTitle(item.title);
      setFolderId(item.folder_id ?? "");
      setNote(item.note ?? "");
      setSelectedTags(
        (item.tags ?? []).map((t) => ({
          id: t.id,
          name: t.name,
          status: t.status,
          aliases: t.aliases ?? [],
        })),
      );
      setAiSuggestion(null);
      if (res.result.duplicate) {
        if (res.result.suggested_note_append) {
          setSuggestedAppend(res.result.suggested_note_append);
        }
        setFeedback("该页面已在库中，已为你切换到已有条目");
      } else {
        setFeedback("已保存到 MarkHub");
      }
      onItemMutated(item);
    } finally {
      setSaving(false);
    }
  };

  const displayFolderPath = existingItem
    ? folders.find((f) => f.id === existingItem.folder_id)?.path ||
      existingItem.folder_name ||
      "Inbox"
    : lookup.folderPath || "Inbox";

  return (
    <form className="mh-stack" onSubmit={handleSubmit}>
      {isSaved ? (
        <div className="mh-stack" style={{ gap: 7 }}>
          <div className="mh-banner is-saved">
            <BookmarkCheck size={15} style={{ flexShrink: 0, marginTop: 1 }} />
            <div style={{ minWidth: 0, flex: 1 }}>
              <div style={{ fontWeight: 600 }}>已收藏 · {displayFolderPath}</div>
              <div className="mh-muted" style={{ color: "inherit", opacity: 0.85 }}>
                {loadingExisting ? "正在同步条目详情…" : "由本地哈希缓存即时命中，可直接修改或追加笔记"}
              </div>
            </div>
            <button
              type="button"
              className="mh-btn mh-btn-sm"
              onClick={() => void sendMessage({ type: "OPEN_MARKHUB", itemId: effectiveItemId })}
            >
              <ExternalLink size={11} />
              打开
            </button>
          </div>
          {effectiveItemId && (
            <div className="mh-card-subtle mh-between" style={{ padding: "6px 10px" }}>
              <span className="mh-muted">
                {hasThumbnail ? "已有缩略图，可重截覆盖旧封面" : "缺失缩略图，可截取当前视口补齐"}
              </span>
              <button
                type="button"
                className="mh-btn mh-btn-sm"
                disabled={capturingThumbnail}
                onClick={() => void handleCaptureThumbnail()}
              >
                <Camera size={11} />
                {capturingThumbnail ? "截取上传中…" : "截取当前页更新缩略图"}
              </button>
            </div>
          )}
        </div>
      ) : (
        <div className="mh-between">
          <div className="mh-row" style={{ gap: 5 }}>
            {lookup.platform && <span className="mh-pill">{platformLabel(lookup.platform)}</span>}
            {lookup.kind && <span className="mh-pill">{kindLabel(lookup.kind)}</span>}
          </div>
          <span className="mh-url-preview mh-mono" style={{ maxWidth: 230 }} title={pageMeta.url}>
            {lookup.normalizedUrl || pageMeta.url}
          </span>
        </div>
      )}

      {isSaved && suggestedAppend && (
        <div className="mh-banner is-warn">
          <div style={{ minWidth: 0, flex: 1 }}>
            <div style={{ fontWeight: 500 }}>检测到当前分 P / 时间点 / 楼层</div>
            <div className="mh-mono mh-truncate" style={{ fontSize: 10.5, marginTop: 2 }}>
              {suggestedAppend}
            </div>
          </div>
          <button
            type="button"
            className="mh-btn mh-btn-sm"
            disabled={appendingHint}
            onClick={() => void handleAppendHint()}
          >
            <Plus size={11} />
            {appendingHint ? "追加中…" : "追加到笔记"}
          </button>
        </div>
      )}

      {errorMsg && (
        <div role="alert" className="mh-banner is-error">
          {errorMsg}
        </div>
      )}
      {feedback && (
        <div role="status" className="mh-banner is-saved">
          <Check size={14} style={{ flexShrink: 0, marginTop: 1 }} />
          <span>{feedback}</span>
        </div>
      )}

      <div className="mh-field">
        <label htmlFor="mh-save-title" className="mh-label">
          标题
        </label>
        <input
          id="mh-save-title"
          type="text"
          className="mh-input"
          value={title}
          onChange={(e) => setTitle(e.target.value)}
          placeholder="输入自定义标题"
        />
      </div>

      <div className="mh-field">
        <label htmlFor="mh-save-folder" className="mh-label">
          <span>文件夹</span>
          {isPrivateTarget && (
            <span className="mh-row mh-muted" style={{ gap: 3 }}>
              <Lock size={11} />
              隐私文件夹（不调用 AI）
            </span>
          )}
        </label>
        <select
          id="mh-save-folder"
          className="mh-select"
          value={folderId}
          onChange={(e) => {
            const nextId = e.target.value;
            setFolderId(nextId);
            const nextFolder = folders.find((f) => f.id === nextId);
            if (nextFolder?.isPrivate) {
              setAiSuggestion(null);
            }
          }}
        >
          <option value="">收件箱 (Inbox)</option>
          {folders.map((f) => (
            <option key={f.id} value={f.id}>
              {f.path}
              {f.isPrivate ? " [隐私]" : ""}
            </option>
          ))}
        </select>
      </div>

      {/* Asynchronous non-blocking AI recommendation (F-EXT-1 & A10 silent degradation) */}
      {!isSaved && !isPrivateTarget && (aiLoading || aiSuggestion) && (
        <div className="mh-ai-box" data-testid="ai-recommend-box">
          <div className="mh-between">
            <span className="mh-row" style={{ gap: 5, fontWeight: 500, fontSize: 11 }}>
              <Sparkles size={12} />
              AI 推荐（仅从已有非隐私文件夹与正式标签选取）
            </span>
            <div className="mh-row" style={{ gap: 4 }}>
              {aiSuggestion && (
                <button
                  type="button"
                  className="mh-btn mh-btn-sm"
                  onClick={acceptAllSuggestions}
                >
                  一键采纳
                </button>
              )}
              <button
                type="button"
                aria-label="重新获取 AI 推荐"
                className="mh-btn mh-btn-ghost mh-btn-sm"
                disabled={aiLoading}
                onClick={() => void requestAIRecommendation(folderId)}
              >
                <RefreshCw size={11} />
              </button>
            </div>
          </div>

          {aiLoading && !aiSuggestion ? (
            <div className="mh-muted">正在异步获取 AI 分类建议（不阻塞直接保存）…</div>
          ) : (
            aiSuggestion && (
              <div className="mh-stack" style={{ gap: 6 }}>
                {aiSuggestion.folder && (
                  <div className="mh-row" style={{ flexWrap: "wrap", gap: 6 }}>
                    <button
                      type="button"
                      onClick={() => setFolderId(aiSuggestion.folder!.id)}
                      className={`mh-ai-chip ${
                        folderId === aiSuggestion.folder.id ? "is-selected" : ""
                      }`}
                    >
                      <Folder size={11} />
                      <span>{aiSuggestion.folder.path || aiSuggestion.folder.name}</span>
                    </button>
                    {aiSuggestion.folder.reason && (
                      <span className="mh-muted">{aiSuggestion.folder.reason}</span>
                    )}
                  </div>
                )}

                {aiSuggestion.tags.length > 0 && (
                  <div className="mh-row" style={{ flexWrap: "wrap", gap: 5 }}>
                    {aiSuggestion.tags.map((s) => {
                      const active = selectedTags.some((t) => t.id === s.id);
                      const full = tagsById.get(s.id);
                      const label = full?.name ?? s.name;
                      return (
                        <button
                          key={s.id}
                          type="button"
                          onClick={() => toggleSuggestedTag(s)}
                          className={`mh-ai-chip mh-mono ${active ? "is-selected" : ""}`}
                        >
                          {active && <Check size={10} />}#{label}
                        </button>
                      );
                    })}
                  </div>
                )}
              </div>
            )
          )}
        </div>
      )}

      <div className="mh-field">
        <label htmlFor="mh-save-tags" className="mh-label">
          <span>标签</span>
          <span className="mh-muted">虚线为草稿标签</span>
        </label>
        <TagInput
          inputId="mh-save-tags"
          allTags={tags}
          selected={selectedTags}
          onChange={setSelectedTags}
        />
      </div>

      <div className="mh-field">
        <label htmlFor="mh-save-note" className="mh-label">
          个人笔记（Markdown）
        </label>
        <textarea
          id="mh-save-note"
          className="mh-textarea"
          rows={3}
          value={note}
          onChange={(e) => setNote(e.target.value)}
          placeholder="记录收藏原因、视频分 P / 时间点或回忆线索…"
        />
      </div>

      <div className="mh-between" style={{ paddingTop: 2 }}>
        <button
          type="button"
          className="mh-btn mh-btn-ghost mh-btn-sm"
          onClick={() => void sendMessage({ type: "OPEN_MARKHUB" })}
        >
          <ExternalLink size={12} />
          工作台
        </button>
        <button type="submit" className="mh-btn mh-btn-primary" disabled={saving}>
          {saving ? "提交中…" : isSaved ? "保存修改" : "保存到 MarkHub"}
        </button>
      </div>
    </form>
  );
}
