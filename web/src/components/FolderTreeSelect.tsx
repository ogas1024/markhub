import { useCallback, useEffect, useId, useLayoutEffect, useMemo, useRef, useState } from "react";
import { createPortal } from "react-dom";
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
  collectVisibleFolderOptions,
  filterFolderTree,
  findFolderNodeMeta,
  matchesRootOptionQuery,
  stepVisibleFolderOption,
  type FilteredFolderTreeNode,
  type FolderTreeOption,
} from "../lib/folderTree";
import type { FolderTreeNodeDTO } from "../lib/types";

const ROOT_OPTION_ID = "__root__";
const POPOVER_MAX_HEIGHT = 320;
const POPOVER_VIEWPORT_MARGIN = 8;

export interface FolderTreeSelectProps {
  /** Hierarchical folder tree to render */
  folderTree: FolderTreeNodeDTO[];
  /** Currently selected folder ID, or "" for root/Inbox/unset */
  value: string;
  /** Called with the selected folder ID (or "" when root/special option is selected) */
  onChange: (folderId: string) => void;
  /** Optional HTML id for the trigger button (connects with <label htmlFor=...>) */
  id?: string;
  /** Accessible label when not paired with a <label htmlFor> */
  ariaLabel?: string;
  /**
   * Optional root/special option rendered at the top of the dropdown with value="".
   * Omit when a concrete folder must be selected (e.g. merge target or SmartList folder rule).
   */
  rootOptionLabel?: string;
  /** Visual icon for the root option when rootOptionLabel is provided */
  rootOptionIcon?: "inbox" | "folder";
  /** Placeholder shown when value is "" and no rootOptionLabel is set */
  placeholder?: string;
  /** Folder IDs (and their subtrees) excluded from the tree */
  excludeIds?: ReadonlySet<string> | string[];
  /** Label shown when value is non-empty but missing from folderTree (e.g. deleted folder) */
  missingLabel?: string;
  /** Visual invalid/warning ring on trigger (e.g. missing folder reference) */
  invalid?: boolean;
  /** Disabled state */
  disabled?: boolean;
  /** Compact height/padding for inline rule editors */
  compact?: boolean;
  /** Extra classes on wrapper */
  className?: string;
  /** Extra classes on trigger button */
  triggerClassName?: string;
}

interface PopoverStyle {
  top?: number;
  bottom?: number;
  left: number;
  width: number;
  maxHeight: number;
}

export function FolderTreeSelect({
  folderTree,
  value,
  onChange,
  id,
  ariaLabel,
  rootOptionLabel,
  rootOptionIcon = "inbox",
  placeholder = "请选择文件夹…",
  excludeIds,
  missingLabel,
  invalid = false,
  disabled = false,
  compact = false,
  className = "",
  triggerClassName = "",
}: FolderTreeSelectProps) {
  const listboxId = useId();
  const [open, setOpen] = useState(false);
  const [query, setQuery] = useState("");
  const [collapsed, setCollapsed] = useState<Record<string, boolean>>({});
  const [activeState, setActiveState] = useState<{
    key: string;
    id: string | null;
    fromKeyboard: boolean;
    seq: number;
  }>({ key: "", id: null, fromKeyboard: false, seq: 0 });
  const [popoverStyle, setPopoverStyle] = useState<PopoverStyle | null>(null);

  const triggerRef = useRef<HTMLButtonElement>(null);
  const popoverRef = useRef<HTMLDivElement>(null);
  const inputRef = useRef<HTMLInputElement>(null);
  const optionRefs = useRef<Map<string, HTMLButtonElement>>(new Map());

  const excludeSet = useMemo<ReadonlySet<string> | undefined>(() => {
    if (!excludeIds) return undefined;
    if (excludeIds instanceof Set) return excludeIds;
    return new Set(excludeIds);
  }, [excludeIds]);

  const selectedMeta = useMemo(
    () => findFolderNodeMeta(folderTree, value),
    [folderTree, value],
  );

  const normalizedQuery = query.trim().toLowerCase();
  const isSearching = normalizedQuery.length > 0;

  const showRootOption = Boolean(
    rootOptionLabel && matchesRootOptionQuery(rootOptionLabel, normalizedQuery),
  );

  const filteredTree = useMemo(
    () => filterFolderTree(folderTree, normalizedQuery, { excludeIds: excludeSet }),
    [folderTree, normalizedQuery, excludeSet],
  );

  const visibleOptions = useMemo(() => {
    const out: FolderTreeOption[] = [];
    if (showRootOption && rootOptionLabel) {
      out.push({
        id: ROOT_OPTION_ID,
        folderId: null,
        label: rootOptionLabel,
        matchesSelf: isSearching,
      });
    }
    collectVisibleFolderOptions(filteredTree, collapsed, isSearching, out);
    return out;
  }, [showRootOption, rootOptionLabel, isSearching, filteredTree, collapsed]);

  const defaultActiveId = useMemo(() => {
    if (visibleOptions.length === 0) return null;
    if (isSearching) {
      const firstMatch = visibleOptions.find((opt) => opt.matchesSelf);
      return firstMatch ? firstMatch.id : visibleOptions[0].id;
    }
    if (!value) {
      return visibleOptions.some((opt) => opt.id === ROOT_OPTION_ID)
        ? ROOT_OPTION_ID
        : visibleOptions[0].id;
    }
    if (visibleOptions.some((opt) => opt.id === value)) {
      return value;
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

  const isOpen = open && !disabled;

  const updatePosition = useCallback(() => {
    const trigger = triggerRef.current;
    if (!trigger) return;
    const rect = trigger.getBoundingClientRect();
    const vw = window.innerWidth || 1024;
    const vh = window.innerHeight || 768;
    const maxWidth = Math.max(200, vw - POPOVER_VIEWPORT_MARGIN * 2);
    const width = Math.min(Math.max(rect.width, 240), maxWidth);
    const left = Math.min(
      Math.max(POPOVER_VIEWPORT_MARGIN, rect.left),
      Math.max(POPOVER_VIEWPORT_MARGIN, vw - width - POPOVER_VIEWPORT_MARGIN),
    );
    const spaceBelow = vh - rect.bottom - POPOVER_VIEWPORT_MARGIN;
    const spaceAbove = rect.top - POPOVER_VIEWPORT_MARGIN;
    const openUpward = spaceBelow < 220 && spaceAbove > spaceBelow;

    if (openUpward) {
      setPopoverStyle({
        bottom: Math.max(POPOVER_VIEWPORT_MARGIN, vh - rect.top + 4),
        left,
        width,
        maxHeight: Math.min(POPOVER_MAX_HEIGHT, Math.max(140, spaceAbove - 4)),
      });
    } else {
      setPopoverStyle({
        top: Math.max(POPOVER_VIEWPORT_MARGIN, rect.bottom + 4),
        left,
        width,
        maxHeight: Math.min(POPOVER_MAX_HEIGHT, Math.max(140, spaceBelow - 4)),
      });
    }
  }, []);

  const openPopover = useCallback(() => {
    if (disabled) return;
    setQuery("");
    // Auto-expand ancestor chain of the currently selected folder on open.
    if (selectedMeta && selectedMeta.ancestorIds.length > 0) {
      setCollapsed((prev) => {
        let changed = false;
        const next = { ...prev };
        for (const ancestorId of selectedMeta.ancestorIds) {
          if (next[ancestorId]) {
            next[ancestorId] = false;
            changed = true;
          }
        }
        return changed ? next : prev;
      });
    }
    setActiveState((prev) => ({
      key: "",
      id: null,
      fromKeyboard: false,
      seq: prev.seq + 1,
    }));
    setOpen(true);
  }, [disabled, selectedMeta]);

  const closePopover = useCallback((restoreFocus = false) => {
    setOpen(false);
    setQuery("");
    if (restoreFocus) {
      triggerRef.current?.focus();
    }
  }, []);

  useLayoutEffect(() => {
    if (!isOpen) return;
    updatePosition();
  }, [isOpen, updatePosition]);

  useEffect(() => {
    if (!isOpen) return;
    inputRef.current?.focus({ preventScroll: true });
  }, [isOpen]);

  useEffect(() => {
    if (!isOpen) return;

    const handlePointerDown = (e: MouseEvent | TouchEvent) => {
      const target = e.target as Node | null;
      if (!target) return;
      if (triggerRef.current?.contains(target)) return;
      if (popoverRef.current?.contains(target)) return;
      closePopover(false);
    };

    const handleEscape = (e: KeyboardEvent) => {
      if (e.key === "Escape") {
        e.preventDefault();
        e.stopPropagation();
        closePopover(true);
      }
    };

    const handleScroll = (e: Event) => {
      const target = e.target as Node | null;
      if (target && popoverRef.current?.contains(target)) return;
      updatePosition();
    };

    document.addEventListener("mousedown", handlePointerDown);
    document.addEventListener("touchstart", handlePointerDown);
    window.addEventListener("keydown", handleEscape, true);
    window.addEventListener("resize", updatePosition);
    window.addEventListener("scroll", handleScroll, true);

    return () => {
      document.removeEventListener("mousedown", handlePointerDown);
      document.removeEventListener("touchstart", handlePointerDown);
      window.removeEventListener("keydown", handleEscape, true);
      window.removeEventListener("resize", updatePosition);
      window.removeEventListener("scroll", handleScroll, true);
    };
  }, [isOpen, closePopover, updatePosition]);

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

  const toggleCollapse = (folderId: string) => {
    setCollapsed((prev) => ({ ...prev, [folderId]: !prev[folderId] }));
  };

  const commitOption = (option: FolderTreeOption) => {
    onChange(option.folderId ?? "");
    closePopover(true);
  };

  const handleTriggerKeyDown = (e: React.KeyboardEvent<HTMLButtonElement>) => {
    if (disabled) return;
    if (e.key === "ArrowDown" || e.key === "ArrowUp" || e.key === "Enter" || e.key === " ") {
      e.preventDefault();
      if (!isOpen) {
        openPopover();
      }
    } else if (e.key === "Escape" && isOpen) {
      e.preventDefault();
      e.stopPropagation();
      closePopover(true);
    }
  };

  const handleInputKeyDown = (e: React.KeyboardEvent<HTMLInputElement>) => {
    if (e.nativeEvent.isComposing) return;

    if (e.key === "ArrowDown") {
      const next = stepVisibleFolderOption(visibleOptions, activeId, 1);
      if (!next) return;
      e.preventDefault();
      setActiveOption(next.id, true);
      return;
    }

    if (e.key === "ArrowUp") {
      const prev = stepVisibleFolderOption(visibleOptions, activeId, -1);
      if (!prev) return;
      e.preventDefault();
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
      return;
    }

    if (e.key === "Escape") {
      e.preventDefault();
      e.stopPropagation();
      closePopover(true);
    }
  };

  const renderTreeNodes = (nodes: FilteredFolderTreeNode[]) => (
    <ul className="space-y-0.5">
      {nodes.map((entry) => {
        const { node, path, isPrivate, children } = entry;
        const hasChildren = children.length > 0;
        const isCollapsed = !isSearching && Boolean(collapsed[node.id]);
        const isSelected = value === node.id;
        const isActive = activeId === node.id;

        return (
          <li key={node.id}>
            <div
              data-tree-select-folder-id={node.id}
              className={`group flex h-7.5 items-center gap-1 rounded-md pr-2 pl-1 text-xs transition ${
                isActive
                  ? "bg-zinc-100 ring-1 ring-inset ring-zinc-300/80 dark:bg-zinc-800/90 dark:ring-zinc-700/80"
                  : isSelected
                    ? "bg-zinc-100/70 dark:bg-zinc-800/50"
                    : "hover:bg-zinc-100/80 dark:hover:bg-zinc-800/70"
              }`}
            >
              {hasChildren ? (
                <button
                  type="button"
                  data-tree-select-toggle={node.id}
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
                aria-selected={isSelected}
                data-active={isActive ? "true" : undefined}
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
                      isSelected || isActive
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

                {isSelected && (
                  <Check className="h-3.5 w-3.5 shrink-0 text-zinc-700 dark:text-zinc-200" />
                )}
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

  // Trigger display label & icon
  const triggerLabel = selectedMeta
    ? selectedMeta.path
    : value && missingLabel
      ? missingLabel
      : !value && rootOptionLabel
        ? rootOptionLabel
        : placeholder;
  const isPlaceholder = !selectedMeta && !(value && missingLabel) && !(!value && rootOptionLabel);
  const showInboxTriggerIcon = !selectedMeta && !value && Boolean(rootOptionLabel) && rootOptionIcon === "inbox";

  const isRootSelected = value === "";
  const isRootActive = activeId === ROOT_OPTION_ID;

  const popoverNode = isOpen
    ? createPortal(
        <div
          ref={popoverRef}
          style={
            popoverStyle
              ? {
                  position: "fixed",
                  top: popoverStyle.top,
                  bottom: popoverStyle.bottom,
                  left: popoverStyle.left,
                  width: popoverStyle.width,
                }
              : {
                  position: "fixed",
                  top: POPOVER_VIEWPORT_MARGIN,
                  left: POPOVER_VIEWPORT_MARGIN,
                  width: 260,
                }
          }
          onClick={(e) => e.stopPropagation()}
          onMouseDown={(e) => e.stopPropagation()}
          className="z-[70] overflow-hidden rounded-xl border border-zinc-200 bg-white shadow-xl dark:border-zinc-800 dark:bg-zinc-900"
        >
          <div className="flex items-center gap-2 border-b border-zinc-200/80 px-2.5 py-2 dark:border-zinc-800">
            <Search className="h-3.5 w-3.5 shrink-0 text-zinc-400" />
            <input
              ref={inputRef}
              type="text"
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
              placeholder="搜索文件夹…"
              className="min-w-0 flex-1 bg-transparent text-xs text-zinc-900 outline-none placeholder:text-zinc-400 dark:text-zinc-100 dark:placeholder:text-zinc-500"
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
                <X className="h-3 w-3" />
              </button>
            )}
          </div>

          <div
            id={listboxId}
            role="listbox"
            aria-label={ariaLabel || "文件夹列表"}
            style={{ maxHeight: Math.max(120, (popoverStyle?.maxHeight ?? POPOVER_MAX_HEIGHT) - 42) }}
            className="overflow-y-auto p-1.5"
          >
            {showRootOption && rootOptionLabel && (
              <>
                <button
                  ref={(el) => {
                    if (el) optionRefs.current.set(ROOT_OPTION_ID, el);
                    else optionRefs.current.delete(ROOT_OPTION_ID);
                  }}
                  type="button"
                  role="option"
                  aria-selected={isRootSelected}
                  data-active={isRootActive ? "true" : undefined}
                  onMouseEnter={() => setActiveOption(ROOT_OPTION_ID, false)}
                  onClick={() =>
                    commitOption({
                      id: ROOT_OPTION_ID,
                      folderId: null,
                      label: rootOptionLabel,
                      matchesSelf: isSearching,
                    })
                  }
                  className={`flex h-7.5 w-full items-center justify-between gap-2 rounded-md px-2 text-left text-xs outline-none transition ${
                    isRootActive
                      ? "bg-zinc-100 font-medium text-zinc-950 ring-1 ring-inset ring-zinc-300/80 dark:bg-zinc-800/90 dark:text-zinc-50 dark:ring-zinc-700/80"
                      : isRootSelected
                        ? "bg-zinc-100/70 font-medium text-zinc-950 dark:bg-zinc-800/50 dark:text-zinc-50"
                        : "text-zinc-700 hover:bg-zinc-100/80 dark:text-zinc-200 dark:hover:bg-zinc-800/70"
                  }`}
                >
                  <span className="flex min-w-0 items-center gap-1.5">
                    {rootOptionIcon === "inbox" ? (
                      <Inbox className="h-3.5 w-3.5 shrink-0 text-zinc-400" />
                    ) : (
                      <Folder className="h-3.5 w-3.5 shrink-0 text-zinc-400" />
                    )}
                    <span className="truncate">{rootOptionLabel}</span>
                  </span>
                  {isRootSelected && (
                    <Check className="h-3.5 w-3.5 shrink-0 text-zinc-700 dark:text-zinc-200" />
                  )}
                </button>
                {filteredTree.length > 0 && (
                  <div className="my-1 h-px bg-zinc-100 dark:bg-zinc-800" />
                )}
              </>
            )}

            {filteredTree.length > 0 ? (
              renderTreeNodes(filteredTree)
            ) : !showRootOption ? (
              <p className="px-2.5 py-6 text-center text-xs text-zinc-400">
                {isSearching ? "未找到匹配的文件夹" : "暂无可选文件夹"}
              </p>
            ) : folderTree.length === 0 ? (
              <p className="px-2.5 py-3 text-center text-[11px] text-zinc-400">
                暂无自定义文件夹
              </p>
            ) : null}
          </div>
        </div>,
        document.body,
      )
    : null;

  return (
    <div className={`relative ${className}`}>
      <button
        ref={triggerRef}
        id={id}
        type="button"
        role="combobox"
        aria-haspopup="listbox"
        aria-expanded={isOpen}
        aria-controls={isOpen ? listboxId : undefined}
        aria-label={ariaLabel}
        disabled={disabled}
        title={selectedMeta?.path || triggerLabel}
        onClick={() => {
          if (isOpen) closePopover(false);
          else openPopover();
        }}
        onKeyDown={handleTriggerKeyDown}
        className={`flex w-full items-center justify-between gap-2 border bg-white text-left text-xs outline-none transition focus:border-zinc-500 disabled:cursor-not-allowed disabled:opacity-60 dark:bg-zinc-950 ${
          compact ? "rounded-md px-2 py-1" : "rounded-lg px-3 py-1.5"
        } ${
          invalid
            ? "border-amber-400 text-amber-700 dark:border-amber-700 dark:text-amber-300"
            : "border-zinc-200 text-zinc-900 dark:border-zinc-800 dark:text-zinc-100"
        } ${triggerClassName}`}
      >
        <span className="flex min-w-0 items-center gap-1.5">
          {showInboxTriggerIcon ? (
            <Inbox className="h-3.5 w-3.5 shrink-0 text-zinc-400" />
          ) : (
            <Folder className="h-3.5 w-3.5 shrink-0 text-zinc-400" />
          )}
          <span
            className={`truncate ${
              isPlaceholder ? "text-zinc-400 dark:text-zinc-500" : ""
            }`}
          >
            {triggerLabel}
          </span>
          {selectedMeta?.isPrivate && (
            <span title="隐私文件夹">
              <Lock className="h-3 w-3 shrink-0 text-zinc-400" />
            </span>
          )}
        </span>
        <ChevronDown
          className={`h-3.5 w-3.5 shrink-0 text-zinc-400 transition-transform ${
            isOpen ? "rotate-180" : ""
          }`}
        />
      </button>

      {popoverNode}
    </div>
  );
}
