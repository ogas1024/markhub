import { useEffect, useMemo, useRef, useState } from "react";
import {
  Check,
  ChevronDown,
  ChevronRight,
  Folder,
  FolderOpen,
  Inbox,
  Lock,
  Search,
  X,
} from "lucide-react";
import type { FolderTreeNodeDTO } from "../lib/types";

const INBOX_OPTION_ID = "__inbox__";

export interface FolderPickerDialogProps {
  open: boolean;
  title?: string;
  subtitle?: string;
  folderTree: FolderTreeNodeDTO[];
  /**
   * Current folder assignment when moving a single item:
   * - `null`: currently in Inbox
   * - `string`: currently in that folder
   * - `undefined`: multi-select batch move (no single current folder)
   */
  currentFolderId?: string | null;
  inboxCount?: number;
  onSelect: (folderId: string | null, folderLabel: string) => void;
  onClose: () => void;
}

interface FilteredTreeNode {
  node: FolderTreeNodeDTO;
  path: string;
  isPrivate: boolean;
  matchesSelf: boolean;
  children: FilteredTreeNode[];
}

interface PickerOption {
  id: string;
  folderId: string | null;
  label: string;
  matchesSelf: boolean;
}

function filterFolderTree(
  nodes: FolderTreeNodeDTO[] | null | undefined,
  normalizedQuery: string,
  parentPath = "",
  parentPrivate = false,
): FilteredTreeNode[] {
  if (!nodes || nodes.length === 0) return [];
  const out: FilteredTreeNode[] = [];
  for (const node of nodes) {
    const path = parentPath ? `${parentPath} / ${node.name}` : node.name;
    const isPrivate = parentPrivate || node.is_private;
    const children = filterFolderTree(node.children, normalizedQuery, path, isPrivate);
    if (!normalizedQuery) {
      out.push({ node, path, isPrivate, matchesSelf: false, children });
      continue;
    }
    const matchesSelf =
      node.name.toLowerCase().includes(normalizedQuery) ||
      path.toLowerCase().includes(normalizedQuery);
    if (matchesSelf || children.length > 0) {
      out.push({ node, path, isPrivate, matchesSelf, children });
    }
  }
  return out;
}

function collectVisibleOptions(
  nodes: FilteredTreeNode[],
  collapsed: Record<string, boolean>,
  isSearching: boolean,
  out: PickerOption[],
): void {
  for (const entry of nodes) {
    out.push({
      id: entry.node.id,
      folderId: entry.node.id,
      label: entry.path,
      matchesSelf: entry.matchesSelf,
    });
    if (entry.children.length > 0 && (isSearching || !collapsed[entry.node.id])) {
      collectVisibleOptions(entry.children, collapsed, isSearching, out);
    }
  }
}

export function FolderPickerDialog(props: FolderPickerDialogProps) {
  if (!props.open) return null;
  return <FolderPickerDialogContent {...props} />;
}

function FolderPickerDialogContent({
  title = "选择目标文件夹",
  subtitle,
  folderTree,
  currentFolderId,
  inboxCount,
  onSelect,
  onClose,
}: FolderPickerDialogProps) {
  const [query, setQuery] = useState("");
  const [collapsed, setCollapsed] = useState<Record<string, boolean>>({});
  const [activeState, setActiveState] = useState<{
    key: string;
    id: string | null;
    fromKeyboard: boolean;
    seq: number;
  }>({ key: "", id: null, fromKeyboard: false, seq: 0 });
  const inputRef = useRef<HTMLInputElement>(null);
  const optionRefs = useRef<Map<string, HTMLButtonElement>>(new Map());

  const normalizedQuery = query.trim().toLowerCase();
  const isSearching = normalizedQuery.length > 0;

  const showInbox =
    !isSearching ||
    "收件箱".includes(normalizedQuery) ||
    "inbox".includes(normalizedQuery) ||
    "收件箱 (inbox)".includes(normalizedQuery);

  const filteredTree = useMemo(
    () => filterFolderTree(folderTree, normalizedQuery),
    [folderTree, normalizedQuery],
  );

  const visibleOptions = useMemo(() => {
    const out: PickerOption[] = [];
    if (showInbox) {
      out.push({
        id: INBOX_OPTION_ID,
        folderId: null,
        label: "收件箱",
        matchesSelf: isSearching,
      });
    }
    collectVisibleOptions(filteredTree, collapsed, isSearching, out);
    return out;
  }, [showInbox, isSearching, filteredTree, collapsed]);

  const defaultActiveId = useMemo(() => {
    if (visibleOptions.length === 0) return null;
    if (isSearching) {
      const firstMatch = visibleOptions.find((opt) => opt.matchesSelf);
      return firstMatch ? firstMatch.id : visibleOptions[0].id;
    }
    if (currentFolderId === null) {
      return visibleOptions.some((opt) => opt.id === INBOX_OPTION_ID)
        ? INBOX_OPTION_ID
        : visibleOptions[0].id;
    }
    if (currentFolderId && visibleOptions.some((opt) => opt.id === currentFolderId)) {
      return currentFolderId;
    }
    return visibleOptions[0].id;
  }, [visibleOptions, isSearching, currentFolderId]);

  const activeId = useMemo(() => {
    if (
      activeState.key === normalizedQuery &&
      activeState.id &&
      visibleOptions.some((opt) => opt.id === activeState.id)
    ) {
      return activeState.id;
    }
    return defaultActiveId;
  }, [activeState.id, activeState.key, normalizedQuery, visibleOptions, defaultActiveId]);

  useEffect(() => {
    inputRef.current?.focus({ preventScroll: true });
  }, []);

  useEffect(() => {
    const onKeyDown = (e: KeyboardEvent) => {
      if (e.key === "Escape") {
        e.preventDefault();
        e.stopPropagation();
        onClose();
      }
    };
    window.addEventListener("keydown", onKeyDown, true);
    return () => window.removeEventListener("keydown", onKeyDown, true);
  }, [onClose]);

  useEffect(() => {
    if (!activeState.fromKeyboard || !activeId) return;
    const el = optionRefs.current.get(activeId);
    if (el && typeof el.scrollIntoView === "function") {
      el.scrollIntoView({ block: "nearest" });
    }
  }, [activeId, activeState.fromKeyboard, activeState.seq]);

  const setActiveOption = (id: string, fromKeyboard: boolean) => {
    setActiveState((prev) => ({
      key: normalizedQuery,
      id,
      fromKeyboard,
      seq: prev.seq + 1,
    }));
  };

  const toggleCollapse = (id: string) => {
    setCollapsed((prev) => ({ ...prev, [id]: !prev[id] }));
  };

  const commitOption = (option: PickerOption) => {
    onSelect(option.folderId, option.label);
    onClose();
  };

  const handleInputKeyDown = (e: React.KeyboardEvent<HTMLInputElement>) => {
    if (e.nativeEvent.isComposing) return;

    if (e.key === "ArrowDown") {
      if (visibleOptions.length === 0) return;
      e.preventDefault();
      const idx = activeId ? visibleOptions.findIndex((o) => o.id === activeId) : -1;
      const next = visibleOptions[(idx + 1) % visibleOptions.length];
      setActiveOption(next.id, true);
      return;
    }

    if (e.key === "ArrowUp") {
      if (visibleOptions.length === 0) return;
      e.preventDefault();
      const idx = activeId ? visibleOptions.findIndex((o) => o.id === activeId) : -1;
      const prev =
        visibleOptions[
          idx < 0
            ? visibleOptions.length - 1
            : (idx - 1 + visibleOptions.length) % visibleOptions.length
        ];
      setActiveOption(prev.id, true);
      return;
    }

    if (e.key === "Enter") {
      e.preventDefault();
      if (!activeId) return;
      const selected = visibleOptions.find((o) => o.id === activeId);
      if (selected) {
        commitOption(selected);
      }
    }
  };

  const renderTreeNodes = (nodes: FilteredTreeNode[]) => (
    <ul className="space-y-0.5">
      {nodes.map((entry) => {
        const { node, path, isPrivate, children } = entry;
        const hasChildren = children.length > 0;
        const isCollapsed = !isSearching && Boolean(collapsed[node.id]);
        const isCurrent = currentFolderId === node.id;
        const isActive = activeId === node.id;

        return (
          <li key={node.id}>
            <div
              data-picker-folder-id={node.id}
              className={`group flex h-8 items-center gap-1 rounded-lg pr-2.5 pl-1.5 text-xs transition ${
                isActive
                  ? "bg-zinc-100 ring-1 ring-inset ring-zinc-300/80 dark:bg-zinc-800/90 dark:ring-zinc-700/80"
                  : isCurrent
                    ? "bg-zinc-100/70 dark:bg-zinc-800/50"
                    : "hover:bg-zinc-100/80 dark:hover:bg-zinc-800/70"
              }`}
            >
              {hasChildren ? (
                <button
                  type="button"
                  data-picker-toggle={node.id}
                  aria-label={isCollapsed ? `展开 ${node.name}` : `收起 ${node.name}`}
                  aria-expanded={!isCollapsed}
                  onClick={(e) => {
                    e.stopPropagation();
                    toggleCollapse(node.id);
                  }}
                  className="rounded p-0.5 text-zinc-400 transition hover:bg-zinc-200/80 hover:text-zinc-700 dark:hover:bg-zinc-700 dark:hover:text-zinc-200"
                >
                  {isCollapsed ? (
                    <ChevronRight className="h-3.5 w-3.5" />
                  ) : (
                    <ChevronDown className="h-3.5 w-3.5" />
                  )}
                </button>
              ) : (
                <span className="inline-block w-4.5 shrink-0" />
              )}

              <button
                ref={(el) => {
                  if (el) optionRefs.current.set(node.id, el);
                  else optionRefs.current.delete(node.id);
                }}
                type="button"
                role="option"
                aria-selected={isActive}
                title={path}
                onMouseEnter={() => setActiveOption(node.id, false)}
                onClick={() =>
                  commitOption({
                    id: node.id,
                    folderId: node.id,
                    label: path,
                    matchesSelf: entry.matchesSelf,
                  })
                }
                className="flex h-full min-w-0 flex-1 items-center justify-between gap-2 text-left outline-none"
              >
                <span className="flex min-w-0 items-center gap-1.5">
                  {hasChildren && !isCollapsed ? (
                    <FolderOpen className="h-3.5 w-3.5 shrink-0 text-zinc-500 dark:text-zinc-400" />
                  ) : (
                    <Folder className="h-3.5 w-3.5 shrink-0 text-zinc-400" />
                  )}
                  <span
                    className={`truncate ${
                      isCurrent || isActive
                        ? "font-medium text-zinc-950 dark:text-zinc-50"
                        : isSearching && !entry.matchesSelf
                          ? "text-zinc-400 dark:text-zinc-500"
                          : hasChildren
                            ? "font-medium text-zinc-800 dark:text-zinc-200"
                            : "text-zinc-700 dark:text-zinc-300"
                    }`}
                  >
                    {node.name}
                  </span>
                  {isPrivate && (
                    <span title="隐私文件夹">
                      <Lock className="h-3 w-3 shrink-0 text-zinc-400" />
                    </span>
                  )}
                </span>

                <span className="flex shrink-0 items-center gap-1.5">
                  {isCurrent && (
                    <span className="inline-flex items-center gap-0.5 rounded bg-zinc-200/80 px-1.5 py-0.5 text-[10px] font-medium text-zinc-700 dark:bg-zinc-700 dark:text-zinc-200">
                      <Check className="h-2.5 w-2.5" />
                      当前
                    </span>
                  )}
                  <span
                    aria-hidden="true"
                    className="font-mono text-[11px] tabular-nums text-zinc-400"
                  >
                    {node.subtree_item_count}
                  </span>
                </span>
              </button>
            </div>

            {hasChildren && !isCollapsed && (
              <div className="mt-0.5 ml-3.5 border-l border-zinc-200/80 pl-1 dark:border-zinc-800">
                {renderTreeNodes(children)}
              </div>
            )}
          </li>
        );
      })}
    </ul>
  );

  const isInboxCurrent = currentFolderId === null;
  const isInboxActive = activeId === INBOX_OPTION_ID;

  return (
    <div
      className="fixed inset-0 z-50 flex items-start justify-center bg-zinc-950/40 px-3 pt-[8vh] backdrop-blur-[1px] sm:px-4 sm:pt-[12vh]"
      onClick={onClose}
    >
      <div
        role="dialog"
        aria-modal="true"
        aria-label={title}
        className="w-full max-w-md overflow-hidden rounded-xl border border-zinc-200 bg-white shadow-2xl dark:border-zinc-800 dark:bg-zinc-900"
        onClick={(e) => e.stopPropagation()}
      >
        <div className="flex items-center justify-between gap-2 border-b border-zinc-200/80 px-4 py-2.5 dark:border-zinc-800">
          <div className="min-w-0">
            <h2 className="truncate text-sm font-semibold text-zinc-900 dark:text-zinc-100">
              {title}
            </h2>
            {subtitle && (
              <p className="truncate text-[11px] text-zinc-500 dark:text-zinc-400">
                {subtitle}
              </p>
            )}
          </div>
          <button
            type="button"
            onClick={onClose}
            aria-label="关闭文件夹选择器"
            className="rounded-md p-1 text-zinc-400 transition hover:bg-zinc-100 hover:text-zinc-700 dark:hover:bg-zinc-800 dark:hover:text-zinc-200"
          >
            <X className="h-4 w-4" />
          </button>
        </div>

        <div className="flex items-center gap-2 border-b border-zinc-200/80 px-3.5 py-2.5 dark:border-zinc-800">
          <Search className="h-3.5 w-3.5 shrink-0 text-zinc-400" />
          <input
            ref={inputRef}
            type="text"
            autoFocus
            aria-label="搜索文件夹"
            value={query}
            onChange={(e) => {
              setQuery(e.target.value);
              setActiveState((prev) => ({
                key: e.target.value.trim().toLowerCase(),
                id: null,
                fromKeyboard: false,
                seq: prev.seq + 1,
              }));
            }}
            onKeyDown={handleInputKeyDown}
            placeholder="搜索文件夹名称或路径…"
            className="flex-1 bg-transparent text-xs text-zinc-900 outline-none placeholder:text-zinc-400 dark:text-zinc-100 dark:placeholder:text-zinc-500"
          />
          {query && (
            <button
              type="button"
              aria-label="清空文件夹搜索"
              onClick={() => {
                setQuery("");
                setActiveState((prev) => ({
                  key: "",
                  id: null,
                  fromKeyboard: false,
                  seq: prev.seq + 1,
                }));
                inputRef.current?.focus();
              }}
              className="rounded p-0.5 text-zinc-400 hover:text-zinc-700 dark:hover:text-zinc-200"
            >
              <X className="h-3.5 w-3.5" />
            </button>
          )}
          <kbd className="rounded border border-zinc-200 px-1.5 py-0.5 font-mono text-[10px] text-zinc-400 dark:border-zinc-700">
            ESC
          </kbd>
        </div>

        <div
          role="listbox"
          aria-label="文件夹列表"
          className="max-h-[55vh] overflow-y-auto p-2"
        >
          {showInbox && (
            <button
              ref={(el) => {
                if (el) optionRefs.current.set(INBOX_OPTION_ID, el);
                else optionRefs.current.delete(INBOX_OPTION_ID);
              }}
              type="button"
              role="option"
              aria-selected={isInboxActive}
              onMouseEnter={() => setActiveOption(INBOX_OPTION_ID, false)}
              onClick={() =>
                commitOption({
                  id: INBOX_OPTION_ID,
                  folderId: null,
                  label: "收件箱",
                  matchesSelf: isSearching,
                })
              }
              className={`flex h-8 w-full items-center justify-between gap-2 rounded-lg px-2.5 text-left text-xs outline-none transition ${
                isInboxActive
                  ? "bg-zinc-100 font-medium text-zinc-950 ring-1 ring-inset ring-zinc-300/80 dark:bg-zinc-800/90 dark:text-zinc-50 dark:ring-zinc-700/80"
                  : isInboxCurrent
                    ? "bg-zinc-100/70 font-medium text-zinc-950 dark:bg-zinc-800/50 dark:text-zinc-50"
                    : "text-zinc-700 hover:bg-zinc-100/80 dark:text-zinc-200 dark:hover:bg-zinc-800/70"
              }`}
            >
              <span className="flex min-w-0 items-center gap-2">
                <Inbox className="h-3.5 w-3.5 shrink-0 text-zinc-400" />
                <span className="truncate">收件箱 (Inbox)</span>
              </span>
              <span className="flex shrink-0 items-center gap-1.5">
                {isInboxCurrent && (
                  <span className="inline-flex items-center gap-0.5 rounded bg-zinc-200/80 px-1.5 py-0.5 text-[10px] font-medium text-zinc-700 dark:bg-zinc-700 dark:text-zinc-200">
                    <Check className="h-2.5 w-2.5" />
                    当前
                  </span>
                )}
                {typeof inboxCount === "number" && (
                  <span
                    aria-hidden="true"
                    className="font-mono text-[11px] tabular-nums text-zinc-400"
                  >
                    {inboxCount}
                  </span>
                )}
              </span>
            </button>
          )}

          {showInbox && filteredTree.length > 0 && (
            <div className="my-1.5 h-px bg-zinc-100 dark:bg-zinc-800" />
          )}

          {filteredTree.length > 0 ? (
            renderTreeNodes(filteredTree)
          ) : !showInbox ? (
            <p className="px-3 py-8 text-center text-xs text-zinc-400">
              未找到匹配的文件夹
            </p>
          ) : folderTree.length === 0 ? (
            <p className="px-3 py-4 text-center text-[11px] text-zinc-400">
              暂无自定义文件夹
            </p>
          ) : null}
        </div>

        <div className="flex items-center justify-between border-t border-zinc-100 px-3.5 py-2 text-[11px] text-zinc-400 dark:border-zinc-800">
          <span>↑↓ 导航 · ↵ 选择 · Esc 关闭</span>
          {visibleOptions.length > 0 && (
            <span className="font-mono tabular-nums">{visibleOptions.length} 项</span>
          )}
        </div>
      </div>
    </div>
  );
}
