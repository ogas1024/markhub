import {
  useEffect,
  useMemo,
  useRef,
  useState,
  type DragEvent,
  type MouseEvent,
} from "react";
import {
  AlertTriangle,
  ChevronDown,
  ChevronRight,
  Compass,
  Download,
  Folder,
  FolderOpen,
  FolderPlus,
  GitMerge,
  GitPullRequest,
  History,
  Inbox,
  Layers,
  LayoutGrid,
  Lock,
  LockOpen,
  LogOut,
  Monitor,
  Moon,
  MoreHorizontal,
  Pencil,
  Plus,
  Settings,
  Sparkles,
  Sun,
  Table2,
  Tag,
  Trash2,
  X,
} from "lucide-react";
import {
  ContextMenu,
  type ContextMenuEntry,
} from "../../components/ContextMenu";
import {
  getButtonMenuAnchor,
  shouldBypassContextMenu,
  type ContextMenuAnchor,
} from "../../lib/contextMenu";
import {
  buildFolderTreeIndex,
  computeFolderDropPosition,
  computeFolderReorderPlan,
  isFolderDropValid,
  readDragPayload,
  writeDragPayload,
  type DragPayload,
  type FolderDropPosition,
  type FolderReorderPlan,
} from "../../lib/dnd";
import type {
  DraftTagStatsDTO,
  FolderDTO,
  FolderTreeNodeDTO,
  Me,
  SmartListDTO,
  SmartListTreeNodeDTO,
  TagDTO,
  ThemePref,
} from "../../lib/types";

export type WorkbenchScope =
  | { type: "all" }
  | { type: "inbox" }
  | { type: "tags"; initialTab?: "all" | "formal" | "draft" }
  | { type: "draft_tags" }
  | { type: "trash" }
  | { type: "folder"; folderId: string }
  | { type: "tag"; tagId: string }
  | { type: "smartlist"; smartListId: string };

interface SidebarProps {
  me: Me;
  activePage: "workbench" | "start" | "share" | "plans" | "plan_detail" | "snapshots" | "imports" | "settings";
  scope: WorkbenchScope;
  onSelectScope: (scope: WorkbenchScope) => void;
  onNavigate: (to: string) => void;
  onOpenQuickSave: () => void;
  inboxCount: number;
  trashCount: number;
  pendingPlansCount: number;
  stalePendingPlansCount?: number;
  folderTree: FolderTreeNodeDTO[];
  smartListTree: SmartListTreeNodeDTO[];
  tags: TagDTO[];
  draftStats?: DraftTagStatsDTO;
  theme: ThemePref;
  onCycleTheme: () => void;
  onLogout: () => void;
  onCreateFolder: (parentId?: string) => void;
  onEditFolder: (folder: FolderDTO) => void;
  onMergeFolder: (folder: FolderDTO) => void;
  onToggleFolderPrivate: (folder: FolderDTO) => void;
  onDeleteFolder: (folder: FolderDTO) => void;
  onCreateSmartList: (parentId?: string) => void;
  onEditSmartList: (smartList: SmartListDTO) => void;
  onDeleteSmartList: (smartList: SmartListDTO) => void;
  activeDrag?: DragPayload | null;
  onDragPayloadChange?: (payload: DragPayload | null) => void;
  onReorderFolders?: (plan: FolderReorderPlan) => void;
  onDropItemsToFolder?: (itemIds: string[], folderId: string | null, label: string) => void;
  onDropItemsToTrash?: (itemIds: string[]) => void;
  dndError?: string;
  onDismissDndError?: () => void;
}

type SidebarDropTarget =
  | { kind: "inbox" }
  | { kind: "trash" }
  | { kind: "folder-root"; zone: "header" | "footer" }
  | {
      kind: "folder";
      folderId: string;
      position: FolderDropPosition;
      valid: boolean;
    };

function FolderNodeRow({
  node,
  activeFolderId,
  menuFolderId,
  collapsed,
  toggleCollapse,
  onSelect,
  onContextMenu,
  onOpenButtonMenu,
  activeDrag,
  dropTarget,
  onFolderDragStart,
  onFolderDragEnd,
  onFolderDragOver,
  onFolderDragLeave,
  onFolderDrop,
}: {
  node: FolderTreeNodeDTO;
  activeFolderId?: string;
  menuFolderId?: string;
  collapsed: Record<string, boolean>;
  toggleCollapse: (id: string) => void;
  onSelect: (id: string) => void;
  onContextMenu: (node: FolderTreeNodeDTO, event: MouseEvent) => void;
  onOpenButtonMenu: (node: FolderTreeNodeDTO, el: HTMLElement) => void;
  activeDrag: DragPayload | null;
  dropTarget: SidebarDropTarget | null;
  onFolderDragStart: (node: FolderTreeNodeDTO, event: DragEvent<HTMLDivElement>) => void;
  onFolderDragEnd: () => void;
  onFolderDragOver: (node: FolderTreeNodeDTO, event: DragEvent<HTMLDivElement>) => void;
  onFolderDragLeave: (node: FolderTreeNodeDTO, event: DragEvent<HTMLDivElement>) => void;
  onFolderDrop: (node: FolderTreeNodeDTO, event: DragEvent<HTMLDivElement>) => void;
}) {
  const hasChildren = Boolean(node.children && node.children.length > 0);
  const isCollapsed = Boolean(collapsed[node.id]);
  const isActive = activeFolderId === node.id;
  const isMenuOpen = menuFolderId === node.id;
  const isBeingDragged =
    activeDrag?.kind === "folder" && activeDrag.folderId === node.id;
  const isFolderDropTarget =
    dropTarget?.kind === "folder" && dropTarget.folderId === node.id;
  const dropPosition = isFolderDropTarget ? dropTarget.position : undefined;
  const isDropValid = isFolderDropTarget ? dropTarget.valid : undefined;

  const rowToneClass =
    isFolderDropTarget && !isDropValid
      ? "cursor-not-allowed bg-red-50/80 text-red-700 ring-1 ring-red-400/80 dark:bg-red-950/40 dark:text-red-300 dark:ring-red-500/70"
      : isFolderDropTarget && dropPosition === "inside"
        ? "bg-sky-50 font-medium text-sky-950 ring-1 ring-sky-500/70 dark:bg-sky-950/50 dark:text-sky-100 dark:ring-sky-400/70"
        : isActive
          ? "bg-zinc-200/80 font-medium text-zinc-950 dark:bg-zinc-800 dark:text-zinc-50"
          : isMenuOpen
            ? "bg-zinc-100 text-zinc-900 dark:bg-zinc-900 dark:text-zinc-100"
            : "text-zinc-700 hover:bg-zinc-100 dark:text-zinc-300 dark:hover:bg-zinc-900";

  return (
    <li>
      <div
        draggable
        data-folder-id={node.id}
        data-drop-position={isFolderDropTarget && isDropValid ? dropPosition : undefined}
        data-drop-invalid={isFolderDropTarget && !isDropValid ? "true" : undefined}
        onDragStart={(e) => onFolderDragStart(node, e)}
        onDragEnd={onFolderDragEnd}
        onDragOver={(e) => onFolderDragOver(node, e)}
        onDragLeave={(e) => onFolderDragLeave(node, e)}
        onDrop={(e) => onFolderDrop(node, e)}
        onContextMenu={(e) => onContextMenu(node, e)}
        className={`group relative flex h-7 items-center justify-between gap-1 rounded-lg pr-3 pl-1.5 text-xs transition ${
          isBeingDragged ? "opacity-50" : ""
        } ${rowToneClass}`}
      >
        {isFolderDropTarget && isDropValid && dropPosition === "before" && (
          <span
            aria-hidden="true"
            data-drop-indicator="before"
            className="pointer-events-none absolute -top-0.5 right-1 left-1 z-10 h-0.5 rounded-full bg-sky-500 dark:bg-sky-400"
          />
        )}
        {isFolderDropTarget && isDropValid && dropPosition === "after" && (
          <span
            aria-hidden="true"
            data-drop-indicator="after"
            className="pointer-events-none absolute -bottom-0.5 right-1 left-1 z-10 h-0.5 rounded-full bg-sky-500 dark:bg-sky-400"
          />
        )}
        <div className="flex h-full min-w-0 flex-1 items-center gap-1">
          {hasChildren ? (
            <button
              type="button"
              data-folder-toggle={node.id}
              aria-label={isCollapsed ? `展开 ${node.name}` : `收起 ${node.name}`}
              onClick={(e) => {
                e.stopPropagation();
                toggleCollapse(node.id);
              }}
              className="rounded p-0.5 text-zinc-400 hover:text-zinc-700 dark:hover:text-zinc-200"
            >
              {isCollapsed ? <ChevronRight className="h-3 w-3" /> : <ChevronDown className="h-3 w-3" />}
            </button>
          ) : (
            <span className="inline-block w-4 shrink-0" />
          )}
          <button
            type="button"
            onClick={() => onSelect(node.id)}
            className="flex h-full min-w-0 flex-1 items-center gap-1.5 text-left"
          >
            {hasChildren && !isCollapsed ? (
              <FolderOpen className="h-3.5 w-3.5 shrink-0 text-zinc-500 dark:text-zinc-400" />
            ) : (
              <Folder className="h-3.5 w-3.5 shrink-0 text-zinc-400" />
            )}
            <span className={`truncate ${hasChildren && !isActive ? "font-medium text-zinc-800 dark:text-zinc-200" : ""}`}>
              {node.name}
            </span>
            {node.is_private && (
              <span title="隐私文件夹">
                <Lock className="h-3 w-3 shrink-0 text-zinc-400" />
              </span>
            )}
          </button>
        </div>

        <div data-row-trailing className="flex h-5 shrink-0 items-center">
          <button
            type="button"
            data-context-menu-trigger={`folder:${node.id}`}
            title="更多操作"
            aria-label={`文件夹操作 ${node.name}`}
            aria-haspopup="menu"
            aria-expanded={isMenuOpen}
            onClick={(e) => {
              e.stopPropagation();
              onOpenButtonMenu(node, e.currentTarget);
            }}
            className={`-mr-1 h-5 w-5 items-center justify-center rounded text-zinc-400 transition hover:bg-zinc-200 hover:text-zinc-800 dark:hover:bg-zinc-700 dark:hover:text-zinc-100 ${
              isMenuOpen
                ? "inline-flex bg-zinc-200 text-zinc-800 dark:bg-zinc-700 dark:text-zinc-100"
                : "hidden group-hover:inline-flex group-focus-within:inline-flex"
            }`}
          >
            <MoreHorizontal className="h-3.5 w-3.5" />
          </button>
          <span
            data-row-count
            className={`h-5 shrink-0 items-center font-mono text-[11px] leading-none tabular-nums text-zinc-400 ${
              isMenuOpen ? "hidden" : "inline-flex group-hover:hidden group-focus-within:hidden"
            }`}
          >
            {node.subtree_item_count}
          </span>
        </div>
      </div>
      {hasChildren && !isCollapsed && (
        <ul className="mt-0.5 ml-3.5 space-y-0.5 border-l border-zinc-200/80 pl-1 dark:border-zinc-800">
          {node.children!.map((child) => (
            <FolderNodeRow
              key={child.id}
              node={child}
              activeFolderId={activeFolderId}
              menuFolderId={menuFolderId}
              collapsed={collapsed}
              toggleCollapse={toggleCollapse}
              onSelect={onSelect}
              onContextMenu={onContextMenu}
              onOpenButtonMenu={onOpenButtonMenu}
              activeDrag={activeDrag}
              dropTarget={dropTarget}
              onFolderDragStart={onFolderDragStart}
              onFolderDragEnd={onFolderDragEnd}
              onFolderDragOver={onFolderDragOver}
              onFolderDragLeave={onFolderDragLeave}
              onFolderDrop={onFolderDrop}
            />
          ))}
        </ul>
      )}
    </li>
  );
}

function SmartListNodeRow({
  node,
  activeSmartListId,
  menuSmartListId,
  collapsed,
  toggleCollapse,
  onSelect,
  onContextMenu,
  onOpenButtonMenu,
}: {
  node: SmartListTreeNodeDTO;
  activeSmartListId?: string;
  menuSmartListId?: string;
  collapsed: Record<string, boolean>;
  toggleCollapse: (id: string) => void;
  onSelect: (id: string) => void;
  onContextMenu: (node: SmartListTreeNodeDTO, event: MouseEvent) => void;
  onOpenButtonMenu: (node: SmartListTreeNodeDTO, el: HTMLElement) => void;
}) {
  const hasChildren = Boolean(node.children && node.children.length > 0);
  const isCollapsed = Boolean(collapsed[node.id]);
  const isActive = activeSmartListId === node.id;
  const isMenuOpen = menuSmartListId === node.id;
  const hasBrokenRefs =
    (node.missing_folder_ids && node.missing_folder_ids.length > 0) ||
    (node.missing_tag_ids && node.missing_tag_ids.length > 0);

  const ModeIcon =
    node.view_mode === "card"
      ? LayoutGrid
      : node.view_mode === "table"
        ? Table2
        : Sparkles;

  return (
    <li>
      <div
        data-smartlist-id={node.id}
        onContextMenu={(e) => onContextMenu(node, e)}
        className={`group flex h-7 items-center justify-between gap-1 rounded-lg pr-3 pl-1.5 text-xs transition ${
          isActive
            ? "bg-zinc-200/80 font-medium text-zinc-950 dark:bg-zinc-800 dark:text-zinc-50"
            : isMenuOpen
              ? "bg-zinc-100 text-zinc-900 dark:bg-zinc-900 dark:text-zinc-100"
              : "text-zinc-700 hover:bg-zinc-100 dark:text-zinc-300 dark:hover:bg-zinc-900"
        }`}
      >
        <div className="flex h-full min-w-0 flex-1 items-center gap-1">
          {hasChildren ? (
            <button
              type="button"
              aria-label={isCollapsed ? `展开视图 ${node.name}` : `收起视图 ${node.name}`}
              onClick={(e) => {
                e.stopPropagation();
                toggleCollapse(node.id);
              }}
              className="rounded p-0.5 text-zinc-400 hover:text-zinc-700 dark:hover:text-zinc-200"
            >
              {isCollapsed ? <ChevronRight className="h-3 w-3" /> : <ChevronDown className="h-3 w-3" />}
            </button>
          ) : (
            <span className="inline-block w-4 shrink-0" />
          )}
          <button
            type="button"
            title={node.effective_text || node.name}
            onClick={() => onSelect(node.id)}
            className="flex h-full min-w-0 flex-1 items-center gap-1.5 text-left"
          >
            <ModeIcon className="h-3.5 w-3.5 shrink-0 text-zinc-400" />
            <span className="truncate">{node.name}</span>
            {hasBrokenRefs && (
              <span title="包含已删除的文件夹或标签引用">
                <AlertTriangle className="h-3 w-3 shrink-0 text-amber-500" />
              </span>
            )}
          </button>
        </div>

        <div data-row-trailing className="flex h-5 shrink-0 items-center">
          <button
            type="button"
            data-context-menu-trigger={`smartlist:${node.id}`}
            title="更多操作"
            aria-label={`视图操作 ${node.name}`}
            aria-haspopup="menu"
            aria-expanded={isMenuOpen}
            onClick={(e) => {
              e.stopPropagation();
              onOpenButtonMenu(node, e.currentTarget);
            }}
            className={`-mr-1 h-5 w-5 items-center justify-center rounded text-zinc-400 transition hover:bg-zinc-200 hover:text-zinc-800 dark:hover:bg-zinc-700 dark:hover:text-zinc-100 ${
              isMenuOpen
                ? "inline-flex bg-zinc-200 text-zinc-800 dark:bg-zinc-700 dark:text-zinc-100"
                : "hidden group-hover:inline-flex group-focus-within:inline-flex"
            }`}
          >
            <MoreHorizontal className="h-3.5 w-3.5" />
          </button>
          <span
            data-row-count
            className={`h-5 shrink-0 items-center font-mono text-[11px] leading-none tabular-nums text-zinc-400 ${
              isMenuOpen ? "hidden" : "inline-flex group-hover:hidden group-focus-within:hidden"
            }`}
          >
            {node.item_count}
          </span>
        </div>
      </div>
      {hasChildren && !isCollapsed && (
        <ul className="mt-0.5 ml-3.5 space-y-0.5 border-l border-zinc-200/80 pl-1 dark:border-zinc-800">
          {node.children!.map((child) => (
            <SmartListNodeRow
              key={child.id}
              node={child}
              activeSmartListId={activeSmartListId}
              menuSmartListId={menuSmartListId}
              collapsed={collapsed}
              toggleCollapse={toggleCollapse}
              onSelect={onSelect}
              onContextMenu={onContextMenu}
              onOpenButtonMenu={onOpenButtonMenu}
            />
          ))}
        </ul>
      )}
    </li>
  );
}

export function Sidebar({
  me,
  activePage,
  scope,
  onSelectScope,
  onNavigate,
  onOpenQuickSave,
  inboxCount,
  trashCount,
  pendingPlansCount,
  stalePendingPlansCount = 0,
  folderTree,
  smartListTree,
  tags,
  draftStats,
  theme,
  onCycleTheme,
  onLogout,
  onCreateFolder,
  onEditFolder,
  onMergeFolder,
  onToggleFolderPrivate,
  onDeleteFolder,
  onCreateSmartList,
  onEditSmartList,
  onDeleteSmartList,
  activeDrag = null,
  onDragPayloadChange,
  onReorderFolders,
  onDropItemsToFolder,
  onDropItemsToTrash,
  dndError,
  onDismissDndError,
}: SidebarProps) {
  const [collapsedFolders, setCollapsedFolders] = useState<Record<string, boolean>>({});
  const [collapsedSmartLists, setCollapsedSmartLists] = useState<Record<string, boolean>>({});
  const [tagsExpanded, setTagsExpanded] = useState(true);
  const [dropTarget, setDropTarget] = useState<SidebarDropTarget | null>(null);
  const expandTimerRef = useRef<{ folderId: string; timer: number } | null>(null);
  const [sidebarMenu, setSidebarMenu] = useState<
    | { kind: "folder"; folder: FolderTreeNodeDTO; anchor: ContextMenuAnchor }
    | { kind: "smartlist"; smartList: SmartListTreeNodeDTO; anchor: ContextMenuAnchor }
    | null
  >(null);

  const folderParentById = useMemo(
    () => buildFolderTreeIndex(folderTree).parentById,
    [folderTree],
  );
  const isDraggingNestedFolder =
    activeDrag?.kind === "folder" &&
    (folderParentById.get(activeDrag.folderId) ?? null) !== null;

  const cancelAutoExpand = () => {
    if (expandTimerRef.current !== null) {
      window.clearTimeout(expandTimerRef.current.timer);
      expandTimerRef.current = null;
    }
  };

  const scheduleAutoExpand = (node: FolderTreeNodeDTO) => {
    const hasKids = Boolean(node.children && node.children.length > 0);
    if (!hasKids || !collapsedFolders[node.id]) {
      cancelAutoExpand();
      return;
    }
    if (expandTimerRef.current?.folderId === node.id) {
      return;
    }
    cancelAutoExpand();
    const timer = window.setTimeout(() => {
      setCollapsedFolders((prev) => ({ ...prev, [node.id]: false }));
      expandTimerRef.current = null;
    }, 550);
    expandTimerRef.current = { folderId: node.id, timer };
  };

  useEffect(() => {
    return () => {
      if (expandTimerRef.current !== null) {
        window.clearTimeout(expandTimerRef.current.timer);
        expandTimerRef.current = null;
      }
    };
  }, []);

  const clearDragHover = () => {
    cancelAutoExpand();
    setDropTarget(null);
  };

  const handleFolderDragStart = (
    node: FolderTreeNodeDTO,
    e: DragEvent<HTMLDivElement>,
  ) => {
    const target = e.target as HTMLElement | null;
    if (target?.closest("[data-context-menu-trigger], [data-folder-toggle]")) {
      e.preventDefault();
      return;
    }
    e.stopPropagation();
    const payload: DragPayload = {
      kind: "folder",
      folderId: node.id,
      folderName: node.name,
    };
    writeDragPayload(e.dataTransfer, payload);
    onDragPayloadChange?.(payload);
  };

  const handleFolderDragEnd = () => {
    clearDragHover();
    onDragPayloadChange?.(null);
  };

  const handleFolderDragOver = (
    node: FolderTreeNodeDTO,
    e: DragEvent<HTMLDivElement>,
  ) => {
    e.stopPropagation();
    const payload = readDragPayload(e.dataTransfer, activeDrag);
    if (!payload) return;

    if (payload.kind === "items") {
      e.preventDefault();
      if (e.dataTransfer) e.dataTransfer.dropEffect = "move";
      setDropTarget({ kind: "folder", folderId: node.id, position: "inside", valid: true });
      scheduleAutoExpand(node);
      return;
    }

    const position = computeFolderDropPosition(
      e.clientY,
      e.currentTarget.getBoundingClientRect(),
    );
    const valid = isFolderDropValid(folderTree, payload.folderId, {
      type: position,
      targetId: node.id,
    });
    setDropTarget({ kind: "folder", folderId: node.id, position, valid });
    if (valid) {
      e.preventDefault();
      if (e.dataTransfer) e.dataTransfer.dropEffect = "move";
      if (position === "inside") {
        scheduleAutoExpand(node);
      } else {
        cancelAutoExpand();
      }
    } else {
      if (e.dataTransfer) e.dataTransfer.dropEffect = "none";
      cancelAutoExpand();
    }
  };

  const handleFolderDragLeave = (
    node: FolderTreeNodeDTO,
    e: DragEvent<HTMLDivElement>,
  ) => {
    e.stopPropagation();
    if (e.currentTarget.contains(e.relatedTarget as Node | null)) {
      return;
    }
    if (expandTimerRef.current?.folderId === node.id) {
      cancelAutoExpand();
    }
    setDropTarget((prev) =>
      prev?.kind === "folder" && prev.folderId === node.id ? null : prev,
    );
  };

  const handleFolderDrop = (
    node: FolderTreeNodeDTO,
    e: DragEvent<HTMLDivElement>,
  ) => {
    e.preventDefault();
    e.stopPropagation();
    const payload = readDragPayload(e.dataTransfer, activeDrag);
    const rect = e.currentTarget.getBoundingClientRect();
    const fallbackPosition =
      dropTarget?.kind === "folder" && dropTarget.folderId === node.id
        ? dropTarget.position
        : "inside";
    const position =
      rect.height > 0 ? computeFolderDropPosition(e.clientY, rect) : fallbackPosition;

    clearDragHover();
    onDragPayloadChange?.(null);

    if (!payload) return;
    if (payload.kind === "items") {
      onDropItemsToFolder?.(payload.itemIds, node.id, node.name);
      return;
    }

    const plan = computeFolderReorderPlan(folderTree, payload.folderId, {
      type: position,
      targetId: node.id,
    });
    if (plan) {
      onReorderFolders?.(plan);
    }
  };

  const handleRootDropZoneDragOver = (
    zone: "header" | "footer",
    e: DragEvent<HTMLElement>,
  ) => {
    const payload = readDragPayload(e.dataTransfer, activeDrag);
    if (payload?.kind !== "folder") return;
    e.preventDefault();
    if (e.dataTransfer) e.dataTransfer.dropEffect = "move";
    cancelAutoExpand();
    setDropTarget({ kind: "folder-root", zone });
  };

  const handleRootDropZoneDragLeave = (
    zone: "header" | "footer",
    e: DragEvent<HTMLElement>,
  ) => {
    if (e.currentTarget.contains(e.relatedTarget as Node | null)) return;
    setDropTarget((prev) =>
      prev?.kind === "folder-root" && prev.zone === zone ? null : prev,
    );
  };

  const handleRootDropZoneDrop = (e: DragEvent<HTMLElement>) => {
    e.preventDefault();
    const payload = readDragPayload(e.dataTransfer, activeDrag);
    clearDragHover();
    onDragPayloadChange?.(null);
    if (payload?.kind !== "folder") return;
    const plan = computeFolderReorderPlan(folderTree, payload.folderId, {
      type: "root",
    });
    if (plan) {
      onReorderFolders?.(plan);
    }
  };

  const handleInboxDragOver = (e: DragEvent<HTMLButtonElement>) => {
    const payload = readDragPayload(e.dataTransfer, activeDrag);
    if (payload?.kind !== "items") return;
    e.preventDefault();
    if (e.dataTransfer) e.dataTransfer.dropEffect = "move";
    cancelAutoExpand();
    setDropTarget({ kind: "inbox" });
  };

  const handleInboxDragLeave = (e: DragEvent<HTMLButtonElement>) => {
    if (e.currentTarget.contains(e.relatedTarget as Node | null)) return;
    setDropTarget((prev) => (prev?.kind === "inbox" ? null : prev));
  };

  const handleInboxDrop = (e: DragEvent<HTMLButtonElement>) => {
    e.preventDefault();
    const payload = readDragPayload(e.dataTransfer, activeDrag);
    clearDragHover();
    onDragPayloadChange?.(null);
    if (payload?.kind !== "items") return;
    onDropItemsToFolder?.(payload.itemIds, null, "收件箱");
  };

  const handleTrashDragOver = (e: DragEvent<HTMLButtonElement>) => {
    const payload = readDragPayload(e.dataTransfer, activeDrag);
    if (payload?.kind !== "items") return;
    e.preventDefault();
    if (e.dataTransfer) e.dataTransfer.dropEffect = "move";
    cancelAutoExpand();
    setDropTarget({ kind: "trash" });
  };

  const handleTrashDragLeave = (e: DragEvent<HTMLButtonElement>) => {
    if (e.currentTarget.contains(e.relatedTarget as Node | null)) return;
    setDropTarget((prev) => (prev?.kind === "trash" ? null : prev));
  };

  const handleTrashDrop = (e: DragEvent<HTMLButtonElement>) => {
    e.preventDefault();
    const payload = readDragPayload(e.dataTransfer, activeDrag);
    clearDragHover();
    onDragPayloadChange?.(null);
    if (payload?.kind !== "items") return;
    onDropItemsToTrash?.(payload.itemIds);
  };

  const toggleCollapse = (id: string) => {
    setCollapsedFolders((prev) => ({ ...prev, [id]: !prev[id] }));
  };

  const toggleSmartListCollapse = (id: string) => {
    setCollapsedSmartLists((prev) => ({ ...prev, [id]: !prev[id] }));
  };

  const handleFolderContextMenu = (node: FolderTreeNodeDTO, e: MouseEvent) => {
    if (shouldBypassContextMenu(e)) return;
    e.preventDefault();
    e.stopPropagation();
    setSidebarMenu({
      kind: "folder",
      folder: node,
      anchor: { x: e.clientX, y: e.clientY },
    });
  };

  const handleFolderButtonMenu = (node: FolderTreeNodeDTO, el: HTMLElement) => {
    const triggerId = `folder:${node.id}`;
    setSidebarMenu((prev) =>
      prev?.kind === "folder" &&
      prev.folder.id === node.id &&
      prev.anchor.triggerId === triggerId
        ? null
        : {
            kind: "folder",
            folder: node,
            anchor: getButtonMenuAnchor(el, triggerId),
          },
    );
  };

  const handleSmartListContextMenu = (node: SmartListTreeNodeDTO, e: MouseEvent) => {
    if (shouldBypassContextMenu(e)) return;
    e.preventDefault();
    e.stopPropagation();
    setSidebarMenu({
      kind: "smartlist",
      smartList: node,
      anchor: { x: e.clientX, y: e.clientY },
    });
  };

  const handleSmartListButtonMenu = (node: SmartListTreeNodeDTO, el: HTMLElement) => {
    const triggerId = `smartlist:${node.id}`;
    setSidebarMenu((prev) =>
      prev?.kind === "smartlist" &&
      prev.smartList.id === node.id &&
      prev.anchor.triggerId === triggerId
        ? null
        : {
            kind: "smartlist",
            smartList: node,
            anchor: getButtonMenuAnchor(el, triggerId),
          },
    );
  };

  const sidebarMenuEntries: ContextMenuEntry[] = (() => {
    if (!sidebarMenu) return [];
    if (sidebarMenu.kind === "folder") {
      const folder = sidebarMenu.folder;
      const isLeaf = !folder.children || folder.children.length === 0;
      const entries: ContextMenuEntry[] = [
        {
          id: "folder-new-child",
          label: "新建子文件夹",
          icon: <FolderPlus className="h-3.5 w-3.5" />,
          onSelect: () => onCreateFolder(folder.id),
        },
        {
          id: "folder-edit",
          label: "重命名 / 编辑",
          icon: <Pencil className="h-3.5 w-3.5" />,
          onSelect: () => onEditFolder(folder),
        },
        {
          id: "folder-merge",
          label: "合并到其他文件夹",
          icon: <GitMerge className="h-3.5 w-3.5" />,
          onSelect: () => onMergeFolder(folder),
        },
        {
          id: "folder-privacy",
          label: folder.is_private ? "取消隐私文件夹" : "设为隐私文件夹",
          icon: folder.is_private ? (
            <LockOpen className="h-3.5 w-3.5" />
          ) : (
            <Lock className="h-3.5 w-3.5" />
          ),
          onSelect: () => onToggleFolderPrivate(folder),
        },
      ];
      if (isLeaf) {
        entries.push(
          { type: "separator", id: "sep-folder-delete" },
          {
            id: "folder-delete",
            label: "删除文件夹",
            icon: <Trash2 className="h-3.5 w-3.5" />,
            danger: true,
            onSelect: () => onDeleteFolder(folder),
          },
        );
      }
      return entries;
    }

    const smartList = sidebarMenu.smartList;
    return [
      {
        id: "smartlist-new-child",
        label: "新建子视图",
        icon: <Plus className="h-3.5 w-3.5" />,
        onSelect: () => onCreateSmartList(smartList.id),
      },
      {
        id: "smartlist-edit",
        label: "编辑视图",
        icon: <Pencil className="h-3.5 w-3.5" />,
        onSelect: () => onEditSmartList(smartList),
      },
      { type: "separator", id: "sep-smartlist-delete" },
      {
        id: "smartlist-delete",
        label: "删除视图",
        icon: <Trash2 className="h-3.5 w-3.5" />,
        danger: true,
        onSelect: () => onDeleteSmartList(smartList),
      },
    ];
  })();

  const allFormalTags = tags.filter((t) => t.status === "formal");
  const formalTags = allFormalTags.slice(0, 24);
  const draftCount = draftStats?.draft_count ?? tags.filter((t) => t.status === "draft").length;
  const needsCleanup = draftStats?.needs_cleanup ?? false;
  const overdueCount = draftStats?.overdue_draft_count ?? 0;
  const hasActivePendingPlans = pendingPlansCount > 0;
  const hasStaleOnlyPlans = !hasActivePendingPlans && stalePendingPlansCount > 0;

  const isWorkbench = activePage === "workbench";
  const activeFolderId = isWorkbench && scope.type === "folder" ? scope.folderId : undefined;
  const activeTagId = isWorkbench && scope.type === "tag" ? scope.tagId : undefined;
  const activeSmartListId =
    isWorkbench && scope.type === "smartlist" ? scope.smartListId : undefined;

  const selectWorkbench = (next: WorkbenchScope) => {
    onSelectScope(next);
    if (!isWorkbench) {
      onNavigate("/");
    }
  };

  const ThemeIcon = theme === "dark" ? Moon : theme === "light" ? Sun : Monitor;
  const themeLabel = theme === "dark" ? "深色" : theme === "light" ? "浅色" : "跟随系统";

  return (
    <aside className="flex h-full w-64 shrink-0 flex-col border-r border-zinc-200 bg-zinc-50/70 dark:border-zinc-800 dark:bg-zinc-950">
      <div className="flex h-13 shrink-0 items-center justify-between border-b border-zinc-200 px-3.5 dark:border-zinc-800">
        <button
          type="button"
          onClick={() => selectWorkbench({ type: "all" })}
          className="flex items-center gap-2 text-left"
        >
          <span className="text-sm font-semibold tracking-tight text-zinc-950 dark:text-zinc-50">
            MarkHub
          </span>
        </button>

        <button
          type="button"
          onClick={onOpenQuickSave}
          title="保存新链接"
          aria-label="保存新链接"
          className="inline-flex h-7 w-7 items-center justify-center rounded-lg border border-zinc-200 bg-white text-zinc-700 transition hover:bg-zinc-100 dark:border-zinc-800 dark:bg-zinc-900 dark:text-zinc-200 dark:hover:bg-zinc-800"
        >
          <Plus className="h-3.5 w-3.5" />
        </button>
      </div>

      {dndError && (
        <div className="shrink-0 px-2.5 pt-2.5">
          <div
            role="alert"
            className="flex items-start justify-between gap-2 rounded-lg border border-red-200 bg-red-50 px-2.5 py-2 text-[11px] text-red-700 dark:border-red-900/80 dark:bg-red-950/50 dark:text-red-300"
          >
            <span className="min-w-0 flex-1 break-words">{dndError}</span>
            {onDismissDndError && (
              <button
                type="button"
                aria-label="关闭错误提示"
                onClick={onDismissDndError}
                className="shrink-0 rounded p-0.5 text-red-500 hover:bg-red-100 hover:text-red-800 dark:hover:bg-red-900/60 dark:hover:text-red-100"
              >
                <X className="h-3 w-3" />
              </button>
            )}
          </div>
        </div>
      )}

      <nav
        aria-label="侧边栏导航"
        data-sidebar-nav
        className="flex min-h-0 flex-1 flex-col overflow-y-auto sidebar-pin:overflow-hidden"
      >
        <div
          data-sidebar-section="primary"
          className="shrink-0 space-y-0.5 border-b border-zinc-200/80 px-2.5 py-2.5 sidebar-pin:py-2 dark:border-zinc-800/80"
        >
          <button
            type="button"
            onClick={() => selectWorkbench({ type: "all" })}
            className={`flex w-full items-center justify-between rounded-lg py-1.5 pr-3 pl-2.5 text-xs transition ${
              isWorkbench && scope.type === "all"
                ? "bg-zinc-200/80 font-medium text-zinc-950 dark:bg-zinc-800 dark:text-zinc-50"
                : "text-zinc-700 hover:bg-zinc-100 dark:text-zinc-300 dark:hover:bg-zinc-900"
            }`}
          >
            <span className="flex items-center gap-2">
              <Layers className="h-3.5 w-3.5 text-zinc-400" />
              全部条目
            </span>
          </button>

          <button
            type="button"
            data-drop-target="inbox"
            data-drop-active={dropTarget?.kind === "inbox" ? "true" : undefined}
            onClick={() => selectWorkbench({ type: "inbox" })}
            onDragOver={handleInboxDragOver}
            onDragLeave={handleInboxDragLeave}
            onDrop={handleInboxDrop}
            className={`flex w-full items-center justify-between rounded-lg py-1.5 pr-3 pl-2.5 text-xs transition ${
              dropTarget?.kind === "inbox"
                ? "bg-sky-50 font-medium text-sky-950 ring-1 ring-sky-500/70 dark:bg-sky-950/50 dark:text-sky-100 dark:ring-sky-400/70"
                : isWorkbench && scope.type === "inbox"
                  ? "bg-zinc-200/80 font-medium text-zinc-950 dark:bg-zinc-800 dark:text-zinc-50"
                  : "text-zinc-700 hover:bg-zinc-100 dark:text-zinc-300 dark:hover:bg-zinc-900"
            }`}
          >
            <span className="flex items-center gap-2">
              <Inbox className="h-3.5 w-3.5 text-zinc-400" />
              收件箱
            </span>
            <span className="shrink-0 font-mono text-[11px] tabular-nums text-zinc-500 dark:text-zinc-400">
              {inboxCount}
            </span>
          </button>

          <button
            type="button"
            onClick={() => selectWorkbench({ type: "draft_tags" })}
            title={
              overdueCount > 0
                ? `${draftCount} 个草稿标签，其中 ${overdueCount} 个已积压超过 14 天`
                : `${draftCount} 个待整理草稿标签`
            }
            className={`flex w-full items-center justify-between rounded-lg py-1.5 pr-3 pl-2.5 text-xs transition ${
              isWorkbench && scope.type === "draft_tags"
                ? "bg-zinc-200/80 font-medium text-zinc-950 dark:bg-zinc-800 dark:text-zinc-50"
                : "text-zinc-700 hover:bg-zinc-100 dark:text-zinc-300 dark:hover:bg-zinc-900"
            }`}
          >
            <span className="flex items-center gap-2">
              <Tag className={`h-3.5 w-3.5 ${needsCleanup ? "text-amber-600 dark:text-amber-400" : "text-zinc-400"}`} />
              <span>草稿标签</span>
            </span>
            {needsCleanup ? (
              <span className="-mr-[7px] inline-flex shrink-0 items-center justify-center rounded-md border border-amber-300 bg-amber-100/80 px-1.5 py-0 font-mono text-[11px] leading-4 font-medium tabular-nums text-amber-800 dark:border-amber-800 dark:bg-amber-950/70 dark:text-amber-200">
                {draftCount}
              </span>
            ) : (
              <span className="shrink-0 font-mono text-[11px] tabular-nums text-zinc-500 dark:text-zinc-400">
                {draftCount}
              </span>
            )}
          </button>
        </div>

        <div
          data-sidebar-section="middle"
          className="grow shrink-0 space-y-3 px-2.5 py-3 sidebar-pin:min-h-0 sidebar-pin:flex-1 sidebar-pin:overflow-y-auto"
        >
          <div data-sidebar-group="folders">
            <div
              data-folder-root-dropzone="header"
              data-drop-active={
                dropTarget?.kind === "folder-root" && dropTarget.zone === "header"
                  ? "true"
                  : undefined
              }
              onDragOver={(e) => handleRootDropZoneDragOver("header", e)}
              onDragLeave={(e) => handleRootDropZoneDragLeave("header", e)}
              onDrop={handleRootDropZoneDrop}
              className={`mb-1 flex min-h-5 items-center justify-between rounded-md px-2.5 py-0.5 transition ${
                dropTarget?.kind === "folder-root" && dropTarget.zone === "header"
                  ? "bg-sky-50 text-sky-900 ring-1 ring-sky-500/70 dark:bg-sky-950/50 dark:text-sky-100 dark:ring-sky-400/70"
                  : ""
              }`}
            >
              <span
                data-section-header="folders"
                className="flex items-center gap-1.5 text-[11px] font-semibold tracking-wide text-zinc-600 dark:text-zinc-300"
              >
                <span>文件夹</span>
                {dropTarget?.kind === "folder-root" && dropTarget.zone === "header" && (
                  <span className="rounded bg-sky-100 px-1 py-0 text-[10px] font-medium text-sky-700 dark:bg-sky-900/70 dark:text-sky-200">
                    移至顶层
                  </span>
                )}
              </span>
              <button
                type="button"
                onClick={() => onCreateFolder(undefined)}
                title="新建根文件夹"
                aria-label="新建根文件夹"
                className="rounded p-0.5 text-zinc-500 transition hover:bg-zinc-200 hover:text-zinc-900 dark:text-zinc-400 dark:hover:bg-zinc-800 dark:hover:text-zinc-100"
              >
                <Plus className="h-3 w-3" />
              </button>
            </div>
            {folderTree.length === 0 ? (
              <p className="px-2.5 py-1.5 text-[11px] text-zinc-400 dark:text-zinc-500">暂无文件夹</p>
            ) : (
              <ul className="space-y-0.5">
                {folderTree.map((node) => (
                  <FolderNodeRow
                    key={node.id}
                    node={node}
                    activeFolderId={activeFolderId}
                    menuFolderId={sidebarMenu?.kind === "folder" ? sidebarMenu.folder.id : undefined}
                    collapsed={collapsedFolders}
                    toggleCollapse={toggleCollapse}
                    onSelect={(id) => selectWorkbench({ type: "folder", folderId: id })}
                    onContextMenu={handleFolderContextMenu}
                    onOpenButtonMenu={handleFolderButtonMenu}
                    activeDrag={activeDrag}
                    dropTarget={dropTarget}
                    onFolderDragStart={handleFolderDragStart}
                    onFolderDragEnd={handleFolderDragEnd}
                    onFolderDragOver={handleFolderDragOver}
                    onFolderDragLeave={handleFolderDragLeave}
                    onFolderDrop={handleFolderDrop}
                  />
                ))}
              </ul>
            )}
            {isDraggingNestedFolder && (
              <div
                data-folder-root-dropzone="footer"
                data-drop-active={
                  dropTarget?.kind === "folder-root" && dropTarget.zone === "footer"
                    ? "true"
                    : undefined
                }
                onDragOver={(e) => handleRootDropZoneDragOver("footer", e)}
                onDragLeave={(e) => handleRootDropZoneDragLeave("footer", e)}
                onDrop={handleRootDropZoneDrop}
                className={`mt-1.5 rounded-lg border border-dashed px-2.5 py-1.5 text-center text-[11px] transition ${
                  dropTarget?.kind === "folder-root" && dropTarget.zone === "footer"
                    ? "border-sky-500 bg-sky-50 font-medium text-sky-800 dark:border-sky-400 dark:bg-sky-950/50 dark:text-sky-200"
                    : "border-zinc-300 text-zinc-500 dark:border-zinc-700 dark:text-zinc-400"
                }`}
              >
                拖至此处移至顶层
              </div>
            )}
          </div>

          <div
            data-sidebar-group="smartlists"
            className="border-t border-zinc-200/70 pt-3 dark:border-zinc-800/70"
          >
            <div className="mb-1 flex min-h-5 items-center justify-between px-2.5 py-0.5">
              <span
                data-section-header="smartlists"
                className="text-[11px] font-semibold tracking-wide text-zinc-600 dark:text-zinc-300"
              >
                视图 (SmartList)
              </span>
              <button
                type="button"
                onClick={() => onCreateSmartList(undefined)}
                title="新建 SmartList 纯查询视图"
                aria-label="新建 SmartList 视图"
                className="rounded p-0.5 text-zinc-500 transition hover:bg-zinc-200 hover:text-zinc-900 dark:text-zinc-400 dark:hover:bg-zinc-800 dark:hover:text-zinc-100"
              >
                <Plus className="h-3 w-3" />
              </button>
            </div>
            {smartListTree.length === 0 ? (
              <p className="px-2.5 py-1.5 text-[11px] text-zinc-400 dark:text-zinc-500">暂无纯查询视图</p>
            ) : (
              <ul className="space-y-0.5">
                {smartListTree.map((node) => (
                  <SmartListNodeRow
                    key={node.id}
                    node={node}
                    activeSmartListId={activeSmartListId}
                    menuSmartListId={
                      sidebarMenu?.kind === "smartlist" ? sidebarMenu.smartList.id : undefined
                    }
                    collapsed={collapsedSmartLists}
                    toggleCollapse={toggleSmartListCollapse}
                    onSelect={(id) => selectWorkbench({ type: "smartlist", smartListId: id })}
                    onContextMenu={handleSmartListContextMenu}
                    onOpenButtonMenu={handleSmartListButtonMenu}
                  />
                ))}
              </ul>
            )}
          </div>

          <div
            data-sidebar-group="tags"
            className="border-t border-zinc-200/70 pt-3 dark:border-zinc-800/70"
          >
            <div className="mb-1 flex min-h-5 items-center justify-between gap-1 px-2.5 py-0.5">
              <button
                type="button"
                data-section-header="tags"
                onClick={() => setTagsExpanded((v) => !v)}
                className="flex items-center gap-1 text-[11px] font-semibold tracking-wide text-zinc-600 transition hover:text-zinc-900 dark:text-zinc-300 dark:hover:text-zinc-100"
              >
                {tagsExpanded ? <ChevronDown className="h-3 w-3" /> : <ChevronRight className="h-3 w-3" />}
                <span>正式标签</span>
              </button>
              <button
                type="button"
                onClick={() => selectWorkbench({ type: "tags", initialTab: "all" })}
                className={`rounded px-1.5 py-0.5 text-[11px] transition ${
                  isWorkbench && scope.type === "tags"
                    ? "bg-zinc-200/80 font-medium text-zinc-950 dark:bg-zinc-800 dark:text-zinc-50"
                    : "text-zinc-500 hover:bg-zinc-200/70 hover:text-zinc-900 dark:text-zinc-400 dark:hover:bg-zinc-800 dark:hover:text-zinc-100"
                }`}
              >
                标签管理
              </button>
            </div>
            {tagsExpanded && (
              <>
                {formalTags.length === 0 ? (
                  <p className="px-2.5 py-1.5 text-[11px] text-zinc-400 dark:text-zinc-500">暂无正式标签</p>
                ) : (
                  <ul className="space-y-0.5">
                    {formalTags.map((tag) => {
                      const isActive = activeTagId === tag.id;
                      return (
                        <li key={tag.id}>
                          <button
                            type="button"
                            title={
                              tag.aliases && tag.aliases.length > 0
                                ? `${tag.name} · 别名: ${tag.aliases.join(", ")}`
                                : tag.name
                            }
                            onClick={() => selectWorkbench({ type: "tag", tagId: tag.id })}
                            className={`flex w-full items-center justify-between gap-2 rounded-lg py-1 pr-3 pl-2.5 text-xs transition ${
                              isActive
                                ? "bg-zinc-200/80 font-medium text-zinc-950 dark:bg-zinc-800 dark:text-zinc-50"
                                : "text-zinc-600 hover:bg-zinc-100 dark:text-zinc-400 dark:hover:bg-zinc-900"
                            }`}
                          >
                            <span className="truncate font-mono text-[11px]">#{tag.name}</span>
                            <span className="shrink-0 font-mono text-[11px] tabular-nums text-zinc-400">
                              {tag.total_item_count ?? tag.item_count ?? 0}
                            </span>
                          </button>
                        </li>
                      );
                    })}
                  </ul>
                )}
                {allFormalTags.length > 24 && (
                  <button
                    type="button"
                    onClick={() => selectWorkbench({ type: "tags", initialTab: "formal" })}
                    className="mt-1 flex w-full items-center justify-between rounded-lg py-1 pr-3 pl-2.5 text-[11px] text-zinc-500 transition hover:bg-zinc-100 hover:text-zinc-900 dark:text-zinc-400 dark:hover:bg-zinc-900 dark:hover:text-zinc-100"
                  >
                    <span>查看全部 {allFormalTags.length} 个正式标签…</span>
                  </button>
                )}
              </>
            )}
          </div>
        </div>

        <div
          data-sidebar-section="system"
          className="shrink-0 space-y-0.5 border-t border-zinc-200 px-2.5 py-2.5 sidebar-pin:py-2 dark:border-zinc-800"
        >
          <button
            type="button"
            onClick={() => onNavigate("/start")}
            className={`flex w-full items-center justify-between rounded-lg py-1.5 sidebar-pin:py-1 pr-3 pl-2.5 text-xs transition ${
              activePage === "start"
                ? "bg-zinc-200/80 font-medium text-zinc-950 dark:bg-zinc-800 dark:text-zinc-50"
                : "text-zinc-700 hover:bg-zinc-100 dark:text-zinc-300 dark:hover:bg-zinc-900"
            }`}
          >
            <span className="flex items-center gap-2">
              <Compass className="h-3.5 w-3.5 text-zinc-400" />
              启动页
            </span>
            <span className="shrink-0 font-mono text-[10px] text-zinc-400">/start</span>
          </button>

          <button
            type="button"
            onClick={() => onNavigate("/plans")}
            title={
              hasActivePendingPlans
                ? "有待审变更计划等待确认"
                : hasStaleOnlyPlans
                  ? "当前待审变更计划已过期，点击查看或一键放弃"
                  : undefined
            }
            className={`flex w-full items-center justify-between rounded-lg py-1.5 sidebar-pin:py-1 pr-3 pl-2.5 text-xs transition ${
              activePage === "plans" || activePage === "plan_detail"
                ? "bg-zinc-200/80 font-medium text-zinc-950 dark:bg-zinc-800 dark:text-zinc-50"
                : "text-zinc-700 hover:bg-zinc-100 dark:text-zinc-300 dark:hover:bg-zinc-900"
            }`}
          >
            <span className="flex items-center gap-2">
              <GitPullRequest
                className={`h-3.5 w-3.5 ${
                  hasActivePendingPlans ? "text-amber-600 dark:text-amber-400" : "text-zinc-400"
                }`}
              />
              待审计划
            </span>
            {hasActivePendingPlans ? (
              <span className="-mr-[7px] inline-flex shrink-0 items-center justify-center rounded-md border border-amber-300 bg-amber-100/80 px-1.5 py-0 font-mono text-[11px] leading-4 font-medium tabular-nums text-amber-800 dark:border-amber-800 dark:bg-amber-950/70 dark:text-amber-200">
                {pendingPlansCount}
              </span>
            ) : hasStaleOnlyPlans ? (
              <span className="shrink-0 whitespace-nowrap text-[10px] text-zinc-400">
                已过期
              </span>
            ) : null}
          </button>

          <button
            type="button"
            onClick={() => onNavigate("/snapshots")}
            className={`flex w-full items-center justify-between rounded-lg py-1.5 sidebar-pin:py-1 pr-3 pl-2.5 text-xs transition ${
              activePage === "snapshots"
                ? "bg-zinc-200/80 font-medium text-zinc-950 dark:bg-zinc-800 dark:text-zinc-50"
                : "text-zinc-700 hover:bg-zinc-100 dark:text-zinc-300 dark:hover:bg-zinc-900"
            }`}
          >
            <span className="flex items-center gap-2">
              <History className="h-3.5 w-3.5 text-zinc-400" />
              结构快照
            </span>
          </button>

          <button
            type="button"
            data-drop-target="trash"
            data-drop-active={dropTarget?.kind === "trash" ? "true" : undefined}
            onClick={() => selectWorkbench({ type: "trash" })}
            onDragOver={handleTrashDragOver}
            onDragLeave={handleTrashDragLeave}
            onDrop={handleTrashDrop}
            className={`flex w-full items-center justify-between rounded-lg py-1.5 sidebar-pin:py-1 pr-3 pl-2.5 text-xs transition ${
              dropTarget?.kind === "trash"
                ? "bg-red-50 font-medium text-red-900 ring-1 ring-red-400/80 dark:bg-red-950/50 dark:text-red-200 dark:ring-red-500/70"
                : isWorkbench && scope.type === "trash"
                  ? "bg-zinc-200/80 font-medium text-zinc-950 dark:bg-zinc-800 dark:text-zinc-50"
                  : "text-zinc-700 hover:bg-zinc-100 dark:text-zinc-300 dark:hover:bg-zinc-900"
            }`}
          >
            <span className="flex items-center gap-2">
              <Trash2 className="h-3.5 w-3.5 text-zinc-400" />
              回收站
            </span>
            {trashCount > 0 && (
              <span className="shrink-0 font-mono text-[11px] tabular-nums text-zinc-400">
                {trashCount}
              </span>
            )}
          </button>

          <button
            type="button"
            onClick={() => onNavigate("/imports")}
            className={`flex w-full items-center justify-between rounded-lg py-1.5 sidebar-pin:py-1 pr-3 pl-2.5 text-xs transition ${
              activePage === "imports"
                ? "bg-zinc-200/80 font-medium text-zinc-950 dark:bg-zinc-800 dark:text-zinc-50"
                : "text-zinc-700 hover:bg-zinc-100 dark:text-zinc-300 dark:hover:bg-zinc-900"
            }`}
          >
            <span className="flex items-center gap-2">
              <Download className="h-3.5 w-3.5 text-zinc-400" />
              导入与墓碑
            </span>
          </button>

          <button
            type="button"
            onClick={() => onNavigate("/settings")}
            className={`flex w-full items-center justify-between rounded-lg py-1.5 sidebar-pin:py-1 pr-3 pl-2.5 text-xs transition ${
              activePage === "settings"
                ? "bg-zinc-200/80 font-medium text-zinc-950 dark:bg-zinc-800 dark:text-zinc-50"
                : "text-zinc-700 hover:bg-zinc-100 dark:text-zinc-300 dark:hover:bg-zinc-900"
            }`}
          >
            <span className="flex items-center gap-2">
              <Settings className="h-3.5 w-3.5 text-zinc-400" />
              设置
            </span>
          </button>
        </div>
      </nav>

      <div className="flex shrink-0 items-center justify-between border-t border-zinc-200 px-3 py-2.5 text-xs text-zinc-500 dark:border-zinc-800 dark:text-zinc-400">
        <span className="truncate font-mono text-[11px]">{me.actor}</span>
        <div className="flex items-center gap-1">
          <button
            type="button"
            onClick={onCycleTheme}
            title={`主题：${themeLabel}（点击切换）`}
            aria-label={`切换主题（当前：${themeLabel}）`}
            className="rounded-md p-1.5 transition hover:bg-zinc-200/70 hover:text-zinc-900 dark:hover:bg-zinc-800 dark:hover:text-zinc-100"
          >
            <ThemeIcon className="h-3.5 w-3.5" />
          </button>
          <button
            type="button"
            onClick={onLogout}
            title="退出登录"
            aria-label="退出登录"
            className="rounded-md p-1.5 transition hover:bg-zinc-200/70 hover:text-zinc-900 dark:hover:bg-zinc-800 dark:hover:text-zinc-100"
          >
            <LogOut className="h-3.5 w-3.5" />
          </button>
        </div>
      </div>
      <ContextMenu
        anchor={sidebarMenu?.anchor ?? null}
        entries={sidebarMenuEntries}
        onClose={() => setSidebarMenu(null)}
        ariaLabel={sidebarMenu?.kind === "smartlist" ? "视图操作菜单" : "文件夹操作菜单"}
      />
    </aside>
  );
}
