import {
  useEffect,
  useLayoutEffect,
  useMemo,
  useRef,
  useState,
  type ReactNode,
} from "react";
import { createPortal } from "react-dom";
import { Check, ChevronRight } from "lucide-react";
import {
  computeMenuPosition,
  computeSubmenuPosition,
  type ContextMenuAnchor,
  type RectBox,
} from "../lib/contextMenu";

export interface ContextMenuSeparator {
  type: "separator";
  id: string;
}

export interface ContextMenuHeader {
  type: "header";
  id: string;
  label: string;
}

export interface ContextMenuItem {
  type?: "item";
  id: string;
  label: string;
  icon?: ReactNode;
  danger?: boolean;
  disabled?: boolean;
  active?: boolean;
  hint?: string;
  onSelect?: () => void;
  children?: ContextMenuEntry[];
}

export type ContextMenuEntry =
  | ContextMenuItem
  | ContextMenuSeparator
  | ContextMenuHeader;

interface OpenSubmenuState {
  id: string;
  triggerRect: RectBox;
}

const FALLBACK_MENU_WIDTH = 212;
const FALLBACK_SUBMENU_WIDTH = 224;

function isActionableItem(entry: ContextMenuEntry): entry is ContextMenuItem {
  return entry.type !== "separator" && entry.type !== "header";
}

function getEnabledItems(entries: ContextMenuEntry[]): ContextMenuItem[] {
  return entries.filter((entry): entry is ContextMenuItem => isActionableItem(entry) && !entry.disabled);
}

function estimateMenuHeight(entries: ContextMenuEntry[]): number {
  let h = 10;
  for (const entry of entries) {
    if (entry.type === "separator") h += 9;
    else if (entry.type === "header") h += 24;
    else h += 32;
  }
  return Math.min(360, h);
}

function ContextMenuSurface({
  anchor,
  entries,
  onClose,
  ariaLabel,
}: {
  anchor: ContextMenuAnchor;
  entries: ContextMenuEntry[];
  onClose: () => void;
  ariaLabel: string;
}) {
  const menuRef = useRef<HTMLDivElement>(null);
  const submenuRef = useRef<HTMLDivElement>(null);
  const rootItemRefs = useRef<Map<string, HTMLButtonElement>>(new Map());
  const submenuItemRefs = useRef<Map<string, HTMLButtonElement>>(new Map());

  const [focusedId, setFocusedId] = useState<string | null>(null);
  const [openSubmenu, setOpenSubmenu] = useState<OpenSubmenuState | null>(null);
  const [submenuFocusedId, setSubmenuFocusedId] = useState<string | null>(null);

  const enabledRootItems = useMemo(() => getEnabledItems(entries), [entries]);
  const openSubmenuEntry = useMemo(() => {
    if (!openSubmenu) return undefined;
    return entries.find(
      (entry): entry is ContextMenuItem =>
        isActionableItem(entry) &&
        entry.id === openSubmenu.id &&
        Boolean(entry.children && entry.children.length > 0),
    );
  }, [entries, openSubmenu]);

  const enabledSubmenuItems = useMemo(
    () => (openSubmenuEntry?.children ? getEnabledItems(openSubmenuEntry.children) : []),
    [openSubmenuEntry],
  );

  const initialPos = useMemo(
    () =>
      computeMenuPosition(
        anchor,
        { width: FALLBACK_MENU_WIDTH, height: estimateMenuHeight(entries) },
        {
          width: typeof window !== "undefined" ? window.innerWidth : 1280,
          height: typeof window !== "undefined" ? window.innerHeight : 800,
        },
      ),
    [anchor, entries],
  );

  const initialSubmenuPos = useMemo(() => {
    if (!openSubmenu || !openSubmenuEntry?.children) return null;
    return computeSubmenuPosition(
      openSubmenu.triggerRect,
      {
        width: FALLBACK_SUBMENU_WIDTH,
        height: estimateMenuHeight(openSubmenuEntry.children),
      },
      {
        width: typeof window !== "undefined" ? window.innerWidth : 1280,
        height: typeof window !== "undefined" ? window.innerHeight : 800,
      },
    );
  }, [openSubmenu, openSubmenuEntry]);

  useLayoutEffect(() => {
    const el = menuRef.current;
    if (!el) return;
    const rect = el.getBoundingClientRect();
    const width = rect.width || el.offsetWidth || FALLBACK_MENU_WIDTH;
    const height = rect.height || el.offsetHeight || estimateMenuHeight(entries);
    const next = computeMenuPosition(
      anchor,
      { width, height },
      { width: window.innerWidth, height: window.innerHeight },
    );
    el.style.left = `${next.left}px`;
    el.style.top = `${next.top}px`;
  }, [anchor, entries]);

  useLayoutEffect(() => {
    if (!openSubmenu || !openSubmenuEntry?.children) return;
    const el = submenuRef.current;
    if (!el) return;
    const rect = el.getBoundingClientRect();
    const width = rect.width || el.offsetWidth || FALLBACK_SUBMENU_WIDTH;
    const height =
      rect.height || el.offsetHeight || estimateMenuHeight(openSubmenuEntry.children);
    const next = computeSubmenuPosition(
      openSubmenu.triggerRect,
      { width, height },
      { width: window.innerWidth, height: window.innerHeight },
    );
    el.style.left = `${next.left}px`;
    el.style.top = `${next.top}px`;
  }, [openSubmenu, openSubmenuEntry]);

  useEffect(() => {
    menuRef.current?.focus({ preventScroll: true });
  }, []);

  useEffect(() => {
    if (submenuFocusedId) {
      submenuItemRefs.current.get(submenuFocusedId)?.focus({ preventScroll: true });
    }
  }, [submenuFocusedId, openSubmenu]);

  useEffect(() => {
    const isInsideMenu = (target: Node | null): boolean => {
      if (!target) return false;
      if (menuRef.current?.contains(target)) return true;
      if (submenuRef.current?.contains(target)) return true;
      return false;
    };

    const isMatchingTrigger = (target: Node | null): boolean => {
      if (!anchor.triggerId || !(target instanceof Element)) return false;
      const triggerEl = target.closest("[data-context-menu-trigger]");
      return triggerEl?.getAttribute("data-context-menu-trigger") === anchor.triggerId;
    };

    const handleMouseDown = (e: MouseEvent) => {
      const target = e.target as Node | null;
      if (isInsideMenu(target) || isMatchingTrigger(target)) return;
      onClose();
    };

    const handleContextMenu = (e: MouseEvent) => {
      const target = e.target as Node | null;
      if (isInsideMenu(target)) return;
      onClose();
    };

    const handleScroll = (e: Event) => {
      const target = e.target as Node | null;
      if (isInsideMenu(target)) return;
      onClose();
    };

    const handleWindowClose = () => onClose();

    document.addEventListener("mousedown", handleMouseDown, true);
    document.addEventListener("contextmenu", handleContextMenu, true);
    window.addEventListener("scroll", handleScroll, true);
    window.addEventListener("resize", handleWindowClose);
    window.addEventListener("blur", handleWindowClose);

    return () => {
      document.removeEventListener("mousedown", handleMouseDown, true);
      document.removeEventListener("contextmenu", handleContextMenu, true);
      window.removeEventListener("scroll", handleScroll, true);
      window.removeEventListener("resize", handleWindowClose);
      window.removeEventListener("blur", handleWindowClose);
    };
  }, [anchor.triggerId, onClose]);

  useEffect(() => {
    const focusRootItem = (item: ContextMenuItem | undefined) => {
      if (!item) return;
      setFocusedId(item.id);
      setSubmenuFocusedId(null);
      rootItemRefs.current.get(item.id)?.focus({ preventScroll: true });
    };

    const openSubmenuForItem = (item: ContextMenuItem, focusFirstChild: boolean) => {
      const btn = rootItemRefs.current.get(item.id);
      const rect = btn?.getBoundingClientRect() ?? {
        left: anchor.x,
        right: anchor.x + FALLBACK_MENU_WIDTH,
        top: anchor.y,
        bottom: anchor.y + 32,
      };
      setOpenSubmenu({
        id: item.id,
        triggerRect: {
          left: rect.left,
          right: rect.right,
          top: rect.top,
          bottom: rect.bottom,
        },
      });
      if (focusFirstChild && item.children) {
        const firstChild = getEnabledItems(item.children)[0];
        setSubmenuFocusedId(firstChild?.id ?? null);
      }
    };

    const handleKeyDown = (e: KeyboardEvent) => {
      if (e.key === "Escape") {
        e.preventDefault();
        e.stopPropagation();
        onClose();
        return;
      }

      if (e.key === "Tab") {
        onClose();
        return;
      }

      const inSubmenu = Boolean(openSubmenuEntry && submenuFocusedId);

      if (inSubmenu && openSubmenuEntry) {
        if (enabledSubmenuItems.length === 0) return;
        const currentIdx = enabledSubmenuItems.findIndex((item) => item.id === submenuFocusedId);

        if (e.key === "ArrowDown") {
          e.preventDefault();
          const next = enabledSubmenuItems[(currentIdx + 1) % enabledSubmenuItems.length];
          setSubmenuFocusedId(next.id);
          return;
        }
        if (e.key === "ArrowUp") {
          e.preventDefault();
          const prev =
            enabledSubmenuItems[
              (currentIdx - 1 + enabledSubmenuItems.length) % enabledSubmenuItems.length
            ];
          setSubmenuFocusedId(prev.id);
          return;
        }
        if (e.key === "Home") {
          e.preventDefault();
          setSubmenuFocusedId(enabledSubmenuItems[0].id);
          return;
        }
        if (e.key === "End") {
          e.preventDefault();
          setSubmenuFocusedId(enabledSubmenuItems[enabledSubmenuItems.length - 1].id);
          return;
        }
        if (e.key === "ArrowLeft") {
          e.preventDefault();
          setOpenSubmenu(null);
          setSubmenuFocusedId(null);
          focusRootItem(openSubmenuEntry);
          return;
        }
        if (e.key === "Enter" || e.key === " ") {
          e.preventDefault();
          const current = enabledSubmenuItems[currentIdx];
          if (current) {
            current.onSelect?.();
            onClose();
          }
          return;
        }
        return;
      }

      if (enabledRootItems.length === 0) return;
      const currentIdx = focusedId
        ? enabledRootItems.findIndex((item) => item.id === focusedId)
        : -1;

      if (e.key === "ArrowDown") {
        e.preventDefault();
        const nextIdx = currentIdx < 0 ? 0 : (currentIdx + 1) % enabledRootItems.length;
        setOpenSubmenu(null);
        focusRootItem(enabledRootItems[nextIdx]);
        return;
      }

      if (e.key === "ArrowUp") {
        e.preventDefault();
        const prevIdx =
          currentIdx < 0
            ? enabledRootItems.length - 1
            : (currentIdx - 1 + enabledRootItems.length) % enabledRootItems.length;
        setOpenSubmenu(null);
        focusRootItem(enabledRootItems[prevIdx]);
        return;
      }

      if (e.key === "Home") {
        e.preventDefault();
        setOpenSubmenu(null);
        focusRootItem(enabledRootItems[0]);
        return;
      }

      if (e.key === "End") {
        e.preventDefault();
        setOpenSubmenu(null);
        focusRootItem(enabledRootItems[enabledRootItems.length - 1]);
        return;
      }

      if (e.key === "ArrowRight") {
        const current = currentIdx >= 0 ? enabledRootItems[currentIdx] : undefined;
        if (current?.children && current.children.length > 0) {
          e.preventDefault();
          openSubmenuForItem(current, true);
        }
        return;
      }

      if (e.key === "Enter" || e.key === " ") {
        const current = currentIdx >= 0 ? enabledRootItems[currentIdx] : undefined;
        if (!current) return;
        e.preventDefault();
        if (current.children && current.children.length > 0) {
          openSubmenuForItem(current, true);
        } else {
          current.onSelect?.();
          onClose();
        }
      }
    };

    document.addEventListener("keydown", handleKeyDown, true);
    return () => document.removeEventListener("keydown", handleKeyDown, true);
  }, [anchor.x, anchor.y, enabledRootItems, enabledSubmenuItems, focusedId, onClose, openSubmenuEntry, submenuFocusedId]);

  const openSubmenuFromElement = (entry: ContextMenuItem, el: HTMLElement) => {
    const rect = el.getBoundingClientRect();
    setOpenSubmenu({
      id: entry.id,
      triggerRect: {
        left: rect.left,
        right: rect.right,
        top: rect.top,
        bottom: rect.bottom,
      },
    });
  };

  return (
    <>
      <div
        ref={menuRef}
        role="menu"
        aria-label={ariaLabel}
        tabIndex={-1}
        data-context-menu-root="true"
        onContextMenu={(e) => e.preventDefault()}
        style={{ left: `${initialPos.left}px`, top: `${initialPos.top}px` }}
        className="fixed z-50 min-w-[200px] max-w-[268px] rounded-xl border border-zinc-200/90 bg-white/95 p-1 shadow-lg ring-1 ring-zinc-950/5 backdrop-blur-xs outline-none dark:border-zinc-800 dark:bg-zinc-900/95 dark:ring-white/5"
      >
        {entries.map((entry) => {
          if (entry.type === "separator") {
            return (
              <div
                key={entry.id}
                role="separator"
                className="my-1 h-px bg-zinc-100 dark:bg-zinc-800"
              />
            );
          }

          if (entry.type === "header") {
            return (
              <div
                key={entry.id}
                role="presentation"
                className="px-2.5 py-1 text-[10px] font-medium text-zinc-400 dark:text-zinc-500"
              >
                {entry.label}
              </div>
            );
          }

          const hasSubmenu = Boolean(entry.children && entry.children.length > 0);
          const isSubmenuOpen = hasSubmenu && openSubmenu?.id === entry.id;
          const isFocused = focusedId === entry.id;

          return (
            <button
              key={entry.id}
              ref={(node) => {
                if (node) rootItemRefs.current.set(entry.id, node);
                else rootItemRefs.current.delete(entry.id);
              }}
              type="button"
              role="menuitem"
              disabled={entry.disabled}
              aria-disabled={entry.disabled || undefined}
              aria-haspopup={hasSubmenu ? "menu" : undefined}
              aria-expanded={hasSubmenu ? isSubmenuOpen : undefined}
              onMouseEnter={(e) => {
                if (entry.disabled) return;
                setFocusedId(entry.id);
                setSubmenuFocusedId(null);
                if (hasSubmenu) {
                  openSubmenuFromElement(entry, e.currentTarget);
                } else {
                  setOpenSubmenu(null);
                }
              }}
              onFocus={() => {
                if (!entry.disabled) {
                  setFocusedId(entry.id);
                }
              }}
              onClick={(e) => {
                e.stopPropagation();
                if (entry.disabled) return;
                if (hasSubmenu) {
                  openSubmenuFromElement(entry, e.currentTarget);
                  return;
                }
                entry.onSelect?.();
                onClose();
              }}
              className={`flex w-full items-center justify-between gap-2 rounded-lg px-2.5 py-1.5 text-left text-xs outline-none transition ${
                entry.disabled
                  ? "cursor-not-allowed opacity-45"
                  : entry.danger
                    ? `${isFocused ? "bg-red-50 dark:bg-red-950/50" : ""} text-red-600 hover:bg-red-50 focus:bg-red-50 dark:text-red-400 dark:hover:bg-red-950/50 dark:focus:bg-red-950/50`
                    : `${isFocused || isSubmenuOpen ? "bg-zinc-100 dark:bg-zinc-800" : ""} text-zinc-700 hover:bg-zinc-100 focus:bg-zinc-100 dark:text-zinc-200 dark:hover:bg-zinc-800 dark:focus:bg-zinc-800`
              }`}
            >
              <span className="flex min-w-0 items-center gap-2">
                {entry.icon && (
                  <span
                    className={`flex h-3.5 w-3.5 shrink-0 items-center justify-center ${
                      entry.danger
                        ? "text-red-500 dark:text-red-400"
                        : "text-zinc-400 dark:text-zinc-500"
                    }`}
                  >
                    {entry.icon}
                  </span>
                )}
                <span className="truncate">{entry.label}</span>
              </span>
              <span className="flex shrink-0 items-center gap-1">
                {entry.hint && (
                  <span className="font-mono text-[10px] text-zinc-400">{entry.hint}</span>
                )}
                {entry.active && <Check className="h-3.5 w-3.5 text-zinc-700 dark:text-zinc-200" />}
                {hasSubmenu && <ChevronRight className="h-3.5 w-3.5 text-zinc-400" />}
              </span>
            </button>
          );
        })}
      </div>

      {openSubmenuEntry?.children && initialSubmenuPos && (
        <div
          ref={submenuRef}
          role="menu"
          aria-label={openSubmenuEntry.label}
          tabIndex={-1}
          data-context-menu-submenu="true"
          onContextMenu={(e) => e.preventDefault()}
          style={{
            left: `${initialSubmenuPos.left}px`,
            top: `${initialSubmenuPos.top}px`,
          }}
          className="fixed z-50 max-h-72 min-w-[200px] max-w-[280px] overflow-y-auto rounded-xl border border-zinc-200/90 bg-white/95 p-1 shadow-lg ring-1 ring-zinc-950/5 backdrop-blur-xs outline-none dark:border-zinc-800 dark:bg-zinc-900/95 dark:ring-white/5"
        >
          {openSubmenuEntry.children.map((child) => {
            if (child.type === "separator") {
              return (
                <div
                  key={child.id}
                  role="separator"
                  className="my-1 h-px bg-zinc-100 dark:bg-zinc-800"
                />
              );
            }

            if (child.type === "header") {
              return (
                <div
                  key={child.id}
                  role="presentation"
                  className="px-2.5 py-1 text-[10px] font-medium text-zinc-400 dark:text-zinc-500"
                >
                  {child.label}
                </div>
              );
            }

            const isFocused = submenuFocusedId === child.id;

            return (
              <button
                key={child.id}
                ref={(node) => {
                  if (node) submenuItemRefs.current.set(child.id, node);
                  else submenuItemRefs.current.delete(child.id);
                }}
                type="button"
                role="menuitem"
                disabled={child.disabled}
                aria-disabled={child.disabled || undefined}
                onMouseEnter={() => {
                  if (!child.disabled) setSubmenuFocusedId(child.id);
                }}
                onFocus={() => {
                  if (!child.disabled) setSubmenuFocusedId(child.id);
                }}
                onClick={(e) => {
                  e.stopPropagation();
                  if (child.disabled) return;
                  child.onSelect?.();
                  onClose();
                }}
                className={`flex w-full items-center justify-between gap-2 rounded-lg px-2.5 py-1.5 text-left text-xs outline-none transition ${
                  child.disabled
                    ? "cursor-not-allowed opacity-45"
                    : child.danger
                      ? `${isFocused ? "bg-red-50 dark:bg-red-950/50" : ""} text-red-600 hover:bg-red-50 focus:bg-red-50 dark:text-red-400 dark:hover:bg-red-950/50 dark:focus:bg-red-950/50`
                      : `${isFocused ? "bg-zinc-100 dark:bg-zinc-800" : ""} text-zinc-700 hover:bg-zinc-100 focus:bg-zinc-100 dark:text-zinc-200 dark:hover:bg-zinc-800 dark:focus:bg-zinc-800`
                }`}
              >
                <span className="flex min-w-0 items-center gap-2">
                  {child.icon && (
                    <span className="flex h-3.5 w-3.5 shrink-0 items-center justify-center text-zinc-400 dark:text-zinc-500">
                      {child.icon}
                    </span>
                  )}
                  <span className="truncate">{child.label}</span>
                </span>
                {child.active && (
                  <Check className="h-3.5 w-3.5 shrink-0 text-zinc-700 dark:text-zinc-200" />
                )}
              </button>
            );
          })}
        </div>
      )}
    </>
  );
}

export function ContextMenu({
  anchor,
  entries,
  onClose,
  ariaLabel = "上下文菜单",
}: {
  anchor: ContextMenuAnchor | null;
  entries: ContextMenuEntry[];
  onClose: () => void;
  ariaLabel?: string;
}) {
  if (!anchor || entries.length === 0 || typeof document === "undefined") {
    return null;
  }

  return createPortal(
    <ContextMenuSurface
      key={`${anchor.x}:${anchor.y}:${anchor.triggerId ?? ""}`}
      anchor={anchor}
      entries={entries}
      onClose={onClose}
      ariaLabel={ariaLabel}
    />,
    document.body,
  );
}
