import { useEffect, useState } from "react";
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
import { extractDomain, kindLabel, platformLabel } from "../lib/format";
import type { ItemDTO } from "../lib/types";
import { HighlightedMatches } from "./HighlightedSnippet";

export function CommandPalette({
  open,
  onClose,
  onSelectItem,
  onNavigate,
  onOpenQuickSave,
  onApplySearch,
  onSaveSearchAsSmartList,
}: {
  open: boolean;
  onClose: () => void;
  onSelectItem: (item: ItemDTO) => void;
  onNavigate: (to: string) => void;
  onOpenQuickSave: () => void;
  onApplySearch: (q: string) => void;
  onSaveSearchAsSmartList: (q: string) => void;
}) {
  const [query, setQuery] = useState("");

  useEffect(() => {
    if (!open) return;
    const onKey = (e: KeyboardEvent) => {
      if (e.key === "Escape") onClose();
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, [open, onClose]);

  const trimmed = query.trim();

  const searchQuery = useQuery({
    queryKey: ["cmdk-search", trimmed],
    enabled: open && trimmed.length > 0,
    queryFn: async () => {
      const { data, error } = await api.GET("/api/v1/items", {
        params: { query: { q: trimmed, limit: 12 } },
      });
      if (error || !data) throw error ?? new Error("search failed");
      return data;
    },
  });

  if (!open) return null;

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
            onChange={(e) => setQuery(e.target.value)}
            onKeyDown={(e) => {
              if (e.key === "Enter" && trimmed) {
                onApplySearch(trimmed);
                onClose();
              }
            }}
            placeholder="搜索标题、笔记、双语标签别名、README 或 URL…"
            className="flex-1 bg-transparent text-sm text-zinc-900 outline-none placeholder:text-zinc-400 dark:text-zinc-100 dark:placeholder:text-zinc-500"
          />
          {query && (
            <button
              type="button"
              onClick={() => setQuery("")}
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
              <div className="space-y-1">
                {items.map((item) => (
                  <button
                    key={item.id}
                    type="button"
                    onClick={() => {
                      onSelectItem(item);
                      onClose();
                    }}
                    className="w-full rounded-lg px-3 py-2 text-left transition hover:bg-zinc-100 dark:hover:bg-zinc-800/80"
                  >
                    <div className="flex items-center justify-between gap-2">
                      <span className="truncate text-xs font-medium text-zinc-900 dark:text-zinc-100">
                        {item.title}
                      </span>
                      <span className="shrink-0 font-mono text-[10px] text-zinc-400">
                        {platformLabel(item.platform)} · {kindLabel(item.kind)}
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
                ))}
              </div>
            </div>
          ) : (
            <div>
              <div className="px-2.5 py-1.5 text-[11px] text-zinc-400">快捷跳转与操作</div>
              <div className="space-y-0.5">
                {quickActions.map((act) => {
                  const Icon = act.icon;
                  return (
                    <button
                      key={act.id}
                      type="button"
                      onClick={act.run}
                      className="flex w-full items-center justify-between rounded-lg px-3 py-2 text-xs text-zinc-700 transition hover:bg-zinc-100 dark:text-zinc-200 dark:hover:bg-zinc-800/80"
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
                支持中/英文单字、双字、长词、双语标签别名、笔记与 GitHub 16KB README 混合检索
              </div>
            </div>
          )}
        </div>
      </div>
    </div>
  );
}
