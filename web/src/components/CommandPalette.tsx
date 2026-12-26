import { useEffect, useRef, useState } from "react";
import { useQuery } from "@tanstack/react-query";
import {
  Compass,
  Download,
  GitPullRequest,
  History,
  Inbox,
  Plus,
  Search,
  Settings,
  Sparkles,
  Tag,
  X,
} from "lucide-react";
import { api } from "../api/client";
import { extractDomain, kindLabel } from "../lib/format";
import type { ItemDTO } from "../lib/types";
import { HighlightedMatches } from "./HighlightedSnippet";

interface CommandPaletteProps {
  open: boolean;
  onClose: () => void;
  onSelectItem: (item: ItemDTO) => void;
  onNavigate: (to: string) => void;
  onOpenQuickSave: () => void;
  onApplySearch: (q: string) => void;
  onSaveSearchAsSmartList: (q: string) => void;
}

export function CommandPalette(props: CommandPaletteProps) {
  if (!props.open) return null;
  return <CommandPaletteDialog {...props} />;
}

function CommandPaletteDialog({
  onClose,
  onSelectItem,
  onNavigate,
  onOpenQuickSave,
  onApplySearch,
  onSaveSearchAsSmartList,
}: CommandPaletteProps) {
  const [query, setQuery] = useState("");
  const [activeState, setActiveState] = useState<{
    key: string;
    index: number;
    fromKeyboard: boolean;
    seq: number;
  }>({ key: "actions", index: 0, fromKeyboard: false, seq: 0 });
  const optionRefs = useRef<Array<HTMLButtonElement | null>>([]);

  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if (e.key === "Escape") onClose();
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, [onClose]);

  const trimmed = query.trim();

  const searchQuery = useQuery({
    queryKey: ["cmdk-search", trimmed],
    enabled: trimmed.length > 0,
    queryFn: async () => {
      const { data, error } = await api.GET("/api/v1/items", {
        params: { query: { q: trimmed, limit: 12 } },
      });
      if (error || !data) throw error ?? new Error("search failed");
      return data;
    },
  });

  const items = searchQuery.data?.items ?? [];

  const quickActions = [
    {
      id: "save",
      label: "保存新链接",
      hint: "Quick Save",
      icon: Plus,
      run: () => {
        onClose();
        onOpenQuickSave();
      },
    },
    {
      id: "start",
      label: "轻量启动页",
      hint: "/start",
      icon: Compass,
      run: () => {
        onClose();
        onNavigate("/start");
      },
    },
    {
      id: "inbox",
      label: "前往主工作台",
      hint: "/",
      icon: Inbox,
      run: () => {
        onClose();
        onNavigate("/");
      },
    },
    {
      id: "plans",
      label: "待审变更计划",
      hint: "/plans",
      icon: GitPullRequest,
      run: () => {
        onClose();
        onNavigate("/plans");
      },
    },
    {
      id: "snapshots",
      label: "结构快照与回滚",
      hint: "/snapshots",
      icon: History,
      run: () => {
        onClose();
        onNavigate("/snapshots");
      },
    },
    {
      id: "imports",
      label: "平台导入与墓碑",
      hint: "/imports",
      icon: Download,
      run: () => {
        onClose();
        onNavigate("/imports");
      },
    },
    {
      id: "settings",
      label: "系统与安全设置",
      hint: "/settings",
      icon: Settings,
      run: () => {
        onClose();
        onNavigate("/settings");
      },
    },
  ];

  const listKey = trimmed ? `q:${trimmed}` : "actions";
  const optionCount = trimmed ? items.length : quickActions.length;
  const rawActiveIndex =
    activeState.key === listKey ? activeState.index : trimmed ? -1 : 0;
  const activeIndex =
    optionCount === 0
      ? -1
      : rawActiveIndex >= optionCount
        ? -1
        : rawActiveIndex;

  useEffect(() => {
    if (!activeState.fromKeyboard || activeState.key !== listKey) return;
    if (activeIndex < 0) return;
    const el = optionRefs.current[activeIndex];
    if (el && typeof el.scrollIntoView === "function") {
      el.scrollIntoView({ block: "nearest" });
    }
  }, [activeIndex, activeState.fromKeyboard, activeState.key, activeState.seq, listKey]);

  const setActiveIndex = (index: number, fromKeyboard: boolean) => {
    setActiveState((prev) => ({
      key: listKey,
      index,
      fromKeyboard,
      seq: prev.seq + 1,
    }));
  };

  const handleInputKeyDown = (e: React.KeyboardEvent<HTMLInputElement>) => {
    if (e.nativeEvent.isComposing) return;

    if (e.key === "ArrowDown") {
      if (optionCount === 0) return;
      e.preventDefault();
      const next = activeIndex < 0 ? 0 : (activeIndex + 1) % optionCount;
      setActiveIndex(next, true);
      return;
    }

    if (e.key === "ArrowUp") {
      if (optionCount === 0) return;
      e.preventDefault();
      const next =
        activeIndex < 0
          ? optionCount - 1
          : (activeIndex - 1 + optionCount) % optionCount;
      setActiveIndex(next, true);
      return;
    }

    if (e.key === "Enter") {
      e.preventDefault();
      if (trimmed) {
        if (activeIndex >= 0 && activeIndex < items.length) {
          onSelectItem(items[activeIndex]);
          onClose();
          return;
        }
        onApplySearch(trimmed);
        onClose();
        return;
      }

      if (activeIndex >= 0 && activeIndex < quickActions.length) {
        quickActions[activeIndex].run();
      }
    }
  };

  return (
    <div
      className="fixed inset-0 z-50 flex items-start justify-center bg-zinc-950/40 px-3 pt-[6vh] sm:px-4 sm:pt-[12vh] backdrop-blur-[1px]"
      onClick={onClose}
    >
      <div
        role="dialog"
        aria-modal="true"
        aria-label="全局命令面板"
        className="w-full max-w-2xl overflow-hidden rounded-xl border border-zinc-200 bg-white shadow-2xl dark:border-zinc-800 dark:bg-zinc-900"
        onClick={(e) => e.stopPropagation()}
      >
        <div className="flex items-center gap-2.5 border-b border-zinc-200 px-4 py-3 dark:border-zinc-800">
          <Search className="h-4 w-4 shrink-0 text-zinc-400" />
          <input
            type="text"
            autoFocus
            value={query}
            onChange={(e) => {
              const nextQuery = e.target.value;
              setQuery(nextQuery);
              const nextTrimmed = nextQuery.trim();
              setActiveState((prev) => ({
                key: nextTrimmed ? `q:${nextTrimmed}` : "actions",
                index: nextTrimmed ? -1 : 0,
                fromKeyboard: false,
                seq: prev.seq + 1,
              }));
            }}
            onKeyDown={handleInputKeyDown}
            placeholder="搜索标题、笔记、标签与别名、README 或 URL…"
            className="flex-1 bg-transparent text-sm text-zinc-900 outline-none placeholder:text-zinc-400 dark:text-zinc-100 dark:placeholder:text-zinc-500"
          />
          {query && (
            <button
              type="button"
              aria-label="清空输入"
              onClick={() => {
                setQuery("");
                setActiveState((prev) => ({
                  key: "actions",
                  index: 0,
                  fromKeyboard: false,
                  seq: prev.seq + 1,
                }));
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

        <div className="max-h-[60vh] overflow-y-auto p-2">
          {trimmed ? (
            <div>
              <div className="flex items-center justify-between gap-2 px-2.5 py-1.5 text-[11px] text-zinc-400">
                <span>
                  元数据检索结果（
                  <span className="font-mono tabular-nums">{searchQuery.data?.total ?? 0}</span>）
                </span>
                <div className="flex items-center gap-3">
                  <button
                    type="button"
                    onClick={() => {
                      onSaveSearchAsSmartList(trimmed);
                      onClose();
                    }}
                    className="inline-flex items-center gap-1 text-zinc-600 hover:text-zinc-950 hover:underline dark:text-zinc-300 dark:hover:text-zinc-100"
                  >
                    <Sparkles className="h-3 w-3" />
                    存为 SmartList
                  </button>
                  <button
                    type="button"
                    onClick={() => {
                      onApplySearch(trimmed);
                      onClose();
                    }}
                    className="text-zinc-600 hover:underline dark:text-zinc-300"
                  >
                    在主列表查看全部 ↵
                  </button>
                </div>
              </div>
              {searchQuery.isPending && (
                <p className="px-3 py-6 text-center text-xs text-zinc-400">检索中…</p>
              )}
              {!searchQuery.isPending && items.length === 0 && (
                <p className="px-3 py-6 text-center text-xs text-zinc-400">未找到匹配条目</p>
              )}
              <div role="listbox" aria-label="检索结果" className="space-y-1">
                {items.map((item, idx) => {
                  const isActive = activeIndex === idx;
                  return (
                    <button
                      key={item.id}
                      ref={(el) => {
                        optionRefs.current[idx] = el;
                      }}
                      type="button"
                      role="option"
                      aria-selected={isActive}
                      onMouseEnter={() => setActiveIndex(idx, false)}
                      onClick={() => {
                        onSelectItem(item);
                        onClose();
                      }}
                      className={`w-full rounded-lg px-3 py-2 text-left transition ${
                        isActive
                          ? "bg-zinc-100 ring-1 ring-inset ring-zinc-300/80 dark:bg-zinc-800/90 dark:ring-zinc-700/80"
                          : "hover:bg-zinc-100 dark:hover:bg-zinc-800/80"
                      }`}
                    >
                      <div className="flex items-center justify-between gap-2">
                        <span className="truncate text-xs font-medium text-zinc-900 dark:text-zinc-100">
                          {item.title}
                        </span>
                        <span className="shrink-0 font-mono text-[10px] text-zinc-400">
                          {kindLabel(item.kind)}
                        </span>
                      </div>
                      <div className="mt-0.5 flex items-center gap-2 text-[11px] text-zinc-400">
                        <span className="truncate">{extractDomain(item.url)}</span>
                        {item.folder_name && (
                          <span className="shrink-0 rounded bg-zinc-100 px-1.5 py-0 text-[10px] text-zinc-600 dark:bg-zinc-800 dark:text-zinc-300">
                            {item.folder_name}
                          </span>
                        )}
                      </div>
                      <HighlightedMatches matches={item.matches} maxItems={2} />
                    </button>
                  );
                })}
              </div>
            </div>
          ) : (
            <div>
              <div className="px-2.5 py-1.5 text-[11px] text-zinc-400">快捷跳转与操作</div>
              <div role="listbox" aria-label="快捷跳转与操作" className="space-y-0.5">
                {quickActions.map((act, idx) => {
                  const Icon = act.icon;
                  const isActive = activeIndex === idx;
                  return (
                    <button
                      key={act.id}
                      ref={(el) => {
                        optionRefs.current[idx] = el;
                      }}
                      type="button"
                      role="option"
                      aria-selected={isActive}
                      onMouseEnter={() => setActiveIndex(idx, false)}
                      onClick={act.run}
                      className={`flex w-full items-center justify-between rounded-lg px-3 py-2 text-xs transition ${
                        isActive
                          ? "bg-zinc-100 font-medium text-zinc-950 ring-1 ring-inset ring-zinc-300/80 dark:bg-zinc-800/90 dark:text-zinc-50 dark:ring-zinc-700/80"
                          : "text-zinc-700 hover:bg-zinc-100 dark:text-zinc-200 dark:hover:bg-zinc-800/80"
                      }`}
                    >
                      <span className="flex items-center gap-2.5">
                        <Icon className="h-3.5 w-3.5 text-zinc-400" />
                        {act.label}
                      </span>
                      <span className="font-mono text-[10px] text-zinc-400">{act.hint}</span>
                    </button>
                  );
                })}
              </div>
              <div className="mt-2 flex items-center gap-1.5 border-t border-zinc-100 px-3 pt-2 text-[11px] text-zinc-400 dark:border-zinc-800">
                <Tag className="h-3 w-3" />
                <span>↑↓ 切换，↵ 执行；支持中/英文单字、双字、长词、标签与别名、笔记与 GitHub 16KB README 混合检索</span>
              </div>
            </div>
          )}
        </div>
      </div>
    </div>
  );
}
