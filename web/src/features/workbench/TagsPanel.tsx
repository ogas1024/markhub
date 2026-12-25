import { useMemo, useState, type KeyboardEvent, type ReactNode } from "react";
import { useMutation, useQueryClient } from "@tanstack/react-query";
import {
  ArrowUpCircle,
  ArrowUpRight,
  Check,
  Copy,
  GitMerge,
  Pencil,
  Plus,
  Search,
  Trash2,
  X,
} from "lucide-react";
import { api, extractErrorDetail } from "../../api/client";
import { formatRelativeDate } from "../../lib/format";
import type { DraftTagStatsDTO, TagDTO } from "../../lib/types";

export type TagsPanelTab = "all" | "formal" | "draft";

const AGENT_CLEANUP_PROMPT = `请帮我整理 MarkHub 当前积压的草稿标签（Draft Tags）：
1. 调用 list_draft_tags（或运行 \`markhub tags list --draft\`）与 get_guide（\`markhub guide get\`）了解我的标签命名规范；
2. 导出当前结构 export_structure_yaml（\`markhub export-structure > structure.yaml\`）；
3. 针对每个草稿标签，决定：升格为 formal 并补齐规范 name / aliases、通过 tag_merges 并入已有 formal 标签（开启 add_as_alias）、或清理无意义草稿；
4. 调用 propose_structure_plan（\`markhub plan apply structure.yaml\`）生成 Dry-run 变更计划供我审核。`;

interface FilteredTagEntry {
  tag: TagDTO;
  matchedBy: "name" | "alias" | "";
  matchedAliases: string[];
  tier: number;
  quality: number;
}

function scoreStringMatch(hay: string, lowerQuery: string): number {
  if (!hay) return 99;
  if (hay === lowerQuery) return 0;
  if (hay.startsWith(lowerQuery)) return 1;
  if (hay.includes(lowerQuery)) return 2;
  return 99;
}

function matchTagLocally(tag: TagDTO, lowerQuery: string): Omit<FilteredTagEntry, "tag"> | null {
  const nameQuality = scoreStringMatch(tag.name.toLowerCase(), lowerQuery);
  const aliases = tag.aliases ?? [];
  const aliasHits: Array<{ alias: string; quality: number; idx: number }> = [];
  for (let idx = 0; idx < aliases.length; idx++) {
    const alias = aliases[idx];
    const q = scoreStringMatch(alias.toLowerCase(), lowerQuery);
    if (q < 99) {
      aliasHits.push({ alias, quality: q, idx });
    }
  }
  aliasHits.sort((a, b) => (a.quality !== b.quality ? a.quality - b.quality : a.idx - b.idx));
  const matchedAliases = aliasHits.map((h) => h.alias);
  const aliasQuality = aliasHits.length > 0 ? aliasHits[0].quality : 99;

  if (nameQuality === 99 && aliasQuality === 99) return null;

  if (tag.status === "formal") {
    if (nameQuality < 99) {
      return { tier: 0, quality: nameQuality, matchedBy: "name", matchedAliases };
    }
    return { tier: 1, quality: aliasQuality, matchedBy: "alias", matchedAliases };
  }
  if (aliasQuality < 99 && (nameQuality === 99 || aliasQuality <= nameQuality)) {
    return { tier: 2, quality: aliasQuality, matchedBy: "alias", matchedAliases };
  }
  return { tier: 3, quality: nameQuality, matchedBy: "name", matchedAliases };
}

function highlightSubstring(text: string, query: string, subtle = false): ReactNode {
  const q = query.trim();
  if (!q) return text;
  const lowerText = text.toLowerCase();
  const lowerQ = q.toLowerCase();
  const idx = lowerText.indexOf(lowerQ);
  if (idx < 0) return text;

  const markClass = subtle
    ? "rounded-xs bg-zinc-200/90 px-0.5 text-zinc-700 dark:bg-zinc-700/70 dark:text-zinc-200"
    : "rounded-xs bg-amber-200/80 px-0.5 text-zinc-950 dark:bg-amber-500/30 dark:text-amber-100";

  const out: ReactNode[] = [];
  let cursor = 0;
  let pos = idx;
  let key = 0;
  while (pos >= 0) {
    if (pos > cursor) {
      out.push(text.slice(cursor, pos));
    }
    out.push(
      <mark key={key++} className={markClass}>
        {text.slice(pos, pos + q.length)}
      </mark>,
    );
    cursor = pos + q.length;
    pos = lowerText.indexOf(lowerQ, cursor);
  }
  if (cursor < text.length) {
    out.push(text.slice(cursor));
  }
  return out;
}

function parseCSVList(raw: string): string[] {
  return raw
    .split(/[,，]/)
    .map((s) => s.trim())
    .filter(Boolean);
}

export function TagsPanel({
  tags,
  stats,
  initialTab = "all",
  onSelectTagFilter,
}: {
  tags: TagDTO[];
  stats?: DraftTagStatsDTO;
  initialTab?: TagsPanelTab;
  onSelectTagFilter: (tagId: string) => void;
}) {
  const qc = useQueryClient();
  const [activeTab, setActiveTab] = useState<TagsPanelTab>(initialTab);
  const [searchQuery, setSearchQuery] = useState("");
  const [copied, setCopied] = useState(false);
  const [bannerError, setBannerError] = useState("");

  // Create form state
  const [createOpen, setCreateOpen] = useState(false);
  const [createName, setCreateName] = useState("");
  const [createAliases, setCreateAliases] = useState("");
  const [createStatus, setCreateStatus] = useState<"formal" | "draft">(
    initialTab === "draft" ? "draft" : "formal",
  );
  const [createDescription, setCreateDescription] = useState("");
  const [createParentId, setCreateParentId] = useState("");
  const [createError, setCreateError] = useState("");

  // Per-row edit / merge / delete confirmation state
  const [editingTagId, setEditingTagId] = useState<string | null>(null);
  const [editName, setEditName] = useState("");
  const [editKeepOldAsAlias, setEditKeepOldAsAlias] = useState(false);
  const [editDescription, setEditDescription] = useState("");
  const [editStatus, setEditStatus] = useState<"formal" | "draft">("formal");
  const [editParentId, setEditParentId] = useState("");

  const [mergingTagId, setMergingTagId] = useState<string | null>(null);
  const [mergeTargetId, setMergeTargetId] = useState("");
  const [mergeAddAlias, setMergeAddAlias] = useState(true);

  const [deletingTagId, setDeletingTagId] = useState<string | null>(null);

  // Inline alias CRUD state
  const [addingAliasTagId, setAddingAliasTagId] = useState<string | null>(null);
  const [addingAliasText, setAddingAliasText] = useState("");
  const [editingAlias, setEditingAlias] = useState<{
    tagId: string;
    index: number;
    original: string;
    value: string;
  } | null>(null);
  const [rowErrors, setRowErrors] = useState<Record<string, string>>({});

  const setRowError = (tagId: string, msg: string) => {
    setRowErrors((prev) => {
      if (!msg) {
        if (!(tagId in prev)) return prev;
        const next = { ...prev };
        delete next[tagId];
        return next;
      }
      return { ...prev, [tagId]: msg };
    });
  };

  const invalidateTagQueries = () => {
    void qc.invalidateQueries({ queryKey: ["tags"] });
    void qc.invalidateQueries({ queryKey: ["items"] });
    void qc.invalidateQueries({ queryKey: ["smartlists"] });
    void qc.invalidateQueries({ queryKey: ["smartlist-items"] });
  };

  const formalTags = useMemo(() => tags.filter((t) => t.status === "formal"), [tags]);
  const draftTags = useMemo(() => tags.filter((t) => t.status === "draft"), [tags]);

  const tagById = useMemo(() => {
    const map = new Map<string, TagDTO>();
    for (const t of tags) map.set(t.id, t);
    return map;
  }, [tags]);

  const parentIdsWithChildren = useMemo(() => {
    const set = new Set<string>();
    for (const t of tags) {
      if (t.parent_id) set.add(t.parent_id);
    }
    return set;
  }, [tags]);

  const topLevelTags = useMemo(() => tags.filter((t) => !t.parent_id), [tags]);

  const trimmedSearch = searchQuery.trim();

  const filteredEntries = useMemo<FilteredTagEntry[]>(() => {
    const q = searchQuery.trim().toLowerCase();
    const scoped =
      activeTab === "formal" ? formalTags : activeTab === "draft" ? draftTags : tags;

    if (!q) {
      return scoped.map((tag) => ({
        tag,
        matchedBy: "",
        matchedAliases: [],
        tier: 0,
        quality: 0,
      }));
    }

    const matched: FilteredTagEntry[] = [];
    for (const tag of scoped) {
      const hit = matchTagLocally(tag, q);
      if (hit) {
        matched.push({ tag, ...hit });
      }
    }
    matched.sort((a, b) => {
      if (a.tier !== b.tier) return a.tier - b.tier;
      if (a.quality !== b.quality) return a.quality - b.quality;
      const countA = a.tag.total_item_count ?? a.tag.item_count ?? 0;
      const countB = b.tag.total_item_count ?? b.tag.item_count ?? 0;
      if (countA !== countB) return countB - countA;
      return a.tag.name.toLowerCase().localeCompare(b.tag.name.toLowerCase());
    });
    return matched;
  }, [activeTab, draftTags, formalTags, searchQuery, tags]);

  const createTagMutation = useMutation({
    mutationFn: async () => {
      const { data, error } = await api.POST("/api/v1/tags", {
        body: {
          name: createName.trim(),
          aliases: parseCSVList(createAliases),
          status: createStatus,
          description: createDescription.trim(),
          ...(createParentId ? { parent_id: createParentId } : {}),
        },
      });
      if (error || !data) throw error ?? new Error("新建标签失败");
      return data;
    },
    onSuccess: () => {
      setCreateOpen(false);
      setCreateName("");
      setCreateAliases("");
      setCreateDescription("");
      setCreateParentId("");
      setCreateError("");
      invalidateTagQueries();
    },
    onError: (err) => setCreateError(extractErrorDetail(err, "新建标签失败")),
  });

  const patchTagMutation = useMutation({
    mutationFn: async (input: {
      id: string;
      body: {
        name?: string;
        keep_old_name_as_alias?: boolean;
        aliases?: string[];
        add_aliases?: string[];
        remove_aliases?: string[];
        promote_alias?: string;
        status?: "formal" | "draft";
        description?: string;
        parent_id?: string | null;
      };
      onDone?: () => void;
    }) => {
      const { data, error } = await api.PATCH("/api/v1/tags/{id}", {
        params: { path: { id: input.id } },
        body: input.body,
      });
      if (error || !data) throw error ?? new Error("更新标签失败");
      return { data, onDone: input.onDone, id: input.id };
    },
    onSuccess: ({ id, onDone }) => {
      setRowError(id, "");
      onDone?.();
      invalidateTagQueries();
    },
    onError: (err, vars) => {
      setRowError(vars.id, extractErrorDetail(err, "更新标签失败"));
    },
  });

  const mergeMutation = useMutation({
    mutationFn: async (input: { sourceId: string; targetId: string; addAsAlias: boolean }) => {
      const { data, error } = await api.POST("/api/v1/tags/{id}/merge", {
        params: { path: { id: input.sourceId } },
        body: { target_tag_id: input.targetId, add_as_alias: input.addAsAlias },
      });
      if (error || !data) throw error ?? new Error("合并标签失败");
      return { data, sourceId: input.sourceId };
    },
    onSuccess: ({ sourceId }) => {
      setMergingTagId(null);
      setRowError(sourceId, "");
      invalidateTagQueries();
    },
    onError: (err, vars) => setRowError(vars.sourceId, extractErrorDetail(err, "合并标签失败")),
  });

  const deleteMutation = useMutation({
    mutationFn: async (id: string) => {
      const { error } = await api.DELETE("/api/v1/tags/{id}", {
        params: { path: { id } },
      });
      if (error) throw error;
      return id;
    },
    onSuccess: (id) => {
      setDeletingTagId(null);
      setRowError(id, "");
      invalidateTagQueries();
    },
    onError: (err, id) => setRowError(id, extractErrorDetail(err, "删除标签失败")),
  });

  const handleCopyPrompt = async () => {
    try {
      await navigator.clipboard.writeText(AGENT_CLEANUP_PROMPT);
      setCopied(true);
      setBannerError("");
      setTimeout(() => setCopied(false), 2000);
    } catch {
      setBannerError("剪贴板不可用，请手动复制 CLI 命令：markhub tags list --draft");
    }
  };

  const openCreateForm = () => {
    setCreateStatus(activeTab === "draft" ? "draft" : "formal");
    setCreateError("");
    setCreateOpen((v) => !v);
  };

  const openEditTag = (tag: TagDTO) => {
    setMergingTagId(null);
    setDeletingTagId(null);
    setEditingTagId(tag.id);
    setEditName(tag.name);
    setEditKeepOldAsAlias(false);
    setEditDescription(tag.description ?? "");
    setEditStatus(tag.status);
    setEditParentId(tag.parent_id ?? "");
    setRowError(tag.id, "");
  };

  const openMergeTag = (tag: TagDTO) => {
    setEditingTagId(null);
    setDeletingTagId(null);
    setMergingTagId(tag.id);
    const preferredTarget =
      formalTags.find((t) => t.id !== tag.id)?.id ??
      tags.find((t) => t.id !== tag.id)?.id ??
      "";
    setMergeTargetId(preferredTarget);
    setMergeAddAlias(true);
    setRowError(tag.id, "");
  };

  const submitAddAlias = (tag: TagDTO, rawValue: string) => {
    const cleaned = rawValue.replace(/[,，]+$/g, "").trim();
    if (!cleaned) return;
    setRowError(tag.id, "");
    patchTagMutation.mutate({
      id: tag.id,
      body: { add_aliases: [cleaned] },
      onDone: () => {
        setAddingAliasText("");
        setAddingAliasTagId(null);
      },
    });
  };

  const handleAddAliasChange = (tag: TagDTO, nextVal: string) => {
    if (nextVal.includes(",") || nextVal.includes("，")) {
      const candidate = nextVal.split(/[,，]/)[0]?.trim() ?? "";
      if (candidate) {
        submitAddAlias(tag, candidate);
        return;
      }
      setAddingAliasText("");
      return;
    }
    setAddingAliasText(nextVal);
  };

  const handleAddAliasKeyDown = (tag: TagDTO, e: KeyboardEvent<HTMLInputElement>) => {
    if (e.key === "Escape") {
      e.preventDefault();
      setAddingAliasTagId(null);
      setAddingAliasText("");
      setRowError(tag.id, "");
      return;
    }
    if (e.key === "Enter" && !e.nativeEvent.isComposing) {
      e.preventDefault();
      submitAddAlias(tag, addingAliasText);
    }
  };

  const submitEditAlias = (tag: TagDTO) => {
    if (!editingAlias || editingAlias.tagId !== tag.id) return;
    const trimmed = editingAlias.value.trim();
    if (!trimmed || trimmed === editingAlias.original) {
      setEditingAlias(null);
      setRowError(tag.id, "");
      return;
    }
    const nextAliases = [...(tag.aliases ?? [])];
    nextAliases[editingAlias.index] = trimmed;
    setRowError(tag.id, "");
    patchTagMutation.mutate({
      id: tag.id,
      body: { aliases: nextAliases },
      onDone: () => {
        setEditingAlias(null);
      },
    });
  };

  const handleEditAliasKeyDown = (tag: TagDTO, e: KeyboardEvent<HTMLInputElement>) => {
    if (e.key === "Escape") {
      e.preventDefault();
      setEditingAlias(null);
      setRowError(tag.id, "");
      return;
    }
    if (e.key === "Enter" && !e.nativeEvent.isComposing) {
      e.preventDefault();
      submitEditAlias(tag);
    }
  };

  const submitEditTag = (tag: TagDTO) => {
    const trimmedName = editName.trim();
    if (!trimmedName) return;
    const nameChanged = trimmedName !== tag.name;
    const body: {
      name?: string;
      keep_old_name_as_alias?: boolean;
      description?: string;
      status?: "formal" | "draft";
      parent_id?: string | null;
    } = {
      name: trimmedName,
      description: editDescription.trim(),
      status: editStatus,
    };
    if (nameChanged && editKeepOldAsAlias) {
      body.keep_old_name_as_alias = true;
    }
    const prevParent = tag.parent_id ?? "";
    if (editParentId !== prevParent) {
      body.parent_id = editParentId ? editParentId : null;
    }
    setRowError(tag.id, "");
    patchTagMutation.mutate({
      id: tag.id,
      body,
      onDone: () => setEditingTagId(null),
    });
  };

  const formalCount = stats?.formal_count ?? formalTags.length;
  const draftCount = stats?.draft_count ?? draftTags.length;

  return (
    <div className="space-y-4">
      {/* Top toolbar: Tabs + Search + New Tag */}
      <div className="flex flex-wrap items-center justify-between gap-2.5 rounded-xl border border-zinc-200 bg-white p-3 dark:border-zinc-800 dark:bg-zinc-900">
        <div
          role="tablist"
          aria-label="标签状态筛选"
          className="inline-flex rounded-lg border border-zinc-200 bg-zinc-50 p-0.5 dark:border-zinc-800 dark:bg-zinc-950"
        >
          {(
            [
              { id: "all", label: "全部", count: tags.length },
              { id: "formal", label: "正式", count: formalCount },
              { id: "draft", label: "草稿", count: draftCount, highlight: stats?.needs_cleanup },
            ] as const
          ).map((tab) => {
            const active = activeTab === tab.id;
            return (
              <button
                key={tab.id}
                type="button"
                role="tab"
                aria-selected={active}
                onClick={() => setActiveTab(tab.id)}
                className={`inline-flex items-center gap-1.5 rounded-md px-2.5 py-1 text-xs transition ${
                  active
                    ? "bg-white font-medium text-zinc-950 shadow-xs dark:bg-zinc-800 dark:text-zinc-50"
                    : "text-zinc-500 hover:text-zinc-900 dark:text-zinc-400 dark:hover:text-zinc-100"
                }`}
              >
                <span>{tab.label}</span>
                <span
                  className={`font-mono text-[11px] tabular-nums ${
                    "highlight" in tab && tab.highlight && !active
                      ? "text-amber-700 dark:text-amber-400"
                      : "text-zinc-400 dark:text-zinc-500"
                  }`}
                >
                  {tab.count}
                </span>
              </button>
            );
          })}
        </div>

        <div className="flex min-w-0 flex-1 flex-wrap items-center justify-end gap-2">
          <div className="relative flex w-full min-w-0 flex-1 items-center sm:min-w-52 sm:max-w-xs">
            <Search className="pointer-events-none absolute left-2.5 h-3.5 w-3.5 text-zinc-400" />
            <input
              type="search"
              aria-label="搜索标签主名或别名"
              value={searchQuery}
              onChange={(e) => setSearchQuery(e.target.value)}
              placeholder="搜索标签主名或别名…"
              className="w-full rounded-lg border border-zinc-200 bg-zinc-50/70 py-1.5 pr-7 pl-8 text-xs outline-none transition focus:border-zinc-500 focus:bg-white dark:border-zinc-800 dark:bg-zinc-950 dark:focus:bg-zinc-950"
            />
            {searchQuery && (
              <button
                type="button"
                aria-label="清空标签搜索"
                onClick={() => setSearchQuery("")}
                className="absolute right-2 rounded p-0.5 text-zinc-400 hover:text-zinc-700 dark:hover:text-zinc-200"
              >
                <X className="h-3 w-3" />
              </button>
            )}
          </div>

          <button
            type="button"
            onClick={openCreateForm}
            className="inline-flex shrink-0 items-center gap-1.5 rounded-lg bg-zinc-900 px-3 py-1.5 text-xs font-medium text-white transition hover:bg-zinc-800 dark:bg-zinc-100 dark:text-zinc-900 dark:hover:bg-zinc-200"
          >
            <Plus className="h-3.5 w-3.5" />
            新建标签
          </button>
        </div>
      </div>

      {/* Inline Create Tag form */}
      {createOpen && (
        <form
          onSubmit={(e) => {
            e.preventDefault();
            if (!createName.trim()) return;
            createTagMutation.mutate();
          }}
          className="space-y-2.5 rounded-xl border border-zinc-300 bg-white p-4 shadow-xs dark:border-zinc-700 dark:bg-zinc-900"
        >
          <div className="flex items-center justify-between">
            <h3 className="text-xs font-semibold text-zinc-900 dark:text-zinc-100">新建标签</h3>
            <button
              type="button"
              aria-label="关闭新建标签表单"
              onClick={() => {
                setCreateOpen(false);
                setCreateError("");
              }}
              className="rounded p-0.5 text-zinc-400 hover:text-zinc-700 dark:hover:text-zinc-200"
            >
              <X className="h-3.5 w-3.5" />
            </button>
          </div>

          <div className="grid grid-cols-1 gap-2 sm:grid-cols-3">
            <input
              type="text"
              aria-label="新标签主名"
              value={createName}
              onChange={(e) => setCreateName(e.target.value)}
              placeholder="主名（如 tech/soft-router 或 软路由）"
              className="rounded-md border border-zinc-200 bg-zinc-50/70 px-2.5 py-1.5 font-mono text-xs outline-none focus:border-zinc-500 focus:bg-white sm:col-span-2 dark:border-zinc-800 dark:bg-zinc-950"
              autoFocus
            />
            <select
              aria-label="新标签状态"
              value={createStatus}
              onChange={(e) => setCreateStatus(e.target.value as "formal" | "draft")}
              className="rounded-md border border-zinc-200 bg-zinc-50/70 px-2.5 py-1.5 text-xs outline-none focus:border-zinc-500 focus:bg-white dark:border-zinc-800 dark:bg-zinc-950"
            >
              <option value="formal">正式标签 (formal)</option>
              <option value="draft">草稿标签 (draft)</option>
            </select>
          </div>

          <div className="grid grid-cols-1 gap-2 sm:grid-cols-2">
            <input
              type="text"
              aria-label="初始别名"
              value={createAliases}
              onChange={(e) => setCreateAliases(e.target.value)}
              placeholder="初始别名（逗号分隔，可选，如 软路由, openwrt）"
              className="rounded-md border border-zinc-200 bg-zinc-50/70 px-2.5 py-1.5 text-xs outline-none focus:border-zinc-500 focus:bg-white dark:border-zinc-800 dark:bg-zinc-950"
            />
            <input
              type="text"
              aria-label="新标签描述"
              value={createDescription}
              onChange={(e) => setCreateDescription(e.target.value)}
              placeholder="用途描述（可选）"
              className="rounded-md border border-zinc-200 bg-zinc-50/70 px-2.5 py-1.5 text-xs outline-none focus:border-zinc-500 focus:bg-white dark:border-zinc-800 dark:bg-zinc-950"
            />
          </div>

          <details className="text-[11px] text-zinc-500 dark:text-zinc-400">
            <summary className="cursor-pointer select-none hover:text-zinc-700 dark:hover:text-zinc-200">
              高级选项（可选父级标签）
            </summary>
            <div className="mt-2 flex items-center gap-2">
              <label htmlFor="create-tag-parent" className="shrink-0 text-zinc-500">
                父级标签：
              </label>
              <select
                id="create-tag-parent"
                aria-label="新标签父级标签"
                value={createParentId}
                onChange={(e) => setCreateParentId(e.target.value)}
                className="rounded-md border border-zinc-200 bg-white px-2.5 py-1 font-mono text-xs text-zinc-800 outline-none dark:border-zinc-800 dark:bg-zinc-950 dark:text-zinc-200"
              >
                <option value="">无（保持扁平顶级标签）</option>
                {topLevelTags.map((t) => (
                  <option key={t.id} value={t.id}>
                    #{t.name} [{t.status}]
                  </option>
                ))}
              </select>
            </div>
          </details>

          {createError && (
            <p role="alert" className="text-xs text-red-600 dark:text-red-400">
              {createError}
            </p>
          )}

          <div className="flex justify-end gap-2">
            <button
              type="button"
              onClick={() => {
                setCreateOpen(false);
                setCreateError("");
              }}
              className="rounded-md border border-zinc-200 px-2.5 py-1 text-xs text-zinc-600 hover:bg-zinc-50 dark:border-zinc-700 dark:text-zinc-300 dark:hover:bg-zinc-800"
            >
              取消
            </button>
            <button
              type="submit"
              disabled={!createName.trim() || createTagMutation.isPending}
              className="rounded-md bg-zinc-900 px-3 py-1 text-xs font-medium text-white disabled:opacity-40 dark:bg-zinc-100 dark:text-zinc-900"
            >
              {createTagMutation.isPending ? "创建中…" : "确认创建"}
            </button>
          </div>
        </form>
      )}

      {/* Draft Overdue Reminder Banner (preserved in Draft view) */}
      {activeTab === "draft" && (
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
                保存或导入时零压力产生的临时标签可立即检索，建议定期交由外部 Agent 批量升格、补全主名与别名或合并入正式词表（当前正式标签{" "}
                <span className="font-mono tabular-nums">{formalCount}</span> 个）。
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
          {bannerError && (
            <p role="alert" className="mt-2 text-xs text-red-600 dark:text-red-400">
              {bannerError}
            </p>
          )}
        </div>
      )}

      {/* Tag List */}
      {filteredEntries.length === 0 ? (
        <div className="rounded-xl border border-zinc-200 bg-white px-6 py-12 text-center text-xs text-zinc-400 dark:border-zinc-800 dark:bg-zinc-900">
          {trimmedSearch
            ? `未找到匹配「${trimmedSearch}」的标签或别名。`
            : activeTab === "draft"
              ? "当前没有待整理的草稿标签，词表非常整洁。"
              : activeTab === "formal"
                ? "当前尚无正式标签，可点击右上角「新建标签」创建。"
                : "暂无标签，可点击右上角「新建标签」开始建立词表。"}
        </div>
      ) : (
        <div className="divide-y divide-zinc-100 rounded-xl border border-zinc-200 bg-white dark:divide-zinc-800 dark:border-zinc-800 dark:bg-zinc-900">
          {filteredEntries.map(({ tag, matchedBy, matchedAliases }) => {
            const isDraft = tag.status === "draft";
            const aliases = tag.aliases ?? [];
            const parentTag = tag.parent_id ? tagById.get(tag.parent_id) : undefined;
            const hasChildren = parentIdsWithChildren.has(tag.id);
            const rowError = rowErrors[tag.id];
            const showMatchedAliasHint =
              Boolean(trimmedSearch) && matchedBy === "alias" && matchedAliases.length > 0;
            const matchedAliasSet = new Set(matchedAliases.map((a) => a.toLowerCase()));

            return (
              <div key={tag.id} data-testid={`tag-row-${tag.id}`} className="space-y-2 p-3.5">
                {/* Row Header */}
                <div className="flex flex-wrap items-center justify-between gap-2">
                  <div className="flex min-w-0 flex-wrap items-center gap-2">
                    <button
                      type="button"
                      onClick={() => onSelectTagFilter(tag.id)}
                      className={`inline-flex max-w-full items-center truncate rounded-md px-2 py-0.5 font-mono text-xs hover:underline ${
                        isDraft
                          ? "border border-dashed border-amber-400/80 bg-amber-50/70 text-amber-900 dark:border-amber-700 dark:bg-amber-950/30 dark:text-amber-200"
                          : "border border-zinc-200 bg-zinc-100/80 text-zinc-900 dark:border-zinc-700 dark:bg-zinc-800 dark:text-zinc-100"
                      }`}
                    >
                      #
                      {trimmedSearch && matchedBy === "name"
                        ? highlightSubstring(tag.name, trimmedSearch, false)
                        : tag.name}
                    </button>

                    {showMatchedAliasHint && (
                      <span
                        data-testid={`matched-alias-hint-${tag.id}`}
                        className="truncate text-xs text-zinc-400 dark:text-zinc-500"
                      >
                        ({highlightSubstring(matchedAliases[0], trimmedSearch, true)})
                      </span>
                    )}

                    <span
                      className={`rounded px-1.5 py-0.5 text-[10px] ${
                        isDraft
                          ? "border border-dashed border-amber-300 text-amber-700 dark:border-amber-800 dark:text-amber-300"
                          : "bg-zinc-100 text-zinc-500 dark:bg-zinc-800 dark:text-zinc-400"
                      }`}
                    >
                      {isDraft ? "草稿" : "正式"}
                    </span>

                    {parentTag && (
                      <span className="truncate font-mono text-[11px] text-zinc-400 dark:text-zinc-500">
                        ↳ #{parentTag.name}
                      </span>
                    )}

                    <span className="font-mono text-[11px] tabular-nums text-zinc-400">
                      {tag.total_item_count ?? tag.item_count ?? 0} 条 ·{" "}
                      {formatRelativeDate(tag.created_at)}
                    </span>
                  </div>

                  {/* Row Actions */}
                  <div className="flex flex-wrap items-center gap-1.5">
                    {isDraft && (
                      <button
                        type="button"
                        disabled={patchTagMutation.isPending}
                        onClick={() =>
                          patchTagMutation.mutate({
                            id: tag.id,
                            body: { status: "formal" },
                          })
                        }
                        className="inline-flex items-center gap-1 rounded-md border border-zinc-200 px-2 py-1 text-[11px] font-medium text-zinc-700 transition hover:bg-zinc-50 dark:border-zinc-700 dark:text-zinc-200 dark:hover:bg-zinc-800"
                      >
                        <ArrowUpCircle className="h-3 w-3" />
                        升格为正式
                      </button>
                    )}

                    <button
                      type="button"
                      aria-label={`编辑标签 ${tag.name}`}
                      onClick={() =>
                        editingTagId === tag.id ? setEditingTagId(null) : openEditTag(tag)
                      }
                      className={`inline-flex items-center gap-1 rounded-md border px-2 py-1 text-[11px] font-medium transition ${
                        editingTagId === tag.id
                          ? "border-zinc-400 bg-zinc-100 text-zinc-900 dark:border-zinc-600 dark:bg-zinc-800 dark:text-zinc-100"
                          : "border-zinc-200 text-zinc-700 hover:bg-zinc-50 dark:border-zinc-700 dark:text-zinc-200 dark:hover:bg-zinc-800"
                      }`}
                    >
                      <Pencil className="h-3 w-3" />
                      编辑
                    </button>

                    {tags.length > 1 && (
                      <button
                        type="button"
                        aria-label={`合并标签 ${tag.name}`}
                        onClick={() =>
                          mergingTagId === tag.id ? setMergingTagId(null) : openMergeTag(tag)
                        }
                        className={`inline-flex items-center gap-1 rounded-md border px-2 py-1 text-[11px] font-medium transition ${
                          mergingTagId === tag.id
                            ? "border-zinc-400 bg-zinc-100 text-zinc-900 dark:border-zinc-600 dark:bg-zinc-800 dark:text-zinc-100"
                            : "border-zinc-200 text-zinc-700 hover:bg-zinc-50 dark:border-zinc-700 dark:text-zinc-200 dark:hover:bg-zinc-800"
                        }`}
                      >
                        <GitMerge className="h-3 w-3" />
                        合并
                      </button>
                    )}

                    {deletingTagId === tag.id ? (
                      <div className="inline-flex items-center gap-1 rounded-md border border-red-200 bg-red-50 px-1.5 py-0.5 text-[11px] dark:border-red-900 dark:bg-red-950/40">
                        <button
                          type="button"
                          disabled={deleteMutation.isPending}
                          onClick={() => deleteMutation.mutate(tag.id)}
                          className="font-medium text-red-700 hover:underline dark:text-red-300"
                        >
                          确认删除
                        </button>
                        <button
                          type="button"
                          onClick={() => setDeletingTagId(null)}
                          className="text-zinc-500 hover:text-zinc-800 dark:text-zinc-400"
                        >
                          取消
                        </button>
                      </div>
                    ) : (
                      <button
                        type="button"
                        aria-label={`删除标签 ${tag.name}`}
                        onClick={() => {
                          setEditingTagId(null);
                          setMergingTagId(null);
                          setDeletingTagId(tag.id);
                        }}
                        className="rounded-md p-1 text-zinc-400 transition hover:bg-red-50 hover:text-red-600 dark:hover:bg-red-950/40 dark:hover:text-red-400"
                      >
                        <Trash2 className="h-3.5 w-3.5" />
                      </button>
                    )}
                  </div>
                </div>

                {tag.description && (
                  <p className="text-xs text-zinc-500 dark:text-zinc-400">{tag.description}</p>
                )}

                {/* Inline Alias Chips CRUD Bar (Formal + Draft) */}
                <div className="flex flex-wrap items-center gap-1.5">
                  <span className="text-[11px] text-zinc-400 dark:text-zinc-500">别名</span>

                  {aliases.map((alias, idx) => {
                    const isEditingThis =
                      editingAlias?.tagId === tag.id && editingAlias.index === idx;
                    const isAliasMatched =
                      Boolean(trimmedSearch) && matchedAliasSet.has(alias.toLowerCase());

                    if (isEditingThis) {
                      return (
                        <span
                          key={`${alias}-${idx}`}
                          className="inline-flex items-center gap-1 rounded-md border border-zinc-400 bg-white px-1.5 py-0.5 dark:border-zinc-500 dark:bg-zinc-950"
                        >
                          <input
                            type="text"
                            aria-label={`编辑别名 ${alias}`}
                            value={editingAlias.value}
                            onChange={(e) =>
                              setEditingAlias((prev) =>
                                prev ? { ...prev, value: e.target.value } : null,
                              )
                            }
                            onKeyDown={(e) => handleEditAliasKeyDown(tag, e)}
                            autoFocus
                            className="w-28 bg-transparent text-[11px] text-zinc-900 outline-none dark:text-zinc-100"
                          />
                          <button
                            type="button"
                            aria-label="保存别名修改"
                            onClick={() => submitEditAlias(tag)}
                            className="rounded p-0.5 text-zinc-500 hover:text-zinc-900 dark:hover:text-zinc-100"
                          >
                            <Check className="h-3 w-3" />
                          </button>
                          <button
                            type="button"
                            aria-label="取消别名修改"
                            onClick={() => {
                              setEditingAlias(null);
                              setRowError(tag.id, "");
                            }}
                            className="rounded p-0.5 text-zinc-400 hover:text-zinc-700 dark:hover:text-zinc-200"
                          >
                            <X className="h-3 w-3" />
                          </button>
                        </span>
                      );
                    }

                    return (
                      <span
                        key={`${alias}-${idx}`}
                        data-testid={`alias-chip-${tag.id}-${idx}`}
                        data-highlighted={isAliasMatched ? "true" : "false"}
                        className={`inline-flex items-center gap-1 rounded-md border px-1.5 py-0.5 text-[11px] transition ${
                          isAliasMatched
                            ? "border-amber-300 bg-amber-50/90 text-amber-950 dark:border-amber-700 dark:bg-amber-950/50 dark:text-amber-100"
                            : "border-zinc-200 bg-zinc-50 text-zinc-700 dark:border-zinc-700 dark:bg-zinc-800/70 dark:text-zinc-200"
                        }`}
                      >
                        <button
                          type="button"
                          title="点击编辑别名"
                          onClick={() => {
                            setAddingAliasTagId(null);
                            setRowError(tag.id, "");
                            setEditingAlias({
                              tagId: tag.id,
                              index: idx,
                              original: alias,
                              value: alias,
                            });
                          }}
                          className="max-w-44 truncate text-left hover:underline"
                        >
                          {isAliasMatched ? highlightSubstring(alias, trimmedSearch, false) : alias}
                        </button>

                        <button
                          type="button"
                          title="设为主名（旧主名移至首个别名）"
                          aria-label={`将 ${alias} 设为主名`}
                          disabled={patchTagMutation.isPending}
                          onClick={() => {
                            setRowError(tag.id, "");
                            patchTagMutation.mutate({
                              id: tag.id,
                              body: { promote_alias: alias },
                            });
                          }}
                          className="inline-flex items-center gap-0.5 rounded px-1 py-0.5 text-[10px] text-zinc-500 transition hover:bg-zinc-200/80 hover:text-zinc-900 dark:text-zinc-400 dark:hover:bg-zinc-700 dark:hover:text-zinc-100"
                        >
                          <ArrowUpRight className="h-2.5 w-2.5" />
                          <span>设为主名</span>
                        </button>

                        <button
                          type="button"
                          title="删除别名"
                          aria-label={`删除别名 ${alias}`}
                          disabled={patchTagMutation.isPending}
                          onClick={() => {
                            setRowError(tag.id, "");
                            patchTagMutation.mutate({
                              id: tag.id,
                              body: { remove_aliases: [alias] },
                            });
                          }}
                          className="rounded p-0.5 text-zinc-400 transition hover:bg-red-100 hover:text-red-600 dark:hover:bg-red-950/50 dark:hover:text-red-400"
                        >
                          <X className="h-2.5 w-2.5" />
                        </button>
                      </span>
                    );
                  })}

                  {/* Inline + 添加别名 input */}
                  {addingAliasTagId === tag.id ? (
                    <span className="inline-flex items-center gap-1 rounded-md border border-zinc-400 bg-white px-1.5 py-0.5 dark:border-zinc-500 dark:bg-zinc-950">
                      <input
                        type="text"
                        aria-label={`为 ${tag.name} 输入新别名`}
                        value={addingAliasText}
                        onChange={(e) => handleAddAliasChange(tag, e.target.value)}
                        onKeyDown={(e) => handleAddAliasKeyDown(tag, e)}
                        placeholder="输入别名，回车或逗号保存"
                        autoFocus
                        className="w-40 bg-transparent text-[11px] text-zinc-900 outline-none placeholder:text-zinc-400 dark:text-zinc-100"
                      />
                      <button
                        type="button"
                        aria-label="取消添加别名"
                        onClick={() => {
                          setAddingAliasTagId(null);
                          setAddingAliasText("");
                          setRowError(tag.id, "");
                        }}
                        className="rounded p-0.5 text-zinc-400 hover:text-zinc-700 dark:hover:text-zinc-200"
                      >
                        <X className="h-3 w-3" />
                      </button>
                    </span>
                  ) : (
                    <button
                      type="button"
                      aria-label={`为 ${tag.name} 添加别名`}
                      onClick={() => {
                        setEditingAlias(null);
                        setRowError(tag.id, "");
                        setAddingAliasTagId(tag.id);
                        setAddingAliasText("");
                      }}
                      className="inline-flex items-center gap-0.5 rounded-md border border-dashed border-zinc-300 px-1.5 py-0.5 text-[11px] text-zinc-500 transition hover:border-zinc-400 hover:text-zinc-800 dark:border-zinc-700 dark:text-zinc-400 dark:hover:border-zinc-500 dark:hover:text-zinc-200"
                    >
                      <Plus className="h-2.5 w-2.5" />
                      添加别名
                    </button>
                  )}
                </div>

                {/* Inline Row Error */}
                {rowError && (
                  <p role="alert" className="text-xs text-red-600 dark:text-red-400">
                    {rowError}
                  </p>
                )}

                {/* Inline Edit Tag Panel */}
                {editingTagId === tag.id && (
                  <form
                    onSubmit={(e) => {
                      e.preventDefault();
                      submitEditTag(tag);
                    }}
                    className="mt-2 space-y-2.5 rounded-lg border border-zinc-200 bg-zinc-50 p-3 dark:border-zinc-800 dark:bg-zinc-950"
                  >
                    <div className="grid grid-cols-1 gap-2 sm:grid-cols-3">
                      <input
                        type="text"
                        aria-label="编辑标签主名"
                        value={editName}
                        onChange={(e) => setEditName(e.target.value)}
                        placeholder="主名（如 tech/soft-router、软路由）"
                        className="rounded-md border border-zinc-200 bg-white px-2.5 py-1.5 font-mono text-xs outline-none sm:col-span-2 dark:border-zinc-800 dark:bg-zinc-900"
                      />
                      <select
                        aria-label="编辑标签状态"
                        value={editStatus}
                        onChange={(e) => setEditStatus(e.target.value as "formal" | "draft")}
                        className="rounded-md border border-zinc-200 bg-white px-2.5 py-1.5 text-xs outline-none dark:border-zinc-800 dark:bg-zinc-900"
                      >
                        <option value="formal">正式标签</option>
                        <option value="draft">草稿标签</option>
                      </select>
                    </div>

                    <label className="flex items-center gap-1.5 text-xs text-zinc-600 dark:text-zinc-400">
                      <input
                        type="checkbox"
                        checked={editKeepOldAsAlias}
                        onChange={(e) => setEditKeepOldAsAlias(e.target.checked)}
                      />
                      将旧主名保留为别名
                    </label>

                    <div className="grid grid-cols-1 gap-2 sm:grid-cols-2">
                      <input
                        type="text"
                        aria-label="编辑标签描述"
                        value={editDescription}
                        onChange={(e) => setEditDescription(e.target.value)}
                        placeholder="用途描述（可选）"
                        className="rounded-md border border-zinc-200 bg-white px-2.5 py-1.5 text-xs outline-none dark:border-zinc-800 dark:bg-zinc-900"
                      />
                      <select
                        aria-label="父级标签"
                        value={editParentId}
                        disabled={hasChildren}
                        title={hasChildren ? "该标签已有子标签，不能再设为其他标签的子级" : undefined}
                        onChange={(e) => setEditParentId(e.target.value)}
                        className="rounded-md border border-zinc-200 bg-white px-2.5 py-1.5 font-mono text-xs text-zinc-600 outline-none disabled:opacity-50 dark:border-zinc-800 dark:bg-zinc-900 dark:text-zinc-300"
                      >
                        <option value="">父级标签：无（顶级）</option>
                        {topLevelTags
                          .filter((candidate) => candidate.id !== tag.id)
                          .map((candidate) => (
                            <option key={candidate.id} value={candidate.id}>
                              父级：#{candidate.name}
                            </option>
                          ))}
                      </select>
                    </div>

                    <div className="flex justify-end gap-2">
                      <button
                        type="button"
                        onClick={() => {
                          setEditingTagId(null);
                          setRowError(tag.id, "");
                        }}
                        className="rounded-md border border-zinc-200 px-2.5 py-1 text-xs text-zinc-600 dark:border-zinc-700 dark:text-zinc-300"
                      >
                        取消
                      </button>
                      <button
                        type="submit"
                        disabled={!editName.trim() || patchTagMutation.isPending}
                        className="rounded-md bg-zinc-900 px-3 py-1 text-xs font-medium text-white disabled:opacity-40 dark:bg-zinc-100 dark:text-zinc-900"
                      >
                        保存修改
                      </button>
                    </div>
                  </form>
                )}

                {/* Inline Merge Tag Panel */}
                {mergingTagId === tag.id && (
                  <div className="mt-2 flex flex-wrap items-center gap-2 rounded-lg border border-zinc-200 bg-zinc-50 p-3 text-xs dark:border-zinc-800 dark:bg-zinc-950">
                    <span className="text-zinc-500">合并至：</span>
                    <select
                      aria-label="合并目标标签"
                      value={mergeTargetId}
                      onChange={(e) => setMergeTargetId(e.target.value)}
                      className="rounded-md border border-zinc-200 bg-white px-2.5 py-1 font-mono text-xs outline-none dark:border-zinc-800 dark:bg-zinc-900"
                    >
                      {tags
                        .filter((t) => t.id !== tag.id)
                        .map((t) => (
                          <option key={t.id} value={t.id}>
                            #{t.name} [{t.status === "formal" ? "正式" : "草稿"}]
                          </option>
                        ))}
                    </select>
                    <label className="flex items-center gap-1.5 text-zinc-600 dark:text-zinc-400">
                      <input
                        type="checkbox"
                        checked={mergeAddAlias}
                        onChange={(e) => setMergeAddAlias(e.target.checked)}
                      />
                      原主名与别名并入目标别名
                    </label>
                    <div className="ml-auto flex gap-2">
                      <button
                        type="button"
                        onClick={() => {
                          setMergingTagId(null);
                          setRowError(tag.id, "");
                        }}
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
                        className="rounded-md bg-zinc-900 px-3 py-1 text-xs font-medium text-white disabled:opacity-40 dark:bg-zinc-100 dark:text-zinc-900"
                      >
                        确认合并
                      </button>
                    </div>
                  </div>
                )}
              </div>
            );
          })}
        </div>
      )}
    </div>
  );
}
