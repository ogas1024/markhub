import {
  useEffect,
  useId,
  useMemo,
  useRef,
  useState,
  type KeyboardEvent as ReactKeyboardEvent,
} from "react";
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
import {
  buildCachedFolderTree,
  getAncestorFolderIds,
  isCachedFolderPrivate,
  type CachedFolderTreeNode,
} from "../shared/localCache";
import type { CachedFolder } from "../shared/types";

const INBOX_OPTION_ID = "__inbox__";

export interface FolderTreeSelectProps {
  id?: string;
  folders: CachedFolder[];
  value: string;
  onChange: (folderId: string) => void;
  disabled?: boolean;
  emptyLabel?: string;
  ariaLabel?: string;
}

interface FilteredTreeNode {
  node: CachedFolderTreeNode;
  matchesSelf: boolean;
  children: FilteredTreeNode[];
}

interface VisibleOption {
  id: string;
  folderId: string;
  matchesSelf: boolean;
}

function filterTree(
  nodes: CachedFolderTreeNode[],
  normalizedQuery: string,
): FilteredTreeNode[] {
  const out: FilteredTreeNode[] = [];
  for (const node of nodes) {
    const children = filterTree(node.children, normalizedQuery);
    if (!normalizedQuery) {
      out.push({ node, matchesSelf: false, children });
      continue;
    }
    const matchesSelf =
      node.folder.name.toLowerCase().includes(normalizedQuery) ||
      node.folder.path.toLowerCase().includes(normalizedQuery);
    if (matchesSelf || children.length > 0) {
      out.push({ node, matchesSelf, children });
    }
  }
  return out;
}

function collectVisibleOptions(
  nodes: FilteredTreeNode[],
  expandedIds: Set<string>,
  isSearching: boolean,
  out: VisibleOption[],
): void {
  for (const entry of nodes) {
    const id = entry.node.folder.id;
    out.push({
      id,
      folderId: id,
      matchesSelf: entry.matchesSelf,
    });
    if (entry.children.length > 0 && (isSearching || expandedIds.has(id))) {
      collectVisibleOptions(entry.children, expandedIds, isSearching, out);
    }
  }
}

export function FolderTreeSelect({
  id,
  folders,
  value,
  onChange,
  disabled = false,
  emptyLabel = "收件箱 (Inbox)",
  ariaLabel,
}: FolderTreeSelectProps) {
  const [open, setOpen] = useState(false);
  const [query, setQuery] = useState("");
  const [expandedIds, setExpandedIds] = useState<Set<string>>(() => new Set());
  const [dropUp, setDropUp] = useState(false);
  const [activeState, setActiveState] = useState<{
    key: string;
    id: string | null;
    fromKeyboard: boolean;
    seq: number;
  }>({ key: "", id: null, fromKeyboard: false, seq: 0 });

  const containerRef = useRef<HTMLDivElement>(null);
  const triggerRef = useRef<HTMLButtonElement>(null);
  const searchInputRef = useRef<HTMLInputElement>(null);
  const optionRefs = useRef<Map<string, HTMLButtonElement>>(new Map());
  const listboxId = useId();

  const isOpen = open && !disabled;
  const normalizedQuery = query.trim().toLowerCase();
  const isSearching = normalizedQuery.length > 0;

  const tree = useMemo(() => buildCachedFolderTree(folders), [folders]);

  const selectedFolder = useMemo(
    () => (value ? folders.find((f) => f.id === value) : undefined),
    [folders, value],
  );
  const selectedIsPrivate = useMemo(
    () => (value ? isCachedFolderPrivate(folders, value) : false),
    [folders, value],
  );

  const showInbox =
    !isSearching ||
    "收件箱".includes(normalizedQuery) ||
    "inbox".includes(normalizedQuery) ||
    emptyLabel.toLowerCase().includes(normalizedQuery);

  const filteredTree = useMemo(
    () => filterTree(tree, normalizedQuery),
    [tree, normalizedQuery],
  );

  const visibleOptions = useMemo(() => {
    const out: VisibleOption[] = [];
    if (showInbox) {
      out.push({
        id: INBOX_OPTION_ID,
        folderId: "",
        matchesSelf: isSearching,
      });
    }
    collectVisibleOptions(filteredTree, expandedIds, isSearching, out);
    return out;
  }, [showInbox, isSearching, filteredTree, expandedIds]);

  const defaultActiveId = useMemo(() => {
    if (visibleOptions.length === 0) return null;
    if (isSearching) {
      const firstMatch = visibleOptions.find((opt) => opt.matchesSelf);
      return firstMatch ? firstMatch.id : visibleOptions[0].id;
    }
    const currentId = value || INBOX_OPTION_ID;
    if (visibleOptions.some((opt) => opt.id === currentId)) {
      return currentId;
    }
    return visibleOptions[0].id;
  }, [visibleOptions, isSearching, value]);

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

  const openDropdown = () => {
    if (disabled) return;
    const ancestors = getAncestorFolderIds(folders, value);
    setExpandedIds(new Set(ancestors));
    setQuery("");
    setActiveState((prev) => ({
      key: "",
      id: value || INBOX_OPTION_ID,
      fromKeyboard: false,
      seq: prev.seq + 1,
    }));

    if (triggerRef.current && typeof window !== "undefined") {
      const rect = triggerRef.current.getBoundingClientRect();
      const spaceBelow = window.innerHeight - rect.bottom;
      const spaceAbove = rect.top;
      setDropUp(spaceBelow < 240 && spaceAbove > spaceBelow);
    } else {
      setDropUp(false);
    }

    setOpen(true);
  };

  const closeDropdown = (restoreFocus = false) => {
    setOpen(false);
    setQuery("");
    if (restoreFocus) {
      triggerRef.current?.focus();
    }
  };

  useEffect(() => {
    if (!isOpen) return;
    searchInputRef.current?.focus({ preventScroll: true });
  }, [isOpen]);

  useEffect(() => {
    if (!isOpen) return;
    const handleMouseDown = (e: MouseEvent) => {
      if (containerRef.current && !containerRef.current.contains(e.target as Node)) {
        setOpen(false);
        setQuery("");
      }
    };
    document.addEventListener("mousedown", handleMouseDown);
    return () => document.removeEventListener("mousedown", handleMouseDown);
  }, [isOpen]);

  useEffect(() => {
    if (!isOpen || !activeState.fromKeyboard || !activeId) return;
    const el = optionRefs.current.get(activeId);
    if (el && typeof el.scrollIntoView === "function") {
      el.scrollIntoView({ block: "nearest" });
    }
  }, [isOpen, activeId, activeState.fromKeyboard, activeState.seq]);

  const setActiveOption = (optionId: string, fromKeyboard: boolean) => {
    setActiveState((prev) => ({
      key: normalizedQuery,
      id: optionId,
      fromKeyboard,
      seq: prev.seq + 1,
    }));
  };

  const toggleExpand = (folderId: string) => {
    setExpandedIds((prev) => {
      const next = new Set(prev);
      if (next.has(folderId)) {
        next.delete(folderId);
      } else {
        next.add(folderId);
      }
      return next;
    });
  };

  const selectOption = (folderId: string) => {
    onChange(folderId);
    closeDropdown(true);
  };

  const handleTriggerKeyDown = (e: ReactKeyboardEvent<HTMLButtonElement>) => {
    if (disabled) return;
    if (e.key === "ArrowDown" || e.key === "ArrowUp") {
      e.preventDefault();
      if (!isOpen) {
        openDropdown();
      }
      return;
    }
    if (e.key === "Escape" && isOpen) {
      e.preventDefault();
      closeDropdown(true);
    }
  };

  const handlePopoverKeyDown = (e: ReactKeyboardEvent<HTMLDivElement>) => {
    if (e.nativeEvent.isComposing) return;

    if (e.key === "Escape") {
      e.preventDefault();
      e.stopPropagation();
      closeDropdown(true);
      return;
    }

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
      // Allow chevron toggle buttons to handle their own Enter key cleanly.
      const target = e.target as HTMLElement | null;
      if (target?.dataset.folderToggle) return;

      e.preventDefault();
      if (!activeId) return;
      const selected = visibleOptions.find((o) => o.id === activeId);
      if (selected) {
        selectOption(selected.folderId);
      }
    }
  };

  const renderTreeNodes = (nodes: FilteredTreeNode[]) => (
    <ul className="mh-folder-tree-list">
      {nodes.map((entry) => {
        const { folder, isPrivate } = entry.node;
        const hasChildren = entry.children.length > 0;
        const isExpanded = hasChildren && (isSearching || expandedIds.has(folder.id));
        const isSelected = value === folder.id;
        const isActive = activeId === folder.id;

        return (
          <li key={folder.id} className="mh-folder-tree-item">
            <div
              className={`mh-folder-tree-row ${isActive ? "is-active" : ""} ${
                isSelected ? "is-selected" : ""
              }`}
              data-folder-id={folder.id}
            >
              {hasChildren ? (
                <button
                  type="button"
                  data-folder-toggle={folder.id}
                  aria-label={isExpanded ? `收起 ${folder.name}` : `展开 ${folder.name}`}
                  aria-expanded={isExpanded}
                  className="mh-folder-tree-toggle"
                  onClick={(e) => {
                    e.stopPropagation();
                    toggleExpand(folder.id);
                  }}
                >
                  {isExpanded ? <ChevronDown size={12} /> : <ChevronRight size={12} />}
                </button>
              ) : (
                <span className="mh-folder-tree-spacer" aria-hidden="true" />
              )}

              <button
                ref={(el) => {
                  if (el) optionRefs.current.set(folder.id, el);
                  else optionRefs.current.delete(folder.id);
                }}
                type="button"
                role="option"
                aria-selected={isSelected}
                title={folder.path}
                className="mh-folder-tree-option"
                onMouseEnter={() => setActiveOption(folder.id, false)}
                onClick={() => selectOption(folder.id)}
              >
                <span className="mh-folder-tree-label">
                  {isExpanded ? (
                    <FolderOpen size={13} className="mh-folder-tree-icon" />
                  ) : (
                    <Folder size={13} className="mh-folder-tree-icon" />
                  )}
                  <span
                    className={`mh-truncate ${
                      isSearching && !entry.matchesSelf ? "mh-folder-tree-ancestor-muted" : ""
                    }`}
                  >
                    {folder.name}
                  </span>
                  {isPrivate && (
                    <span
                      className="mh-folder-tree-lock"
                      title="隐私文件夹"
                      aria-label="隐私文件夹"
                    >
                      <Lock size={11} />
                    </span>
                  )}
                </span>

                <span className="mh-folder-tree-meta">
                  {isSelected && <Check size={12} className="mh-folder-tree-check" />}
                  {folder.itemCount > 0 && (
                    <span className="mh-folder-tree-count mh-mono mh-nums" aria-hidden="true">
                      {folder.itemCount}
                    </span>
                  )}
                </span>
              </button>
            </div>

            {hasChildren && isExpanded && (
              <div className="mh-folder-tree-children">{renderTreeNodes(entry.children)}</div>
            )}
          </li>
        );
      })}
    </ul>
  );

  const isInboxSelected = value === "";
  const isInboxActive = activeId === INBOX_OPTION_ID;
  const triggerText = selectedFolder ? selectedFolder.path : emptyLabel;

  return (
    <div ref={containerRef} className="mh-folder-tree">
      <button
        ref={triggerRef}
        id={id}
        type="button"
        disabled={disabled}
        aria-label={ariaLabel}
        aria-haspopup="listbox"
        aria-expanded={isOpen}
        aria-controls={isOpen ? listboxId : undefined}
        title={triggerText}
        className={`mh-folder-tree-trigger ${isOpen ? "is-open" : ""}`}
        onClick={() => {
          if (isOpen) {
            closeDropdown(false);
          } else {
            openDropdown();
          }
        }}
        onKeyDown={handleTriggerKeyDown}
      >
        <span className="mh-folder-tree-trigger-content">
          {selectedFolder ? (
            <Folder size={13} className="mh-folder-tree-icon" />
          ) : (
            <Inbox size={13} className="mh-folder-tree-icon" />
          )}
          <span className="mh-truncate">{triggerText}</span>
          {selectedIsPrivate && (
            <span className="mh-folder-tree-lock" title="隐私文件夹" aria-label="隐私文件夹">
              <Lock size={11} />
            </span>
          )}
        </span>
        <ChevronDown
          size={13}
          className={`mh-folder-tree-caret ${isOpen ? "is-open" : ""}`}
          aria-hidden="true"
        />
      </button>

      {isOpen && (
        <div
          className={`mh-folder-tree-popover ${dropUp ? "is-up" : ""}`}
          onKeyDown={handlePopoverKeyDown}
        >
          <div className="mh-folder-tree-search">
            <Search size={12} className="mh-folder-tree-search-icon" aria-hidden="true" />
            <input
              ref={searchInputRef}
              type="text"
              className="mh-folder-tree-search-input"
              aria-label="搜索文件夹"
              placeholder="搜索文件夹名称或路径…"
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
            />
            {query && (
              <button
                type="button"
                aria-label="清空文件夹搜索"
                className="mh-folder-tree-search-clear"
                onClick={() => {
                  setQuery("");
                  setActiveState((prev) => ({
                    key: "",
                    id: null,
                    fromKeyboard: false,
                    seq: prev.seq + 1,
                  }));
                  searchInputRef.current?.focus();
                }}
              >
                <X size={12} />
              </button>
            )}
          </div>

          <div
            id={listboxId}
            role="listbox"
            aria-label="文件夹列表"
            className="mh-folder-tree-scroll"
          >
            {showInbox && (
              <button
                ref={(el) => {
                  if (el) optionRefs.current.set(INBOX_OPTION_ID, el);
                  else optionRefs.current.delete(INBOX_OPTION_ID);
                }}
                type="button"
                role="option"
                aria-selected={isInboxSelected}
                className={`mh-folder-tree-inbox ${isInboxActive ? "is-active" : ""} ${
                  isInboxSelected ? "is-selected" : ""
                }`}
                onMouseEnter={() => setActiveOption(INBOX_OPTION_ID, false)}
                onClick={() => selectOption("")}
              >
                <span className="mh-folder-tree-label">
                  <Inbox size={13} className="mh-folder-tree-icon" />
                  <span className="mh-truncate">{emptyLabel}</span>
                </span>
                {isInboxSelected && <Check size={12} className="mh-folder-tree-check" />}
              </button>
            )}

            {showInbox && filteredTree.length > 0 && <div className="mh-folder-tree-divider" />}

            {filteredTree.length > 0 ? (
              renderTreeNodes(filteredTree)
            ) : !showInbox ? (
              <div className="mh-folder-tree-empty">未找到匹配的文件夹</div>
            ) : folders.length === 0 ? (
              <div className="mh-folder-tree-empty">暂无自定义文件夹</div>
            ) : null}
          </div>
        </div>
      )}
    </div>
  );
}
