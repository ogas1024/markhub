import { useMemo, useState } from "react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import {
  LayoutGrid,
  List,
  Plus,
  Search,
  Table2,
  X,
} from "lucide-react";
import { api, extractErrorDetail } from "../../api/client";
import {
  buildFolderPathMap,
  flattenFolderTree,
  tagPrimaryName,
} from "../../lib/format";
import type {
  DraftTagStatsDTO,
  FolderDTO,
  FolderTreeNodeDTO,
  ItemDTO,
  ItemKind,
  TagDTO,
  TagDisplayMode,
  ViewMode,
} from "../../lib/types";
import { DraftTagsPanel } from "./DraftTagsPanel";
import { ItemDetailDrawer } from "./ItemDetailDrawer";
import { ItemViews } from "./ItemViews";
import type { WorkbenchScope } from "./Sidebar";

const PAGE_SIZE = 50;
const EMPTY_ID_SET = new Set<string>();

function getScopeKey(scope: WorkbenchScope): string {
  switch (scope.type) {
    case "folder":
      return `folder:${scope.folderId}`;
    case "tag":
      return `tag:${scope.tagId}`;
    default:
      return scope.type;
  }
}

export function WorkbenchPage({
  scope,
  onSelectScope,
  searchQueryText,
  onSearchQueryTextChange,
  onOpenCommandPalette,
  onOpenQuickSave,
  selectedItem,
  onSelectItem,
  folders,
  folderTree,
  tags,
  draftStats,
  tagDisplay,
}: {
  scope: WorkbenchScope;
  onSelectScope: (next: WorkbenchScope) => void;
  searchQueryText: string;
  onSearchQueryTextChange: (q: string) => void;
  onOpenCommandPalette: () => void;
  onOpenQuickSave: () => void;
  selectedItem: ItemDTO | null;
  onSelectItem: (item: ItemDTO | null) => void;
  folders: FolderDTO[];
  folderTree: FolderTreeNodeDTO[];
  tags: TagDTO[];
  draftStats?: DraftTagStatsDTO;
  tagDisplay: TagDisplayMode;
}) {
  const qc = useQueryClient();
  const scopeKey = getScopeKey(scope);
  const [viewMode, setViewMode] = useState<ViewMode>("list");
  const [platformFilter, setPlatformFilter] = useState("");
  const [kindFilter, setKindFilter] = useState<"" | ItemKind>("");
  const [sortBy, setSortBy] = useState<"created_at" | "updated_at" | "source_created_at" | "title">("created_at");
  const [pageState, setPageState] = useState<{ key: string; offset: number }>({
    key: scopeKey,
    offset: 0,
  });
  const [selectionState, setSelectionState] = useState<{ key: string; ids: Set<string> }>({
    key: scopeKey,
    ids: new Set(),
  });
  const [batchFolderId, setBatchFolderId] = useState<string>("__unchanged__");
  const [batchAddTag, setBatchAddTag] = useState("");
  const [actionError, setActionError] = useState("");

  const offset = pageState.key === scopeKey ? pageState.offset : 0;
  const setOffset = (next: number) => setPageState({ key: scopeKey, offset: next });
  const selectedIds = selectionState.key === scopeKey ? selectionState.ids : EMPTY_ID_SET;
  const setSelectedIds = (updater: Set<string> | ((prev: Set<string>) => Set<string>)) => {
    setSelectionState((prev) => {
      const base = prev.key === scopeKey ? prev.ids : new Set<string>();
      const next = typeof updater === "function" ? updater(base) : updater;
      return { key: scopeKey, ids: next };
    });
  };

  const folderOptions = useMemo(() => flattenFolderTree(folderTree), [folderTree]);
  const folderPathMap = useMemo(() => buildFolderPathMap(folders), [folders]);

  const isDraftView = scope.type === "draft_tags";
  const isTrash = scope.type === "trash";

  const itemsQuery = useQuery({
    queryKey: [
      "items",
      scope,
      searchQueryText.trim(),
      platformFilter,
      kindFilter,
      sortBy,
      offset,
    ],
    enabled: !isDraftView,
    queryFn: async () => {
      const { data, error } = await api.GET("/api/v1/items", {
        params: {
          query: {
            ...(scope.type === "inbox" ? { inbox: true } : {}),
            ...(scope.type === "trash" ? { trash: true } : {}),
            ...(scope.type === "folder" ? { folder_id: scope.folderId, include_subfolders: true } : {}),
            ...(scope.type === "tag" ? { tag_id: scope.tagId } : {}),
            ...(platformFilter ? { platform: platformFilter } : {}),
            ...(kindFilter ? { kind: kindFilter } : {}),
            ...(searchQueryText.trim() ? { q: searchQueryText.trim() } : {}),
            sort_by: sortBy,
            sort_dir: sortBy === "title" ? "asc" : "desc",
            limit: PAGE_SIZE,
            offset,
          },
        },
      });
      if (error || !data) throw error ?? new Error("加载条目失败");
      return data;
    },
  });

  const restoreMutation = useMutation({
    mutationFn: async (id: string) => {
      const { error } = await api.POST("/api/v1/items/{id}/restore", {
        params: { path: { id } },
      });
      if (error) throw error;
    },
    onSuccess: () => {
      setActionError("");
      void qc.invalidateQueries({ queryKey: ["items"] });
      void qc.invalidateQueries({ queryKey: ["folders"] });
    },
    onError: (err) => setActionError(extractErrorDetail(err)),
  });

  const purgeMutation = useMutation({
    mutationFn: async (id: string) => {
      const { error } = await api.DELETE("/api/v1/items/{id}/purge", {
        params: { path: { id } },
      });
      if (error) throw error;
    },
    onSuccess: () => {
      setActionError("");
      void qc.invalidateQueries({ queryKey: ["items"] });
      void qc.invalidateQueries({ queryKey: ["folders"] });
      void qc.invalidateQueries({ queryKey: ["tombstones"] });
    },
    onError: (err) => setActionError(extractErrorDetail(err)),
  });

  const batchMutation = useMutation({
    mutationFn: async () => {
      const ids = Array.from(selectedIds);
      if (ids.length === 0) return;
      const body: {
        item_ids: string[];
        folder_id?: string | null;
        add_tags?: string[];
        create_draft_tags?: boolean;
      } = { item_ids: ids };
      if (batchFolderId !== "__unchanged__") {
        body.folder_id = batchFolderId === "__inbox__" ? null : batchFolderId;
      }
      if (batchAddTag.trim()) {
        body.add_tags = [batchAddTag.trim()];
        body.create_draft_tags = true;
      }
      const { error } = await api.POST("/api/v1/items/batch", { body });
      if (error) throw error;
    },
    onSuccess: () => {
      setSelectedIds(new Set());
      setBatchFolderId("__unchanged__");
      setBatchAddTag("");
      setActionError("");
      void qc.invalidateQueries({ queryKey: ["items"] });
      void qc.invalidateQueries({ queryKey: ["folders"] });
      void qc.invalidateQueries({ queryKey: ["tags"] });
    },
    onError: (err) => setActionError(extractErrorDetail(err)),
  });

  const heading = useMemo(() => {
    switch (scope.type) {
      case "all":
        return "全部条目";
      case "inbox":
        return "收件箱";
      case "draft_tags":
        return "草稿标签";
      case "trash":
        return "回收站";
      case "folder":
        return folderPathMap.get(scope.folderId) || "文件夹";
      case "tag": {
        const tag = tags.find((t) => t.id === scope.tagId);
        return tag ? `#${tagPrimaryName(tag, tagDisplay)}` : "标签";
      }
    }
  }, [scope, folderPathMap, tags, tagDisplay]);

  const items = itemsQuery.data?.items ?? [];
  const total = itemsQuery.data?.total ?? 0;

  const toggleSelectId = (id: string) => {
    setSelectedIds((prev) => {
      const next = new Set(prev);
      if (next.has(id)) next.delete(id);
      else next.add(id);
      return next;
    });
  };

  return (
    <div className="flex h-full min-w-0 flex-1 overflow-hidden">
      <div className="flex min-w-0 flex-1 flex-col overflow-hidden">
        <header className="flex shrink-0 flex-wrap items-center justify-between gap-2.5 border-b border-zinc-200 bg-white px-5 py-2.5 dark:border-zinc-800 dark:bg-zinc-950">
          <div className="flex min-w-0 items-center gap-2">
            <h1 className="truncate text-sm font-semibold tracking-tight text-zinc-950 dark:text-zinc-50">
              {heading}
            </h1>
            {!isDraftView && (
              <span className="rounded-md bg-zinc-100 px-1.5 py-0.5 font-mono text-[11px] tabular-nums text-zinc-500 dark:bg-zinc-900 dark:text-zinc-400">
                {total}
              </span>
            )}
          </div>

          <div className="flex flex-1 flex-wrap items-center justify-end gap-2">
            {!isDraftView && (
              <div className="relative flex min-w-48 max-w-xs flex-1 items-center">
                <Search className="pointer-events-none absolute left-2.5 h-3.5 w-3.5 text-zinc-400" />
                <input
                  type="search"
                  aria-label="检索书签元数据"
                  value={searchQueryText}
                  onChange={(e) => {
                    onSearchQueryTextChange(e.target.value);
                    setOffset(0);
                  }}
                  placeholder="检索标题、笔记、别名、README…"
                  className="w-full rounded-lg border border-zinc-200 bg-zinc-50/70 py-1.5 pr-14 pl-8 text-xs outline-none transition focus:border-zinc-500 focus:bg-white dark:border-zinc-800 dark:bg-zinc-900 dark:focus:bg-zinc-950"
                />
                {searchQueryText ? (
                  <button
                    type="button"
                    aria-label="清空搜索"
                    onClick={() => {
                      onSearchQueryTextChange("");
                      setOffset(0);
                    }}
                    className="absolute right-8 rounded p-0.5 text-zinc-400 hover:text-zinc-700 dark:hover:text-zinc-200"
                  >
                    <X className="h-3 w-3" />
                  </button>
                ) : null}
                <button
                  type="button"
                  onClick={onOpenCommandPalette}
                  title="打开全局命令面板 (⌘K)"
                  className="absolute right-1.5 rounded border border-zinc-200 bg-white px-1.5 py-0.5 font-mono text-[10px] text-zinc-400 transition hover:text-zinc-700 dark:border-zinc-700 dark:bg-zinc-800 dark:hover:text-zinc-200"
                >
                  ⌘K
                </button>
              </div>
            )}

            <button
              type="button"
              onClick={onOpenQuickSave}
              className="inline-flex shrink-0 items-center gap-1.5 rounded-lg bg-zinc-900 px-3 py-1.5 text-xs font-medium text-white transition hover:bg-zinc-800 dark:bg-zinc-100 dark:text-zinc-900 dark:hover:bg-zinc-200"
            >
              <Plus className="h-3.5 w-3.5" />
              保存链接
            </button>
          </div>
        </header>

        {!isDraftView && (
          <div className="flex shrink-0 flex-wrap items-center justify-between gap-2 border-b border-zinc-200/80 bg-zinc-50/50 px-5 py-2 text-xs dark:border-zinc-800/80 dark:bg-zinc-950/60">
            <div className="flex flex-wrap items-center gap-2">
              <select
                aria-label="按平台筛选"
                value={platformFilter}
                onChange={(e) => {
                  setPlatformFilter(e.target.value);
                  setOffset(0);
                }}
                className="rounded-md border border-zinc-200 bg-white px-2 py-1 text-xs outline-none dark:border-zinc-800 dark:bg-zinc-900"
              >
                <option value="">全部平台</option>
                <option value="bilibili">B 站</option>
                <option value="github">GitHub</option>
                <option value="youtube">YouTube</option>
                <option value="x">X</option>
                <option value="linuxdo">Linux.DO</option>
                <option value="nodeseek">NodeSeek</option>
                <option value="reddit">Reddit</option>
                <option value="web">网页</option>
              </select>

              <select
                aria-label="按类型筛选"
                value={kindFilter}
                onChange={(e) => {
                  const next = e.target.value as "" | ItemKind;
                  setKindFilter(next);
                  setOffset(0);
                  if (next === "video") setViewMode("card");
                  else if (next === "repo") setViewMode("table");
                }}
                className="rounded-md border border-zinc-200 bg-white px-2 py-1 text-xs outline-none dark:border-zinc-800 dark:bg-zinc-900"
              >
                <option value="">全部类型</option>
                <option value="video">视频 (video)</option>
                <option value="repo">仓库 (repo)</option>
                <option value="account">账号 (account)</option>
                <option value="link">链接 (link)</option>
              </select>

              <select
                aria-label="排序方式"
                value={sortBy}
                onChange={(e) => {
                  setSortBy(e.target.value as typeof sortBy);
                  setOffset(0);
                }}
                className="rounded-md border border-zinc-200 bg-white px-2 py-1 text-xs outline-none dark:border-zinc-800 dark:bg-zinc-900"
              >
                <option value="created_at">按收录时间</option>
                <option value="source_created_at">按原平台时间</option>
                <option value="updated_at">按最近编辑</option>
                <option value="title">按标题</option>
              </select>
            </div>

            <div
              role="group"
              aria-label="切换展示视图"
              className="inline-flex rounded-lg border border-zinc-200 bg-white p-0.5 dark:border-zinc-800 dark:bg-zinc-900"
            >
              {(
                [
                  { id: "list", label: "列表", icon: List },
                  { id: "card", label: "视频卡片", icon: LayoutGrid },
                  { id: "table", label: "仓库表格", icon: Table2 },
                ] as const
              ).map(({ id, label, icon: Icon }) => (
                <button
                  key={id}
                  type="button"
                  onClick={() => setViewMode(id)}
                  className={`inline-flex items-center gap-1 rounded-md px-2 py-1 text-[11px] transition ${
                    viewMode === id
                      ? "bg-zinc-900 font-medium text-white dark:bg-zinc-100 dark:text-zinc-900"
                      : "text-zinc-500 hover:text-zinc-900 dark:text-zinc-400 dark:hover:text-zinc-100"
                  }`}
                >
                  <Icon className="h-3 w-3" />
                  <span className="hidden sm:inline">{label}</span>
                </button>
              ))}
            </div>
          </div>
        )}

        <div className="flex-1 overflow-y-auto px-5 py-4">
          {actionError && (
            <p role="alert" className="mb-3 rounded-lg border border-red-200 bg-red-50 px-3 py-2 text-xs text-red-700 dark:border-red-900 dark:bg-red-950/40 dark:text-red-300">
              {actionError}
            </p>
          )}

          {isDraftView ? (
            <DraftTagsPanel
              tags={tags}
              stats={draftStats}
              onSelectTagFilter={(tagId) => {
                onSelectScope({ type: "tag", tagId });
                setOffset(0);
              }}
            />
          ) : (
            <div className="space-y-3">
              {isTrash && (
                <div className="rounded-xl border border-zinc-200 bg-zinc-50 px-4 py-2.5 text-xs text-zinc-600 dark:border-zinc-800 dark:bg-zinc-900 dark:text-zinc-400">
                  回收站中的条目可随时还原；点击「彻底清除」将永久删除并写入墓碑（Tombstone），防止后续平台导入再次拉回。
                </div>
              )}

              {!isTrash && selectedIds.size > 0 && (
                <div className="flex flex-wrap items-center gap-2 rounded-xl border border-zinc-300 bg-zinc-100/80 px-3.5 py-2 text-xs dark:border-zinc-700 dark:bg-zinc-900">
                  <span className="font-mono font-medium tabular-nums text-zinc-800 dark:text-zinc-200">
                    已选 {selectedIds.size} 项
                  </span>
                  <select
                    aria-label="批量移动到文件夹"
                    value={batchFolderId}
                    onChange={(e) => setBatchFolderId(e.target.value)}
                    className="rounded-md border border-zinc-200 bg-white px-2 py-1 text-xs outline-none dark:border-zinc-700 dark:bg-zinc-950"
                  >
                    <option value="__unchanged__">保持原文件夹</option>
                    <option value="__inbox__">移至收件箱 (Inbox)</option>
                    {folderOptions.map((f) => (
                      <option key={f.id} value={f.id}>
                        移至 {f.path}
                      </option>
                    ))}
                  </select>
                  <input
                    type="text"
                    value={batchAddTag}
                    onChange={(e) => setBatchAddTag(e.target.value)}
                    placeholder="批量追加标签名（可选）"
                    className="w-44 rounded-md border border-zinc-200 bg-white px-2.5 py-1 text-xs outline-none dark:border-zinc-700 dark:bg-zinc-950"
                  />
                  <button
                    type="button"
                    disabled={
                      batchMutation.isPending ||
                      (batchFolderId === "__unchanged__" && !batchAddTag.trim())
                    }
                    onClick={() => batchMutation.mutate()}
                    className="rounded-md bg-zinc-900 px-2.5 py-1 text-xs font-medium text-white disabled:opacity-40 dark:bg-zinc-100 dark:text-zinc-900"
                  >
                    {batchMutation.isPending ? "执行中…" : "应用批量调整"}
                  </button>
                  <button
                    type="button"
                    onClick={() => setSelectedIds(new Set())}
                    className="ml-auto text-zinc-500 hover:text-zinc-900 dark:hover:text-zinc-100"
                  >
                    取消选择
                  </button>
                </div>
              )}

              {itemsQuery.isPending ? (
                <div className="py-16 text-center text-xs text-zinc-400">正在加载条目…</div>
              ) : itemsQuery.isError ? (
                <div className="rounded-xl border border-red-200 bg-red-50/70 p-4 text-xs text-red-700 dark:border-red-900 dark:bg-red-950/40 dark:text-red-300">
                  {extractErrorDetail(itemsQuery.error, "加载条目失败")}
                </div>
              ) : (
                <ItemViews
                  items={items}
                  viewMode={viewMode}
                  selectedItemId={selectedItem?.id}
                  selectedIds={selectedIds}
                  onToggleSelectId={toggleSelectId}
                  onSelectItem={onSelectItem}
                  onClickTag={(tagId) => {
                    onSelectScope({ type: "tag", tagId });
                    setOffset(0);
                  }}
                  tagDisplay={tagDisplay}
                  isTrash={isTrash}
                  onRestoreItem={(item) => restoreMutation.mutate(item.id)}
                  onPurgeItem={(item) => {
                    if (window.confirm(`确认彻底清除「${item.title}」并写入墓碑？`)) {
                      purgeMutation.mutate(item.id);
                    }
                  }}
                />
              )}

              {total > PAGE_SIZE && (
                <div className="flex items-center justify-between pt-2 text-xs text-zinc-500">
                  <span className="font-mono tabular-nums">
                    第 {offset + 1}–{Math.min(offset + PAGE_SIZE, total)} / 共 {total} 条
                  </span>
                  <div className="flex gap-2">
                    <button
                      type="button"
                      disabled={offset === 0}
                      onClick={() => setOffset(Math.max(0, offset - PAGE_SIZE))}
                      className="rounded-lg border border-zinc-200 px-3 py-1 transition hover:bg-zinc-50 disabled:opacity-40 dark:border-zinc-800 dark:hover:bg-zinc-900"
                    >
                      上一页
                    </button>
                    <button
                      type="button"
                      disabled={offset + PAGE_SIZE >= total}
                      onClick={() => setOffset(offset + PAGE_SIZE)}
                      className="rounded-lg border border-zinc-200 px-3 py-1 transition hover:bg-zinc-50 disabled:opacity-40 dark:border-zinc-800 dark:hover:bg-zinc-900"
                    >
                      下一页
                    </button>
                  </div>
                </div>
              )}
            </div>
          )}
        </div>
      </div>

      {selectedItem && (
        <ItemDetailDrawer
          key={selectedItem.id}
          item={selectedItem}
          folderOptions={folderOptions}
          allTags={tags}
          tagDisplay={tagDisplay}
          onClose={() => onSelectItem(null)}
          onUpdated={(updated) => onSelectItem(updated)}
          onRemoved={() => onSelectItem(null)}
        />
      )}
    </div>
  );
}
