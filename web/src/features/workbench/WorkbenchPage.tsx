import { useCallback, useEffect, useMemo, useRef, useState, type MouseEvent } from "react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import {
  AlertTriangle,
  Copy,
  ExternalLink,
  Folder,
  FolderInput,
  Inbox,
  LayoutGrid,
  List,
  Lock,
  Pencil,
  Plus,
  RefreshCw,
  RotateCcw,
  Search,
  Sparkles,
  Table2,
  Trash2,
  X,
} from "lucide-react";
import { api, extractErrorDetail } from "../../api/client";
import {
  ContextMenu,
  type ContextMenuEntry,
} from "../../components/ContextMenu";
import {
  shouldBypassContextMenu,
  type ContextMenuAnchor,
} from "../../lib/contextMenu";
import {
  buildFolderPathMap,
  flattenFolderTree,
  safeExternalHref,
} from "../../lib/format";
import { triggerMissingThumbnailRefresh } from "../../lib/thumbnail";
import {
  readStoredViewMode,
  writeStoredViewMode,
} from "../../lib/viewMode";
import type {
  DraftTagStatsDTO,
  FolderDTO,
  FolderTreeNodeDTO,
  ItemDTO,
  ItemKind,
  SmartListDTO,
  SmartListNodeDTO,
  SmartListSortBy,
  TagDTO,
  ViewMode,
} from "../../lib/types";
import { TagsPanel } from "./TagsPanel";
import { ItemDetailDrawer } from "./ItemDetailDrawer";
import { ItemViews } from "./ItemViews";
import type { WorkbenchScope } from "./Sidebar";

const PAGE_SIZE = 50;
const EMPTY_ID_SET = new Set<string>();

async function copyTextToClipboard(text: string): Promise<boolean> {
  try {
    if (navigator.clipboard && typeof navigator.clipboard.writeText === "function") {
      await navigator.clipboard.writeText(text);
      return true;
    }
  } catch {
    // Fallback to execCommand below.
  }
  try {
    const textarea = document.createElement("textarea");
    textarea.value = text;
    textarea.setAttribute("readonly", "");
    textarea.style.position = "fixed";
    textarea.style.opacity = "0";
    textarea.style.pointerEvents = "none";
    document.body.appendChild(textarea);
    textarea.select();
    const ok = document.execCommand("copy");
    textarea.remove();
    return ok;
  } catch {
    return false;
  }
}

function getScopeKey(scope: WorkbenchScope): string {
  switch (scope.type) {
    case "tags":
      return `tags:${scope.initialTab ?? "all"}`;
    case "folder":
      return `folder:${scope.folderId}`;
    case "tag":
      return `tag:${scope.tagId}`;
    case "smartlist":
      return `smartlist:${scope.smartListId}`;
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
  smartLists,
  tags,
  draftStats,
  aiConfigured = false,
  onEditSmartList,
  onCreateChildSmartList,
  onSaveAsSmartList,
  draggingItemIds,
  onItemDragStart,
  onItemDragEnd,
  selectionResetKey = 0,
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
  smartLists: SmartListDTO[];
  tags: TagDTO[];
  draftStats?: DraftTagStatsDTO;
  aiConfigured?: boolean;
  onEditSmartList: (smartList: SmartListDTO) => void;
  onCreateChildSmartList: (parentId: string) => void;
  onSaveAsSmartList: (initial: {
    initialName?: string;
    initialAst?: SmartListNodeDTO;
    initialViewMode?: ViewMode;
  }) => void;
  draggingItemIds?: Set<string>;
  onItemDragStart?: (itemIds: string[]) => void;
  onItemDragEnd?: () => void;
  selectionResetKey?: number;
}) {
  const qc = useQueryClient();
  const scopeKey = getScopeKey(scope);
  const activeSmartList = useMemo(
    () =>
      scope.type === "smartlist"
        ? smartLists.find((sl) => sl.id === scope.smartListId)
        : undefined,
    [scope, smartLists],
  );

  const [preferredViewMode, setPreferredViewMode] = useState<ViewMode>(() =>
    readStoredViewMode(),
  );
  const [smartListViewOverride, setSmartListViewOverride] = useState<{
    key: string;
    mode: ViewMode;
  } | null>(null);
  const [kindFilter, setKindFilter] = useState<"" | ItemKind>("");
  const [sortState, setSortState] = useState<{
    key: string;
    sortBy: SmartListSortBy;
    sortDir: "asc" | "desc";
  }>({
    key: scopeKey,
    sortBy: "created_at",
    sortDir: "desc",
  });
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
  const [toastMessage, setToastMessage] = useState("");
  const toastTimerRef = useRef<number | null>(null);
  const [itemContextMenu, setItemContextMenu] = useState<{
    item: ItemDTO;
    anchor: ContextMenuAnchor;
  } | null>(null);

  const showToast = useCallback((message: string) => {
    setToastMessage(message);
    if (toastTimerRef.current !== null) {
      window.clearTimeout(toastTimerRef.current);
    }
    toastTimerRef.current = window.setTimeout(() => {
      setToastMessage("");
      toastTimerRef.current = null;
    }, 2400);
  }, []);

  useEffect(() => {
    return () => {
      if (toastTimerRef.current !== null) {
        window.clearTimeout(toastTimerRef.current);
      }
    };
  }, []);

  const isTagsManagerView = scope.type === "tags" || scope.type === "draft_tags";
  const isTrash = scope.type === "trash";
  const isSmartList = scope.type === "smartlist";

  const viewMode: ViewMode = isSmartList
    ? smartListViewOverride?.key === scopeKey
      ? smartListViewOverride.mode
      : (activeSmartList?.view_mode ?? "list")
    : preferredViewMode;
  const setViewMode = (mode: ViewMode) => {
    if (isSmartList) {
      setSmartListViewOverride({ key: scopeKey, mode });
      return;
    }
    setPreferredViewMode(mode);
    writeStoredViewMode(mode);
  };

  const sortBy: SmartListSortBy =
    sortState.key === scopeKey
      ? sortState.sortBy
      : isSmartList && activeSmartList
        ? activeSmartList.sort_by
        : "created_at";
  const sortDir: "asc" | "desc" =
    sortState.key === scopeKey
      ? sortState.sortDir
      : isSmartList && activeSmartList
        ? activeSmartList.sort_dir
        : sortBy === "title"
          ? "asc"
          : "desc";
  const setSortBy = (nextSort: SmartListSortBy) =>
    setSortState({
      key: scopeKey,
      sortBy: nextSort,
      sortDir: nextSort === "title" ? "asc" : "desc",
    });

  const selectionKey = `${scopeKey}:${selectionResetKey}`;
  const offset = pageState.key === scopeKey ? pageState.offset : 0;
  const setOffset = (next: number) => setPageState({ key: scopeKey, offset: next });
  const selectedIds = selectionState.key === selectionKey ? selectionState.ids : EMPTY_ID_SET;
  const setSelectedIds = (updater: Set<string> | ((prev: Set<string>) => Set<string>)) => {
    setSelectionState((prev) => {
      const base = prev.key === selectionKey ? prev.ids : new Set<string>();
      const next = typeof updater === "function" ? updater(base) : updater;
      return { key: selectionKey, ids: next };
    });
  };

  const folderOptions = useMemo(() => flattenFolderTree(folderTree), [folderTree]);
  const folderPathMap = useMemo(() => buildFolderPathMap(folders), [folders]);

  const itemsQuery = useQuery({
    queryKey: [
      "items",
      scope,
      searchQueryText.trim(),
      kindFilter,
      sortBy,
      offset,
    ],
    enabled: !isTagsManagerView && !isSmartList,
    queryFn: async () => {
      const regularSortBy =
        sortBy === "stars" || sortBy === "duration" ? "created_at" : sortBy;
      const { data, error } = await api.GET("/api/v1/items", {
        params: {
          query: {
            ...(scope.type === "inbox" ? { inbox: true } : {}),
            ...(scope.type === "trash" ? { trash: true } : {}),
            ...(scope.type === "folder" ? { folder_id: scope.folderId, include_subfolders: true } : {}),
            ...(scope.type === "tag" ? { tag_id: scope.tagId } : {}),
            ...(kindFilter ? { kind: kindFilter } : {}),
            ...(searchQueryText.trim() ? { q: searchQueryText.trim() } : {}),
            sort_by: regularSortBy,
            sort_dir: regularSortBy === "title" ? "asc" : "desc",
            limit: PAGE_SIZE,
            offset,
          },
        },
      });
      if (error || !data) throw error ?? new Error("加载条目失败");
      return data;
    },
  });

  const smartListItemsQuery = useQuery({
    queryKey: [
      "smartlist-items",
      scope.type === "smartlist" ? scope.smartListId : "",
      searchQueryText.trim(),
      sortBy,
      sortDir,
      offset,
    ],
    enabled: isSmartList,
    queryFn: async () => {
      if (scope.type !== "smartlist") throw new Error("invalid scope");
      const { data, error } = await api.GET("/api/v1/smartlists/{id}/items", {
        params: {
          path: { id: scope.smartListId },
          query: {
            ...(searchQueryText.trim() ? { q: searchQueryText.trim() } : {}),
            sort_by: sortBy,
            sort_dir: sortDir,
            limit: PAGE_SIZE,
            offset,
          },
        },
      });
      if (error || !data) throw error ?? new Error("加载 SmartList 视图失败");
      return data;
    },
  });

  const saveLayoutMutation = useMutation({
    mutationFn: async () => {
      if (!activeSmartList) return;
      const { data, error } = await api.PATCH("/api/v1/smartlists/{id}", {
        params: { path: { id: activeSmartList.id } },
        body: {
          view_mode: viewMode,
          sort_by: sortBy,
          sort_dir: sortDir,
        },
      });
      if (error || !data) throw error ?? new Error("保存默认布局失败");
      return data;
    },
    onSuccess: () => {
      setSmartListViewOverride(null);
      void qc.invalidateQueries({ queryKey: ["smartlists"] });
      void qc.invalidateQueries({ queryKey: ["smartlist-items"] });
    },
    onError: (err) => setActionError(extractErrorDetail(err)),
  });

  const invalidateLibrary = () => {
    void qc.invalidateQueries({ queryKey: ["items"] });
    void qc.invalidateQueries({ queryKey: ["folders"] });
    void qc.invalidateQueries({ queryKey: ["tags"] });
    void qc.invalidateQueries({ queryKey: ["smartlists"] });
    void qc.invalidateQueries({ queryKey: ["smartlist-items"] });
  };

  const restoreMutation = useMutation({
    mutationFn: async (id: string) => {
      const { error } = await api.POST("/api/v1/items/{id}/restore", {
        params: { path: { id } },
      });
      if (error) throw error;
      return id;
    },
    onSuccess: (id) => {
      setActionError("");
      if (selectedItem?.id === id) {
        onSelectItem(null);
      }
      invalidateLibrary();
      showToast("已还原条目");
    },
    onError: (err) => setActionError(extractErrorDetail(err)),
  });

  const purgeMutation = useMutation({
    mutationFn: async (id: string) => {
      const { error } = await api.DELETE("/api/v1/items/{id}/purge", {
        params: { path: { id } },
      });
      if (error) throw error;
      return id;
    },
    onSuccess: (id) => {
      setActionError("");
      if (selectedItem?.id === id) {
        onSelectItem(null);
      }
      invalidateLibrary();
      void qc.invalidateQueries({ queryKey: ["tombstones"] });
      showToast("已彻底清除并写入墓碑");
    },
    onError: (err) => setActionError(extractErrorDetail(err)),
  });

  const moveSingleItemMutation = useMutation({
    mutationFn: async ({
      itemId,
      folderId,
      folderLabel,
    }: {
      itemId: string;
      folderId: string | null;
      folderLabel: string;
    }) => {
      const { data, error } = await api.PATCH("/api/v1/items/{id}", {
        params: { path: { id: itemId } },
        body: { folder_id: folderId },
      });
      if (error || !data) throw error ?? new Error("移动条目失败");
      return { item: data, folderLabel };
    },
    onSuccess: ({ item: updated, folderLabel }) => {
      setActionError("");
      if (selectedItem?.id === updated.id) {
        onSelectItem(updated);
      }
      invalidateLibrary();
      showToast(`已移至「${folderLabel}」`);
    },
    onError: (err) => setActionError(extractErrorDetail(err)),
  });

  const moveBatchItemsMutation = useMutation({
    mutationFn: async ({
      ids,
      folderId,
      folderLabel,
    }: {
      ids: string[];
      folderId: string | null;
      folderLabel: string;
    }) => {
      const { error } = await api.POST("/api/v1/items/batch", {
        body: {
          item_ids: ids,
          folder_id: folderId,
        },
      });
      if (error) throw error;
      return { ids, folderId, count: ids.length, folderLabel };
    },
    onSuccess: ({ ids, folderId, count, folderLabel }) => {
      setActionError("");
      setSelectedIds(new Set());
      if (selectedItem && ids.includes(selectedItem.id)) {
        const nextFolder = folderId ? folders.find((f) => f.id === folderId) : undefined;
        onSelectItem({
          ...selectedItem,
          folder_id: folderId ?? undefined,
          folder_name: nextFolder?.name,
        });
      }
      invalidateLibrary();
      showToast(`已将 ${count} 项移至「${folderLabel}」`);
    },
    onError: (err) => setActionError(extractErrorDetail(err)),
  });

  const refreshThumbnailMutation = useMutation({
    mutationFn: async (id: string) => {
      const { data, error } = await api.POST("/api/v1/items/{id}/thumbnail/refresh", {
        params: { path: { id } },
        body: { force: true },
      });
      if (error || !data) throw error ?? new Error("刷新缩略图失败");
      return data;
    },
    onSuccess: (res) => {
      setActionError("");
      void qc.invalidateQueries({ queryKey: ["items"] });
      void qc.invalidateQueries({ queryKey: ["smartlist-items"] });
      showToast(
        res.status === "already_present"
          ? "当前缩略图已存在"
          : "已加入缩略图刷新队列",
      );
    },
    onError: (err) => setActionError(extractErrorDetail(err)),
  });

  const softDeleteItemsMutation = useMutation({
    mutationFn: async (ids: string[]) => {
      for (const id of ids) {
        const { error } = await api.DELETE("/api/v1/items/{id}", {
          params: { path: { id } },
        });
        if (error) throw error;
      }
      return ids;
    },
    onSuccess: (ids) => {
      setActionError("");
      const deletedSet = new Set(ids);
      setSelectedIds((prev) => {
        const next = new Set(prev);
        for (const id of deletedSet) next.delete(id);
        return next;
      });
      if (selectedItem && deletedSet.has(selectedItem.id)) {
        onSelectItem(null);
      }
      invalidateLibrary();
      showToast(ids.length > 1 ? `已将 ${ids.length} 项移入回收站` : "已移入回收站");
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
      void qc.invalidateQueries({ queryKey: ["smartlists"] });
      void qc.invalidateQueries({ queryKey: ["smartlist-items"] });
    },
    onError: (err) => setActionError(extractErrorDetail(err)),
  });

  const resolvedSmartList = smartListItemsQuery.data?.smartlist ?? activeSmartList;
  const parentSmartList = useMemo(
    () =>
      resolvedSmartList?.parent_id
        ? smartLists.find((sl) => sl.id === resolvedSmartList.parent_id)
        : undefined,
    [resolvedSmartList, smartLists],
  );

  const heading = useMemo(() => {
    switch (scope.type) {
      case "all":
        return "全部条目";
      case "inbox":
        return "收件箱";
      case "tags":
        return "标签管理";
      case "draft_tags":
        return "草稿标签";
      case "trash":
        return "回收站";
      case "folder":
        return folderPathMap.get(scope.folderId) || "文件夹";
      case "tag": {
        const tag = tags.find((t) => t.id === scope.tagId);
        return tag ? `#${tag.name}` : "标签";
      }
      case "smartlist":
        return resolvedSmartList?.name || "SmartList 视图";
    }
  }, [scope, folderPathMap, tags, resolvedSmartList]);

  const activeQuery = isSmartList ? smartListItemsQuery : itemsQuery;
  const items = activeQuery.data?.items ?? [];
  const total = activeQuery.data?.total ?? 0;

  const canSaveCurrentAsSmartList =
    !isTagsManagerView &&
    !isTrash &&
    !isSmartList &&
    Boolean(
      searchQueryText.trim() ||
        kindFilter ||
        scope.type === "folder" ||
        scope.type === "tag" ||
        scope.type === "inbox",
    );

  const handleSaveCurrentFilterAsSmartList = () => {
    const clauses: SmartListNodeDTO[] = [];
    if (scope.type === "inbox") {
      clauses.push({ field: "inbox", op: "eq", value: true });
    } else if (scope.type === "folder") {
      clauses.push({ field: "folder_id", op: "eq", value: scope.folderId });
    } else if (scope.type === "tag") {
      clauses.push({ field: "tag_id", op: "eq", value: scope.tagId });
    }
    if (kindFilter) {
      clauses.push({ field: "kind", op: "eq", value: kindFilter });
    }
    if (searchQueryText.trim()) {
      clauses.push({ field: "keyword", op: "contains", value: searchQueryText.trim() });
    }
    const ast: SmartListNodeDTO =
      clauses.length === 0 ? {} : clauses.length === 1 ? clauses[0] : { and: clauses };
    onSaveAsSmartList({
      initialName: searchQueryText.trim() ? `检索：${searchQueryText.trim().slice(0, 24)}` : "",
      initialAst: ast,
      initialViewMode: kindFilter === "video" ? "card" : kindFilter === "repo" ? "table" : undefined,
    });
  };

  const smartListLayoutDirty =
    isSmartList &&
    Boolean(resolvedSmartList) &&
    (viewMode !== resolvedSmartList!.view_mode ||
      sortBy !== resolvedSmartList!.sort_by ||
      sortDir !== resolvedSmartList!.sort_dir);

  const hasBrokenSmartListRefs =
    isSmartList &&
    Boolean(
      (resolvedSmartList?.missing_folder_ids && resolvedSmartList.missing_folder_ids.length > 0) ||
        (resolvedSmartList?.missing_tag_ids && resolvedSmartList.missing_tag_ids.length > 0),
    );

  const toggleSelectId = (id: string) => {
    setSelectedIds((prev) => {
      const next = new Set(prev);
      if (next.has(id)) next.delete(id);
      else next.add(id);
      return next;
    });
  };

  const handleItemContextMenu = (item: ItemDTO, e: MouseEvent) => {
    if (shouldBypassContextMenu(e)) return;
    e.preventDefault();
    e.stopPropagation();
    setItemContextMenu({
      item,
      anchor: { x: e.clientX, y: e.clientY },
    });
  };

  const itemContextMenuEntries: ContextMenuEntry[] = (() => {
    if (!itemContextMenu) return [];
    const { item } = itemContextMenu;

    if (isTrash) {
      return [
        {
          id: "restore",
          label: "还原条目",
          icon: <RotateCcw className="h-3.5 w-3.5" />,
          onSelect: () => restoreMutation.mutate(item.id),
        },
        { type: "separator", id: "sep-trash" },
        {
          id: "purge",
          label: "彻底清除",
          icon: <Trash2 className="h-3.5 w-3.5" />,
          danger: true,
          onSelect: () => {
            if (window.confirm(`确认彻底清除「${item.title}」并写入墓碑？`)) {
              purgeMutation.mutate(item.id);
            }
          },
        },
      ];
    }

    const isMultiSelected = selectedIds.size > 1 && selectedIds.has(item.id);
    const buildMoveSubmenu = (
      currentFolderId: string | null | undefined,
      onPick: (targetFolderId: string | null, label: string) => void,
    ): ContextMenuEntry[] => {
      const submenu: ContextMenuEntry[] = [
        {
          id: "move-inbox",
          label: "收件箱 (Inbox)",
          icon: <Inbox className="h-3.5 w-3.5" />,
          active: currentFolderId === null,
          onSelect: () => onPick(null, "收件箱"),
        },
      ];
      if (folderOptions.length > 0) {
        submenu.push({ type: "separator", id: "sep-folders" });
        for (const f of folderOptions) {
          submenu.push({
            id: `move-folder-${f.id}`,
            label: f.path,
            icon: f.isPrivate ? (
              <Lock className="h-3.5 w-3.5" />
            ) : (
              <Folder className="h-3.5 w-3.5" />
            ),
            active: currentFolderId === f.id,
            onSelect: () => onPick(f.id, f.path),
          });
        }
      }
      return submenu;
    };

    if (isMultiSelected) {
      const batchIds = Array.from(selectedIds);
      const count = batchIds.length;
      return [
        { type: "header", id: "batch-header", label: `已选 ${count} 项` },
        {
          id: "batch-move",
          label: `移动已选 ${count} 项到文件夹…`,
          icon: <FolderInput className="h-3.5 w-3.5" />,
          children: buildMoveSubmenu(undefined, (folderId, folderLabel) => {
            moveBatchItemsMutation.mutate({ ids: batchIds, folderId, folderLabel });
          }),
        },
        { type: "separator", id: "sep-batch-trash" },
        {
          id: "batch-trash",
          label: `将已选 ${count} 项移入回收站`,
          icon: <Trash2 className="h-3.5 w-3.5" />,
          danger: true,
          onSelect: () => softDeleteItemsMutation.mutate(batchIds),
        },
        { type: "separator", id: "sep-batch-clear" },
        {
          id: "batch-clear",
          label: "取消选择",
          icon: <X className="h-3.5 w-3.5" />,
          onSelect: () => setSelectedIds(new Set()),
        },
      ];
    }

    const href = safeExternalHref(item.url);

    return [
      {
        id: "open-external",
        label: "在新标签页打开",
        icon: <ExternalLink className="h-3.5 w-3.5" />,
        disabled: !href,
        onSelect: () => {
          if (!href) return;
          triggerMissingThumbnailRefresh(item);
          window.open(href, "_blank", "noopener,noreferrer");
        },
      },
      {
        id: "copy-url",
        label: "复制链接",
        icon: <Copy className="h-3.5 w-3.5" />,
        onSelect: () => {
          void copyTextToClipboard(item.url).then((ok) => {
            showToast(ok ? "已复制链接" : "复制失败，请手动复制");
          });
        },
      },
      {
        id: "edit-detail",
        label: "编辑详情",
        icon: <Pencil className="h-3.5 w-3.5" />,
        onSelect: () => onSelectItem(item),
      },
      { type: "separator", id: "sep-organize" },
      {
        id: "move-folder",
        label: "移动到文件夹…",
        icon: <FolderInput className="h-3.5 w-3.5" />,
        children: buildMoveSubmenu(item.folder_id ?? null, (folderId, folderLabel) => {
          moveSingleItemMutation.mutate({ itemId: item.id, folderId, folderLabel });
        }),
      },
      {
        id: "refresh-thumbnail",
        label: "刷新缩略图",
        icon: <RefreshCw className="h-3.5 w-3.5" />,
        onSelect: () => refreshThumbnailMutation.mutate(item.id),
      },
      { type: "separator", id: "sep-danger" },
      {
        id: "move-to-trash",
        label: "移入回收站",
        icon: <Trash2 className="h-3.5 w-3.5" />,
        danger: true,
        onSelect: () => softDeleteItemsMutation.mutate([item.id]),
      },
    ];
  })();

  return (
    <div className="flex h-full min-w-0 flex-1 overflow-hidden">
      <div className="flex min-w-0 flex-1 flex-col overflow-hidden">
        <header className="flex shrink-0 flex-wrap items-center justify-between gap-2 border-b border-zinc-200 bg-white px-3 py-2.5 sm:px-5 dark:border-zinc-800 dark:bg-zinc-950">
          <div className="flex min-w-0 items-center gap-2">
            <h1 className="truncate text-sm font-semibold tracking-tight text-zinc-950 dark:text-zinc-50">
              {heading}
            </h1>
            {!isTagsManagerView && (
              <span className="rounded-md bg-zinc-100 px-1.5 py-0.5 font-mono text-[11px] tabular-nums text-zinc-500 dark:bg-zinc-900 dark:text-zinc-400">
                {total}
              </span>
            )}
          </div>

          <div className="flex min-w-0 flex-1 flex-wrap items-center justify-end gap-2">
            {!isTagsManagerView && (
              <div className="relative flex w-full min-w-0 flex-1 items-center sm:min-w-48 sm:max-w-xs">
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

        {!isTagsManagerView && (
          <div className="flex shrink-0 flex-wrap items-center justify-between gap-2 border-b border-zinc-200/80 bg-zinc-50/50 px-3 py-2 text-xs sm:px-5 dark:border-zinc-800/80 dark:bg-zinc-950/60">
            <div className="flex flex-wrap items-center gap-2">
              {!isSmartList && (
                <select
                  aria-label="按类型筛选"
                  value={kindFilter}
                  onChange={(e) => {
                    const next = e.target.value as "" | ItemKind;
                    setKindFilter(next);
                    setOffset(0);
                  }}
                  className="rounded-md border border-zinc-200 bg-white px-2 py-1 text-xs outline-none dark:border-zinc-800 dark:bg-zinc-900"
                >
                  <option value="">全部类型</option>
                  <option value="video">视频 (video)</option>
                  <option value="repo">仓库 (repo)</option>
                  <option value="account">账号 (account)</option>
                  <option value="link">链接 (link)</option>
                </select>
              )}

              <select
                aria-label="排序方式"
                value={sortBy}
                onChange={(e) => {
                  setSortBy(e.target.value as SmartListSortBy);
                  setOffset(0);
                }}
                className="rounded-md border border-zinc-200 bg-white px-2 py-1 text-xs outline-none dark:border-zinc-800 dark:bg-zinc-900"
              >
                <option value="created_at">按收录时间</option>
                <option value="source_created_at">按原平台时间</option>
                <option value="updated_at">按最近编辑</option>
                <option value="title">按标题</option>
                {isSmartList && <option value="stars">按 GitHub Stars</option>}
                {isSmartList && <option value="duration">按视频时长</option>}
              </select>

              {canSaveCurrentAsSmartList && (
                <button
                  type="button"
                  onClick={handleSaveCurrentFilterAsSmartList}
                  className="inline-flex items-center gap-1 rounded-md border border-zinc-200 bg-white px-2 py-1 text-[11px] text-zinc-700 transition hover:bg-zinc-100 dark:border-zinc-800 dark:bg-zinc-900 dark:text-zinc-200 dark:hover:bg-zinc-800"
                >
                  <Sparkles className="h-3 w-3 text-zinc-400" />
                  存为视图
                </button>
              )}

              {smartListLayoutDirty && (
                <button
                  type="button"
                  disabled={saveLayoutMutation.isPending}
                  onClick={() => saveLayoutMutation.mutate()}
                  className="rounded-md border border-zinc-300 bg-white px-2 py-1 text-[11px] font-medium text-zinc-800 transition hover:bg-zinc-100 dark:border-zinc-700 dark:bg-zinc-900 dark:text-zinc-200 dark:hover:bg-zinc-800"
                >
                  {saveLayoutMutation.isPending ? "保存中…" : "设为默认布局"}
                </button>
              )}
            </div>

            <div className="flex items-center gap-2">
              {isSmartList && resolvedSmartList && (
                <>
                  <button
                    type="button"
                    onClick={() => onCreateChildSmartList(resolvedSmartList.id)}
                    className="inline-flex items-center gap-1 rounded-md border border-zinc-200 bg-white px-2 py-1 text-[11px] text-zinc-600 transition hover:bg-zinc-100 dark:border-zinc-800 dark:bg-zinc-900 dark:text-zinc-300 dark:hover:bg-zinc-800"
                  >
                    <Plus className="h-3 w-3" />
                    子视图
                  </button>
                  <button
                    type="button"
                    onClick={() => onEditSmartList(resolvedSmartList)}
                    className="inline-flex items-center gap-1 rounded-md border border-zinc-200 bg-white px-2 py-1 text-[11px] text-zinc-700 transition hover:bg-zinc-100 dark:border-zinc-800 dark:bg-zinc-900 dark:text-zinc-200 dark:hover:bg-zinc-800"
                  >
                    <Pencil className="h-3 w-3" />
                    编辑视图
                  </button>
                </>
              )}

              <div
                role="group"
                aria-label="切换展示视图"
                className="inline-flex rounded-lg border border-zinc-200 bg-white p-0.5 dark:border-zinc-800 dark:bg-zinc-900"
              >
                {(
                  [
                    { id: "list", label: "列表", icon: List },
                    { id: "card", label: "卡片", icon: LayoutGrid },
                    { id: "table", label: "表格", icon: Table2 },
                  ] as const
                ).map(({ id, label, icon: Icon }) => (
                  <button
                    key={id}
                    type="button"
                    aria-pressed={viewMode === id}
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
          </div>
        )}

        {isSmartList && resolvedSmartList && (
          <div className="flex shrink-0 flex-wrap items-center justify-between gap-2 border-b border-zinc-200/70 bg-white px-3 py-1.5 text-[11px] text-zinc-500 sm:px-5 dark:border-zinc-800/70 dark:bg-zinc-950 dark:text-zinc-400">
            <div className="flex min-w-0 flex-wrap items-center gap-2">
              {parentSmartList && (
                <button
                  type="button"
                  onClick={() =>
                    onSelectScope({ type: "smartlist", smartListId: parentSmartList.id })
                  }
                  className="shrink-0 rounded bg-zinc-100 px-1.5 py-0.5 text-[10px] text-zinc-600 hover:bg-zinc-200 dark:bg-zinc-900 dark:text-zinc-300 dark:hover:bg-zinc-800"
                >
                  继承：{parentSmartList.name}
                </button>
              )}
              <code className="truncate font-mono text-[11px] text-zinc-600 dark:text-zinc-300">
                {resolvedSmartList.effective_text || "匹配全部活跃条目"}
              </code>
            </div>
            {hasBrokenSmartListRefs && (
              <button
                type="button"
                onClick={() => onEditSmartList(resolvedSmartList)}
                className="inline-flex shrink-0 items-center gap-1 rounded border border-amber-300 bg-amber-50 px-2 py-0.5 text-[11px] text-amber-800 dark:border-amber-800 dark:bg-amber-950/50 dark:text-amber-200"
              >
                <AlertTriangle className="h-3 w-3" />
                包含已删除的文件夹/标签引用，点击更新
              </button>
            )}
          </div>
        )}

        <div className="flex-1 overflow-y-auto px-3 py-3 sm:px-5 sm:py-4">
          {actionError && (
            <p role="alert" className="mb-3 rounded-lg border border-red-200 bg-red-50 px-3 py-2 text-xs text-red-700 dark:border-red-900 dark:bg-red-950/40 dark:text-red-300">
              {actionError}
            </p>
          )}

          {isTagsManagerView ? (
            <TagsPanel
              key={scopeKey}
              tags={tags}
              stats={draftStats}
              initialTab={scope.type === "draft_tags" ? "draft" : (scope.initialTab ?? "all")}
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
                    className="w-full rounded-md border border-zinc-200 bg-white px-2.5 py-1 text-xs outline-none sm:w-44 dark:border-zinc-700 dark:bg-zinc-950"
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

              {activeQuery.isPending ? (
                <div className="py-16 text-center text-xs text-zinc-400">正在加载条目…</div>
              ) : activeQuery.isError ? (
                <div className="rounded-xl border border-red-200 bg-red-50/70 p-4 text-xs text-red-700 dark:border-red-900 dark:bg-red-950/40 dark:text-red-300">
                  {extractErrorDetail(activeQuery.error, "加载条目失败")}
                </div>
              ) : (
                <ItemViews
                  items={items}
                  viewMode={viewMode}
                  selectedItemId={selectedItem?.id}
                  contextMenuItemId={itemContextMenu?.item.id}
                  selectedIds={selectedIds}
                  draggingItemIds={draggingItemIds}
                  onToggleSelectId={toggleSelectId}
                  onSelectItem={onSelectItem}
                  onItemContextMenu={handleItemContextMenu}
                  onItemDragStart={onItemDragStart}
                  onItemDragEnd={onItemDragEnd}
                  onClickFolder={(folderId) => {
                    onSelectScope(
                      folderId ? { type: "folder", folderId } : { type: "inbox" },
                    );
                    setOffset(0);
                  }}
                  onClickTag={(tagId) => {
                    onSelectScope({ type: "tag", tagId });
                    setOffset(0);
                  }}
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
        <div
          className="fixed inset-0 z-40 flex justify-end bg-zinc-950/40 backdrop-blur-[1px] lg:static lg:inset-auto lg:z-auto lg:bg-transparent lg:backdrop-blur-none"
          onClick={() => onSelectItem(null)}
        >
          <div className="h-full w-full max-w-full sm:max-w-[440px] lg:w-auto" onClick={(e) => e.stopPropagation()}>
            <ItemDetailDrawer
              key={selectedItem.id}
              item={selectedItem}
              folderOptions={folderOptions}
              allTags={tags}
              aiConfigured={aiConfigured}
              onClose={() => onSelectItem(null)}
              onUpdated={(updated) => onSelectItem(updated)}
              onRemoved={() => onSelectItem(null)}
            />
          </div>
        </div>
      )}

      <ContextMenu
        anchor={itemContextMenu?.anchor ?? null}
        entries={itemContextMenuEntries}
        onClose={() => setItemContextMenu(null)}
        ariaLabel="条目操作菜单"
      />

      {toastMessage && (
        <div
          role="status"
          aria-live="polite"
          className="pointer-events-none fixed bottom-5 left-1/2 z-50 -translate-x-1/2 rounded-lg bg-zinc-900 px-3.5 py-2 text-xs font-medium text-white shadow-lg dark:bg-zinc-100 dark:text-zinc-900"
        >
          {toastMessage}
        </div>
      )}
    </div>
  );
}
