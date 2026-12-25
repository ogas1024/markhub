import { useState, type MouseEvent } from "react";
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
}

function FolderNodeRow({
  node,
  activeFolderId,
  menuFolderId,
  collapsed,
  toggleCollapse,
  onSelect,
  onContextMenu,
  onOpenButtonMenu,
}: {
  node: FolderTreeNodeDTO;
  activeFolderId?: string;
  menuFolderId?: string;
  collapsed: Record<string, boolean>;
  toggleCollapse: (id: string) => void;
  onSelect: (id: string) => void;
  onContextMenu: (node: FolderTreeNodeDTO, event: MouseEvent) => void;
  onOpenButtonMenu: (node: FolderTreeNodeDTO, el: HTMLElement) => void;
}) {
  const hasChildren = Boolean(node.children && node.children.length > 0);
  const isCollapsed = Boolean(collapsed[node.id]);
  const isActive = activeFolderId === node.id;
  const isMenuOpen = menuFolderId === node.id;

  return (
    <li>
      <div
        onContextMenu={(e) => onContextMenu(node, e)}
        className={`group flex items-center justify-between gap-1 rounded-lg py-1.5 pr-3 pl-1.5 text-xs transition ${
          isActive
            ? "bg-zinc-200/80 font-medium text-zinc-950 dark:bg-zinc-800 dark:text-zinc-50"
            : isMenuOpen
              ? "bg-zinc-100 text-zinc-900 dark:bg-zinc-900 dark:text-zinc-100"
              : "text-zinc-700 hover:bg-zinc-100 dark:text-zinc-300 dark:hover:bg-zinc-900"
        }`}
      >
        <div className="flex min-w-0 flex-1 items-center gap-1">
          {hasChildren ? (
            <button
              type="button"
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
            className="flex min-w-0 flex-1 items-center gap-1.5 text-left"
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

        <div className="flex shrink-0 items-center">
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
            className={`-mr-1 items-center justify-center rounded p-0.5 text-zinc-400 transition hover:bg-zinc-200 hover:text-zinc-800 dark:hover:bg-zinc-700 dark:hover:text-zinc-100 ${
              isMenuOpen
                ? "inline-flex bg-zinc-200 text-zinc-800 dark:bg-zinc-700 dark:text-zinc-100"
                : "hidden group-hover:inline-flex group-focus-within:inline-flex"
            }`}
          >
            <MoreHorizontal className="h-3.5 w-3.5" />
          </button>
          <span
            className={`shrink-0 font-mono text-[11px] tabular-nums text-zinc-400 ${
              isMenuOpen ? "hidden" : "group-hover:hidden group-focus-within:hidden"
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
        onContextMenu={(e) => onContextMenu(node, e)}
        className={`group flex items-center justify-between gap-1 rounded-lg py-1.5 pr-3 pl-1.5 text-xs transition ${
          isActive
            ? "bg-zinc-200/80 font-medium text-zinc-950 dark:bg-zinc-800 dark:text-zinc-50"
            : isMenuOpen
              ? "bg-zinc-100 text-zinc-900 dark:bg-zinc-900 dark:text-zinc-100"
              : "text-zinc-700 hover:bg-zinc-100 dark:text-zinc-300 dark:hover:bg-zinc-900"
        }`}
      >
        <div className="flex min-w-0 flex-1 items-center gap-1">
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
            className="flex min-w-0 flex-1 items-center gap-1.5 text-left"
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

        <div className="flex shrink-0 items-center">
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
            className={`-mr-1 items-center justify-center rounded p-0.5 text-zinc-400 transition hover:bg-zinc-200 hover:text-zinc-800 dark:hover:bg-zinc-700 dark:hover:text-zinc-100 ${
              isMenuOpen
                ? "inline-flex bg-zinc-200 text-zinc-800 dark:bg-zinc-700 dark:text-zinc-100"
                : "hidden group-hover:inline-flex group-focus-within:inline-flex"
            }`}
          >
            <MoreHorizontal className="h-3.5 w-3.5" />
          </button>
          <span
            className={`shrink-0 font-mono text-[11px] tabular-nums text-zinc-400 ${
              isMenuOpen ? "hidden" : "group-hover:hidden group-focus-within:hidden"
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
}: SidebarProps) {
  const [collapsedFolders, setCollapsedFolders] = useState<Record<string, boolean>>({});
  const [collapsedSmartLists, setCollapsedSmartLists] = useState<Record<string, boolean>>({});
  const [tagsExpanded, setTagsExpanded] = useState(true);
  const [sidebarMenu, setSidebarMenu] = useState<
    | { kind: "folder"; folder: FolderTreeNodeDTO; anchor: ContextMenuAnchor }
    | { kind: "smartlist"; smartList: SmartListTreeNodeDTO; anchor: ContextMenuAnchor }
    | null
  >(null);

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

  const formalTags = tags.filter((t) => t.status === "formal").slice(0, 24);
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
      <div className="flex h-13 items-center justify-between border-b border-zinc-200 px-3.5 dark:border-zinc-800">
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

      <nav className="flex-1 space-y-5 overflow-y-auto px-2.5 py-3">
        <div className="space-y-0.5">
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
            onClick={() => selectWorkbench({ type: "inbox" })}
            className={`flex w-full items-center justify-between rounded-lg py-1.5 pr-3 pl-2.5 text-xs transition ${
              isWorkbench && scope.type === "inbox"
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

        <div>
          <div className="mb-1 flex items-center justify-between px-2.5">
            <span className="text-[11px] font-medium text-zinc-400 dark:text-zinc-500">文件夹</span>
            <button
              type="button"
              onClick={() => onCreateFolder(undefined)}
              title="新建根文件夹"
              aria-label="新建根文件夹"
              className="rounded p-0.5 text-zinc-400 transition hover:bg-zinc-200 hover:text-zinc-800 dark:hover:bg-zinc-800 dark:hover:text-zinc-200"
            >
              <Plus className="h-3 w-3" />
            </button>
          </div>
          {folderTree.length === 0 ? (
            <p className="px-2.5 py-1.5 text-[11px] text-zinc-400">暂无文件夹</p>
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
                />
              ))}
            </ul>
          )}
        </div>

        <div>
          <div className="mb-1 flex items-center justify-between px-2.5">
            <span className="text-[11px] font-medium text-zinc-400 dark:text-zinc-500">视图 (SmartList)</span>
            <button
              type="button"
              onClick={() => onCreateSmartList(undefined)}
              title="新建 SmartList 纯查询视图"
              aria-label="新建 SmartList 视图"
              className="rounded p-0.5 text-zinc-400 transition hover:bg-zinc-200 hover:text-zinc-800 dark:hover:bg-zinc-800 dark:hover:text-zinc-200"
            >
              <Plus className="h-3 w-3" />
            </button>
          </div>
          {smartListTree.length === 0 ? (
            <p className="px-2.5 py-1.5 text-[11px] text-zinc-400">暂无纯查询视图</p>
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

        {formalTags.length > 0 && (
          <div>
            <button
              type="button"
              onClick={() => setTagsExpanded((v) => !v)}
              className="mb-1 flex w-full items-center justify-between pr-3 pl-2.5 text-[11px] font-medium text-zinc-400 hover:text-zinc-600 dark:text-zinc-500 dark:hover:text-zinc-300"
            >
              <span>正式标签</span>
              {tagsExpanded ? <ChevronDown className="h-3 w-3" /> : <ChevronRight className="h-3 w-3" />}
            </button>
            {tagsExpanded && (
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
          </div>
        )}

        <div className="space-y-0.5 border-t border-zinc-200 pt-3 dark:border-zinc-800">
          <button
            type="button"
            onClick={() => onNavigate("/start")}
            className={`flex w-full items-center justify-between rounded-lg py-1.5 pr-3 pl-2.5 text-xs transition ${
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
            className={`flex w-full items-center justify-between rounded-lg py-1.5 pr-3 pl-2.5 text-xs transition ${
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
            className={`flex w-full items-center justify-between rounded-lg py-1.5 pr-3 pl-2.5 text-xs transition ${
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
            onClick={() => selectWorkbench({ type: "trash" })}
            className={`flex w-full items-center justify-between rounded-lg py-1.5 pr-3 pl-2.5 text-xs transition ${
              isWorkbench && scope.type === "trash"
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
            className={`flex w-full items-center justify-between rounded-lg py-1.5 pr-3 pl-2.5 text-xs transition ${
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
            className={`flex w-full items-center justify-between rounded-lg py-1.5 pr-3 pl-2.5 text-xs transition ${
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

      <div className="flex items-center justify-between border-t border-zinc-200 px-3 py-2.5 text-xs text-zinc-500 dark:border-zinc-800 dark:text-zinc-400">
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
