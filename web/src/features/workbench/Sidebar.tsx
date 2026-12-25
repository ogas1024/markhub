import { useState } from "react";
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
  LogOut,
  Monitor,
  Moon,
  Pencil,
  Plus,
  Settings,
  Sparkles,
  Sun,
  Table2,
  Tag,
  Trash2,
} from "lucide-react";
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
  structureVersion: number;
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
  onDeleteFolder: (folder: FolderDTO) => void;
  onCreateSmartList: (parentId?: string) => void;
  onEditSmartList: (smartList: SmartListDTO) => void;
  onDeleteSmartList: (smartList: SmartListDTO) => void;
}

function FolderNodeRow({
  node,
  activeFolderId,
  collapsed,
  toggleCollapse,
  onSelect,
  onCreateChild,
  onEdit,
  onMerge,
  onDelete,
}: {
  node: FolderTreeNodeDTO;
  activeFolderId?: string;
  collapsed: Record<string, boolean>;
  toggleCollapse: (id: string) => void;
  onSelect: (id: string) => void;
  onCreateChild: (parentId: string) => void;
  onEdit: (folder: FolderDTO) => void;
  onMerge: (folder: FolderDTO) => void;
  onDelete: (folder: FolderDTO) => void;
}) {
  const hasChildren = Boolean(node.children && node.children.length > 0);
  const isCollapsed = Boolean(collapsed[node.id]);
  const isActive = activeFolderId === node.id;

  return (
    <li>
      <div
        className={`group flex items-center justify-between gap-1 rounded-lg py-1.5 pr-3 pl-1.5 text-xs transition ${
          isActive
            ? "bg-zinc-200/80 font-medium text-zinc-950 dark:bg-zinc-800 dark:text-zinc-50"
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

        <div className="flex shrink-0 items-center gap-0.5">
          <div className="hidden items-center gap-0.5 group-hover:flex">
            <button
              type="button"
              title="新建子文件夹"
              aria-label={`在 ${node.name} 下新建子文件夹`}
              onClick={(e) => {
                e.stopPropagation();
                onCreateChild(node.id);
              }}
              className="rounded p-0.5 text-zinc-400 hover:bg-zinc-200 hover:text-zinc-800 dark:hover:bg-zinc-700 dark:hover:text-zinc-100"
            >
              <FolderPlus className="h-3 w-3" />
            </button>
            <button
              type="button"
              title="重命名 / 编辑"
              aria-label={`编辑文件夹 ${node.name}`}
              onClick={(e) => {
                e.stopPropagation();
                onEdit(node);
              }}
              className="rounded p-0.5 text-zinc-400 hover:bg-zinc-200 hover:text-zinc-800 dark:hover:bg-zinc-700 dark:hover:text-zinc-100"
            >
              <Pencil className="h-3 w-3" />
            </button>
            <button
              type="button"
              title="合并到其他文件夹"
              aria-label={`合并文件夹 ${node.name}`}
              onClick={(e) => {
                e.stopPropagation();
                onMerge(node);
              }}
              className="rounded p-0.5 text-zinc-400 hover:bg-zinc-200 hover:text-zinc-800 dark:hover:bg-zinc-700 dark:hover:text-zinc-100"
            >
              <GitMerge className="h-3 w-3" />
            </button>
            {!hasChildren && (
              <button
                type="button"
                title="删除文件夹（条目回到 Inbox）"
                aria-label={`删除文件夹 ${node.name}`}
                onClick={(e) => {
                  e.stopPropagation();
                  onDelete(node);
                }}
                className="rounded p-0.5 text-zinc-400 hover:bg-red-100 hover:text-red-600 dark:hover:bg-red-950/60 dark:hover:text-red-400"
              >
                <Trash2 className="h-3 w-3" />
              </button>
            )}
          </div>
          <span className="shrink-0 font-mono text-[11px] tabular-nums text-zinc-400 group-hover:hidden">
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
              collapsed={collapsed}
              toggleCollapse={toggleCollapse}
              onSelect={onSelect}
              onCreateChild={onCreateChild}
              onEdit={onEdit}
              onMerge={onMerge}
              onDelete={onDelete}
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
  collapsed,
  toggleCollapse,
  onSelect,
  onCreateChild,
  onEdit,
  onDelete,
}: {
  node: SmartListTreeNodeDTO;
  activeSmartListId?: string;
  collapsed: Record<string, boolean>;
  toggleCollapse: (id: string) => void;
  onSelect: (id: string) => void;
  onCreateChild: (parentId: string) => void;
  onEdit: (smartList: SmartListDTO) => void;
  onDelete: (smartList: SmartListDTO) => void;
}) {
  const hasChildren = Boolean(node.children && node.children.length > 0);
  const isCollapsed = Boolean(collapsed[node.id]);
  const isActive = activeSmartListId === node.id;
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
        className={`group flex items-center justify-between gap-1 rounded-lg py-1.5 pr-3 pl-1.5 text-xs transition ${
          isActive
            ? "bg-zinc-200/80 font-medium text-zinc-950 dark:bg-zinc-800 dark:text-zinc-50"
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

        <div className="flex shrink-0 items-center gap-0.5">
          <div className="hidden items-center gap-0.5 group-hover:flex">
            <button
              type="button"
              title="新建子视图"
              aria-label={`在 ${node.name} 下新建子视图`}
              onClick={(e) => {
                e.stopPropagation();
                onCreateChild(node.id);
              }}
              className="rounded p-0.5 text-zinc-400 hover:bg-zinc-200 hover:text-zinc-800 dark:hover:bg-zinc-700 dark:hover:text-zinc-100"
            >
              <Plus className="h-3 w-3" />
            </button>
            <button
              type="button"
              title="编辑视图"
              aria-label={`编辑视图 ${node.name}`}
              onClick={(e) => {
                e.stopPropagation();
                onEdit(node);
              }}
              className="rounded p-0.5 text-zinc-400 hover:bg-zinc-200 hover:text-zinc-800 dark:hover:bg-zinc-700 dark:hover:text-zinc-100"
            >
              <Pencil className="h-3 w-3" />
            </button>
            <button
              type="button"
              title="删除视图（不影响条目）"
              aria-label={`删除视图 ${node.name}`}
              onClick={(e) => {
                e.stopPropagation();
                onDelete(node);
              }}
              className="rounded p-0.5 text-zinc-400 hover:bg-red-100 hover:text-red-600 dark:hover:bg-red-950/60 dark:hover:text-red-400"
            >
              <Trash2 className="h-3 w-3" />
            </button>
          </div>
          <span className="shrink-0 font-mono text-[11px] tabular-nums text-zinc-400 group-hover:hidden">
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
              collapsed={collapsed}
              toggleCollapse={toggleCollapse}
              onSelect={onSelect}
              onCreateChild={onCreateChild}
              onEdit={onEdit}
              onDelete={onDelete}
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
  structureVersion,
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
  onDeleteFolder,
  onCreateSmartList,
  onEditSmartList,
  onDeleteSmartList,
}: SidebarProps) {
  const [collapsedFolders, setCollapsedFolders] = useState<Record<string, boolean>>({});
  const [collapsedSmartLists, setCollapsedSmartLists] = useState<Record<string, boolean>>({});
  const [tagsExpanded, setTagsExpanded] = useState(true);

  const toggleCollapse = (id: string) => {
    setCollapsedFolders((prev) => ({ ...prev, [id]: !prev[id] }));
  };

  const toggleSmartListCollapse = (id: string) => {
    setCollapsedSmartLists((prev) => ({ ...prev, [id]: !prev[id] }));
  };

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
          <span
            title="当前结构版本号"
            className="rounded border border-zinc-200 bg-white px-1.5 py-0 font-mono text-[10px] tabular-nums text-zinc-500 dark:border-zinc-800 dark:bg-zinc-900 dark:text-zinc-400"
          >
            v{structureVersion}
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
                  collapsed={collapsedFolders}
                  toggleCollapse={toggleCollapse}
                  onSelect={(id) => selectWorkbench({ type: "folder", folderId: id })}
                  onCreateChild={(parentId) => onCreateFolder(parentId)}
                  onEdit={onEditFolder}
                  onMerge={onMergeFolder}
                  onDelete={onDeleteFolder}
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
                  collapsed={collapsedSmartLists}
                  toggleCollapse={toggleSmartListCollapse}
                  onSelect={(id) => selectWorkbench({ type: "smartlist", smartListId: id })}
                  onCreateChild={(parentId) => onCreateSmartList(parentId)}
                  onEdit={onEditSmartList}
                  onDelete={onDeleteSmartList}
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
                ? stalePendingPlansCount > 0
                  ? `${pendingPlansCount} 个待审变更计划等待确认（另有 ${stalePendingPlansCount} 个已过期）`
                  : `${pendingPlansCount} 个待审变更计划等待确认`
                : hasStaleOnlyPlans
                  ? `${stalePendingPlansCount} 个已过期变更计划`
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
              <span className="shrink-0 font-mono text-[11px] tabular-nums text-zinc-400">
                {stalePendingPlansCount}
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
    </aside>
  );
}
