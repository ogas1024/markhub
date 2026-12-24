import { useEffect, useMemo, useRef, useState } from "react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import {
  AlertTriangle,
  ArrowRight,
  Compass,
  ExternalLink,
  Folder,
  LayoutList,
  Monitor,
  Moon,
  Plus,
  Search,
  SlidersHorizontal,
  Sparkles,
  Star,
  Sun,
  X,
} from "lucide-react";
import { api } from "../../api/client";
import { HighlightedMatches } from "../../components/HighlightedSnippet";
import { TagBadge } from "../../components/TagBadge";
import {
  extractDomain,
  formatCompactNumber,
  formatDuration,
  kindLabel,
  metaNumber,
  metaString,
  platformLabel,
  safeExternalHref,
} from "../../lib/format";
import {
  classifyStartLink,
  readCachedStartPageView,
  readLastStartPresetId,
  sanitizeStartPageCSS,
  writeCachedStartPageView,
  writeLastStartPresetId,
} from "../../lib/startPageCache";
import type {
  ItemDTO,
  SmartListDTO,
  StartPageConfigDTO,
  StartPageViewOutput,
  TagDisplayMode,
  ThemePref,
} from "../../lib/types";
import { StartPageEditorModal } from "./StartPageEditorModal";

const QUICK_LINK_GRID: Record<number, string> = {
  1: "grid-cols-1",
  2: "grid-cols-1 sm:grid-cols-2",
  3: "grid-cols-1 sm:grid-cols-2 lg:grid-cols-3",
  4: "grid-cols-1 sm:grid-cols-2 lg:grid-cols-4",
};

const SMARTLIST_GRID: Record<number, string> = {
  1: "grid-cols-1",
  2: "grid-cols-1 lg:grid-cols-2",
  3: "grid-cols-1 md:grid-cols-2 xl:grid-cols-3",
};

function readURLPresetParam(): string {
  try {
    return new URLSearchParams(window.location.search).get("preset")?.trim() ?? "";
  } catch {
    return "";
  }
}

export function StartPage({
  smartLists,
  tagDisplay,
  theme,
  onCycleTheme,
  onNavigate,
  onOpenQuickSave,
  onOpenCommandPalette,
  onOpenSearchInWorkbench,
  onOpenSmartListInWorkbench,
  onSelectItemInWorkbench,
}: {
  smartLists: SmartListDTO[];
  tagDisplay: TagDisplayMode;
  theme: ThemePref;
  onCycleTheme: () => void;
  onNavigate: (to: string) => void;
  onOpenQuickSave: () => void;
  onOpenCommandPalette: () => void;
  onOpenSearchInWorkbench: (query: string) => void;
  onOpenSmartListInWorkbench: (smartListId: string) => void;
  onSelectItemInWorkbench: (item: ItemDTO) => void;
}) {
  const qc = useQueryClient();
  const [requestedPreset, setRequestedPreset] = useState<string>(
    () => readURLPresetParam() || readLastStartPresetId(),
  );
  const [searchText, setSearchText] = useState("");
  const [editorOpen, setEditorOpen] = useState(false);
  const searchInputRef = useRef<HTMLInputElement>(null);

  const cachedInitial = useMemo(
    () => readCachedStartPageView(requestedPreset || undefined),
    [requestedPreset],
  );

  const viewQuery = useQuery({
    queryKey: ["start-page-view", requestedPreset],
    placeholderData: cachedInitial,
    queryFn: async () => {
      const { data, error } = await api.GET("/api/v1/start-page/view", {
        params: {
          query: requestedPreset ? { preset: requestedPreset } : undefined,
        },
      });
      if (error || !data) throw error ?? new Error("加载启动页失败");
      writeCachedStartPageView(data, requestedPreset || undefined);
      writeLastStartPresetId(data.active_preset.id);
      return data;
    },
  });

  const view: StartPageViewOutput | undefined = viewQuery.data ?? cachedInitial;
  const activePreset = view?.active_preset;
  const presets = view?.config.presets ?? [];
  const sections = view?.smartlist_sections ?? [];

  const trimmedQuery = searchText.trim();
  const liveSearchQuery = useQuery({
    queryKey: ["start-search", trimmedQuery],
    enabled: trimmedQuery.length > 0,
    queryFn: async () => {
      const { data, error } = await api.GET("/api/v1/items", {
        params: { query: { q: trimmedQuery, limit: 8 } },
      });
      if (error || !data) throw error ?? new Error("搜索失败");
      return data;
    },
  });

  // Quick-pin one existing SmartList directly from the empty state without opening the full editor.
  const quickPinMutation = useMutation({
    mutationFn: async (smartListId: string) => {
      if (!view || !activePreset) return null;
      const nextPresets = (view.config.presets ?? []).map((p) => {
        if (p.id !== activePreset.id) return p;
        const existing = p.modules.smartlists.sections ?? [];
        if (existing.some((s) => s.smartlist_id === smartListId)) return p;
        return {
          ...p,
          modules: {
            ...p.modules,
            smartlists: {
              ...p.modules.smartlists,
              enabled: true,
              sections: [...existing, { smartlist_id: smartListId, limit: 8 }],
            },
          },
        };
      });
      const { data, error } = await api.PUT("/api/v1/start-page", {
        body: {
          ...view.config,
          presets: nextPresets,
        },
      });
      if (error || !data) throw error ?? new Error("固定视图失败");
      return data;
    },
    onSuccess: () => {
      void qc.invalidateQueries({ queryKey: ["start-page-view"] });
    },
  });

  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if (
        e.key === "/" &&
        !editorOpen &&
        document.activeElement?.tagName !== "INPUT" &&
        document.activeElement?.tagName !== "TEXTAREA"
      ) {
        e.preventDefault();
        searchInputRef.current?.focus();
      }
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, [editorOpen]);

  const handleSelectPreset = (presetId: string) => {
    setRequestedPreset(presetId);
    writeLastStartPresetId(presetId);
    const nextUrl = `/start?preset=${encodeURIComponent(presetId)}`;
    if (`${window.location.pathname}${window.location.search}` !== nextUrl) {
      window.history.replaceState({}, "", nextUrl);
    }
  };

  const safeCustomCSS = useMemo(
    () => sanitizeStartPageCSS(activePreset?.custom_css),
    [activePreset?.custom_css],
  );

  const ThemeIcon = theme === "dark" ? Moon : theme === "light" ? Sun : Monitor;
  const themeLabel = theme === "dark" ? "深色" : theme === "light" ? "浅色" : "跟随系统";

  const quickLinksMod = activePreset?.modules.quick_links;
  const smartListsMod = activePreset?.modules.smartlists;
  const searchMod = activePreset?.modules.search;
  const quickLinksGridClass = QUICK_LINK_GRID[quickLinksMod?.columns ?? 3] ?? QUICK_LINK_GRID[3];
  const smartListsGridClass = SMARTLIST_GRID[smartListsMod?.columns ?? 2] ?? SMARTLIST_GRID[2];

  return (
    <div
      data-start-preset={activePreset?.id ?? ""}
      className="mh-start-page min-h-dvh w-full overflow-y-auto bg-zinc-50 text-zinc-900 dark:bg-zinc-950 dark:text-zinc-100"
    >
      {safeCustomCSS && (
        <style data-markhub-start-css="true">{safeCustomCSS}</style>
      )}

      <header className="sticky top-0 z-20 border-b border-zinc-200/80 bg-zinc-50/85 backdrop-blur-md dark:border-zinc-800/80 dark:bg-zinc-950/85">
        <div
          style={{ maxWidth: "var(--mh-start-max-width, 1080px)" }}
          className="mx-auto flex flex-wrap items-center justify-between gap-2 px-4 py-2.5 sm:px-6"
        >
          <div className="flex min-w-0 flex-wrap items-center gap-2">
            <button
              type="button"
              onClick={() => onNavigate("/")}
              className="inline-flex items-center gap-1.5 rounded-lg px-1.5 py-1 text-xs font-semibold tracking-tight text-zinc-950 transition hover:bg-zinc-200/70 dark:text-zinc-50 dark:hover:bg-zinc-800"
            >
              <Compass className="h-3.5 w-3.5 text-zinc-500" />
              <span>MarkHub</span>
            </button>

            {presets.length > 0 && (
              <div
                role="tablist"
                aria-label="启动页预设"
                className="inline-flex items-center gap-1 rounded-lg border border-zinc-200/80 bg-white p-0.5 dark:border-zinc-800 dark:bg-zinc-900"
              >
                {presets.map((p) => {
                  const isActive = p.id === activePreset?.id;
                  return (
                    <button
                      key={p.id}
                      type="button"
                      role="tab"
                      aria-selected={isActive}
                      onClick={() => handleSelectPreset(p.id)}
                      className={`rounded-md px-2 py-0.5 text-[11px] transition ${
                        isActive
                          ? "bg-zinc-900 font-medium text-white dark:bg-zinc-100 dark:text-zinc-900"
                          : "text-zinc-500 hover:text-zinc-900 dark:text-zinc-400 dark:hover:text-zinc-100"
                      }`}
                    >
                      {p.name}
                    </button>
                  );
                })}
              </div>
            )}
          </div>

          <div className="flex items-center gap-1.5">
            <button
              type="button"
              onClick={onOpenQuickSave}
              className="inline-flex items-center gap-1 rounded-lg border border-zinc-200 bg-white px-2.5 py-1 text-xs text-zinc-700 transition hover:bg-zinc-100 dark:border-zinc-800 dark:bg-zinc-900 dark:text-zinc-200 dark:hover:bg-zinc-800"
            >
              <Plus className="h-3.5 w-3.5" />
              <span className="hidden sm:inline">保存链接</span>
            </button>

            {view && (
              <button
                type="button"
                onClick={() => setEditorOpen(true)}
                className="inline-flex items-center gap-1 rounded-lg border border-zinc-200 bg-white px-2.5 py-1 text-xs text-zinc-700 transition hover:bg-zinc-100 dark:border-zinc-800 dark:bg-zinc-900 dark:text-zinc-200 dark:hover:bg-zinc-800"
              >
                <SlidersHorizontal className="h-3.5 w-3.5" />
                <span className="hidden sm:inline">自定义</span>
              </button>
            )}

            <button
              type="button"
              onClick={onCycleTheme}
              title={`主题：${themeLabel}`}
              aria-label={`切换主题（当前：${themeLabel}）`}
              className="rounded-lg border border-zinc-200 bg-white p-1.5 text-zinc-500 transition hover:bg-zinc-100 hover:text-zinc-900 dark:border-zinc-800 dark:bg-zinc-900 dark:text-zinc-400 dark:hover:bg-zinc-800 dark:hover:text-zinc-100"
            >
              <ThemeIcon className="h-3.5 w-3.5" />
            </button>

            <button
              type="button"
              onClick={() => onNavigate("/")}
              className="inline-flex items-center gap-1 rounded-lg bg-zinc-900 px-2.5 py-1 text-xs font-medium text-white transition hover:bg-zinc-800 dark:bg-zinc-100 dark:text-zinc-900 dark:hover:bg-zinc-200"
            >
              <LayoutList className="h-3.5 w-3.5" />
              <span>工作台</span>
            </button>
          </div>
        </div>
      </header>

      <div
        style={{ maxWidth: "var(--mh-start-max-width, 1080px)" }}
        className="mx-auto space-y-8 px-4 py-8 sm:px-6 sm:py-10"
      >
        {!view && viewQuery.isPending && (
          <div className="py-20 text-center text-xs text-zinc-400">正在加载启动页…</div>
        )}

        {activePreset && (
          <>
            {/* Module 1: Top Global Search */}
            {searchMod?.enabled && (
              <section className="mh-start-search mx-auto max-w-2xl space-y-2.5">
                {activePreset.description && (
                  <p className="text-center text-xs text-zinc-500 dark:text-zinc-400">
                    {activePreset.description}
                  </p>
                )}
                <div className="relative">
                  <Search className="pointer-events-none absolute top-1/2 left-3.5 h-4 w-4 -translate-y-1/2 text-zinc-400" />
                  <input
                    ref={searchInputRef}
                    type="search"
                    aria-label="启动页全局检索"
                    autoFocus={searchMod.autofocus}
                    value={searchText}
                    onChange={(e) => setSearchText(e.target.value)}
                    onKeyDown={(e) => {
                      if (e.key === "Enter" && trimmedQuery) {
                        e.preventDefault();
                        onOpenSearchInWorkbench(trimmedQuery);
                      } else if (e.key === "Escape") {
                        setSearchText("");
                      }
                    }}
                    placeholder={
                      searchMod.placeholder || "检索书签标题、笔记、双语标签、别名或 README…"
                    }
                    className="w-full rounded-xl border border-zinc-200 bg-white py-3 pr-20 pl-10 text-sm text-zinc-900 shadow-xs outline-none transition placeholder:text-zinc-400 focus:border-zinc-500 dark:border-zinc-800 dark:bg-zinc-900 dark:text-zinc-100 dark:placeholder:text-zinc-500"
                  />
                  {searchText && (
                    <button
                      type="button"
                      aria-label="清空搜索"
                      onClick={() => setSearchText("")}
                      className="absolute top-1/2 right-12 -translate-y-1/2 rounded p-1 text-zinc-400 hover:text-zinc-700 dark:hover:text-zinc-200"
                    >
                      <X className="h-3.5 w-3.5" />
                    </button>
                  )}
                  <button
                    type="button"
                    onClick={onOpenCommandPalette}
                    title="打开全局命令面板 (⌘K)"
                    className="absolute top-1/2 right-3 -translate-y-1/2 rounded border border-zinc-200 bg-zinc-50 px-1.5 py-0.5 font-mono text-[10px] text-zinc-400 transition hover:text-zinc-700 dark:border-zinc-700 dark:bg-zinc-800 dark:hover:text-zinc-200"
                  >
                    ⌘K
                  </button>
                </div>

                {trimmedQuery && (
                  <div className="overflow-hidden rounded-xl border border-zinc-200 bg-white shadow-sm dark:border-zinc-800 dark:bg-zinc-900">
                    <div className="flex items-center justify-between border-b border-zinc-100 px-3.5 py-2 text-[11px] text-zinc-500 dark:border-zinc-800">
                      <span>
                        命中{" "}
                        <span className="font-mono tabular-nums">
                          {liveSearchQuery.data?.total ?? 0}
                        </span>{" "}
                        条
                      </span>
                      <button
                        type="button"
                        onClick={() => onOpenSearchInWorkbench(trimmedQuery)}
                        className="inline-flex items-center gap-1 text-zinc-700 hover:underline dark:text-zinc-300"
                      >
                        在工作台查看全部
                        <ArrowRight className="h-3 w-3" />
                      </button>
                    </div>

                    {liveSearchQuery.isPending ? (
                      <p className="px-4 py-6 text-center text-xs text-zinc-400">检索中…</p>
                    ) : (liveSearchQuery.data?.items ?? []).length === 0 ? (
                      <p className="px-4 py-6 text-center text-xs text-zinc-400">未找到匹配书签</p>
                    ) : (
                      <ul className="divide-y divide-zinc-100 dark:divide-zinc-800/80">
                        {(liveSearchQuery.data?.items ?? []).map((item) => {
                          const href = safeExternalHref(item.url);
                          return (
                            <li
                              key={item.id}
                              className="flex items-start justify-between gap-2 px-3.5 py-2.5 transition hover:bg-zinc-50 dark:hover:bg-zinc-800/40"
                            >
                              <button
                                type="button"
                                onClick={() => onSelectItemInWorkbench(item)}
                                className="min-w-0 flex-1 text-left"
                              >
                                <div className="truncate text-xs font-medium text-zinc-900 dark:text-zinc-100">
                                  {item.title}
                                </div>
                                <div className="mt-0.5 flex flex-wrap items-center gap-x-2 text-[11px] text-zinc-400">
                                  <span>
                                    {platformLabel(item.platform)} · {kindLabel(item.kind)}
                                  </span>
                                  <span className="truncate">{extractDomain(item.url)}</span>
                                  {item.folder_name && (
                                    <span className="inline-flex items-center gap-0.5 rounded bg-zinc-100 px-1 text-[10px] text-zinc-600 dark:bg-zinc-800 dark:text-zinc-300">
                                      <Folder className="h-2.5 w-2.5" />
                                      {item.folder_name}
                                    </span>
                                  )}
                                </div>
                                <HighlightedMatches matches={item.matches} maxItems={1} />
                              </button>
                              {href && (
                                <a
                                  href={href}
                                  target="_blank"
                                  rel="noopener noreferrer"
                                  aria-label={`打开 ${item.title}`}
                                  className="shrink-0 rounded p-1 text-zinc-400 hover:bg-zinc-100 hover:text-zinc-900 dark:hover:bg-zinc-800 dark:hover:text-zinc-100"
                                >
                                  <ExternalLink className="h-3.5 w-3.5" />
                                </a>
                              )}
                            </li>
                          );
                        })}
                      </ul>
                    )}
                  </div>
                )}
              </section>
            )}

            {/* Module 2: Pinned Quick Links Groups */}
            {quickLinksMod?.enabled && (quickLinksMod.groups ?? []).length > 0 && (
              <section aria-label="置顶快捷链接" className="mh-start-links space-y-3">
                <div className={`grid gap-4 ${quickLinksGridClass}`}>
                  {(quickLinksMod.groups ?? []).map((group, gi) => (
                    <div
                      key={group.id || gi}
                      className="rounded-xl border border-zinc-200/90 bg-white p-4 dark:border-zinc-800 dark:bg-zinc-900/70"
                    >
                      <h2 className="mb-2.5 text-[11px] font-semibold tracking-wide text-zinc-500 uppercase dark:text-zinc-400">
                        {group.title}
                      </h2>
                      {(group.links ?? []).length === 0 ? (
                        <p className="text-xs text-zinc-400">暂无快捷链接</p>
                      ) : (
                        <ul className="space-y-1">
                          {(group.links ?? []).map((link, li) => {
                            const target = classifyStartLink(link.url);
                            if (target.kind === "invalid" || !target.href) return null;
                            const badge =
                              link.icon?.trim() || link.title.trim().slice(0, 1).toUpperCase();

                            const inner = (
                              <div className="flex items-center gap-2.5 rounded-lg px-2 py-1.5 transition hover:bg-zinc-100/80 dark:hover:bg-zinc-800/70">
                                <span className="flex h-6 w-6 shrink-0 items-center justify-center rounded-md border border-zinc-200 bg-zinc-50 font-mono text-[11px] font-medium text-zinc-600 dark:border-zinc-700 dark:bg-zinc-950 dark:text-zinc-300">
                                  {badge}
                                </span>
                                <div className="min-w-0 flex-1">
                                  <div className="truncate text-xs font-medium text-zinc-900 dark:text-zinc-100">
                                    {link.title}
                                  </div>
                                  {link.subtitle && (
                                    <div className="truncate text-[11px] text-zinc-400">
                                      {link.subtitle}
                                    </div>
                                  )}
                                </div>
                                {target.kind === "external" && (
                                  <ExternalLink className="h-3 w-3 shrink-0 text-zinc-300 dark:text-zinc-600" />
                                )}
                              </div>
                            );

                            return (
                              <li key={`${link.url}-${li}`}>
                                {target.kind === "internal" ? (
                                  <button
                                    type="button"
                                    onClick={() => onNavigate(target.href!)}
                                    className="w-full text-left"
                                  >
                                    {inner}
                                  </button>
                                ) : (
                                  <a
                                    href={target.href}
                                    target="_blank"
                                    rel="noopener noreferrer"
                                    className="block"
                                  >
                                    {inner}
                                  </a>
                                )}
                              </li>
                            );
                          })}
                        </ul>
                      )}
                    </div>
                  ))}
                </div>
              </section>
            )}

            {/* Module 3: Pinned SmartLists */}
            {smartListsMod?.enabled && (
              <section aria-label="固定 SmartList 视图" className="mh-start-smartlists space-y-3">
                {sections.length === 0 ? (
                  <div className="rounded-xl border border-dashed border-zinc-300/90 bg-white/60 p-5 text-center dark:border-zinc-800 dark:bg-zinc-900/40">
                    <div className="mx-auto inline-flex items-center gap-1.5 text-xs font-medium text-zinc-700 dark:text-zinc-300">
                      <Sparkles className="h-3.5 w-3.5 text-zinc-400" />
                      <span>尚未在「{activePreset.name}」固定 SmartList 视图</span>
                    </div>
                    <p className="mt-1 text-[11px] text-zinc-400">
                      可将常用纯查询视图固定到启动页，打开即直达最新收藏。
                    </p>
                    {smartLists.length > 0 ? (
                      <div className="mt-3 flex flex-wrap items-center justify-center gap-1.5">
                        {smartLists.slice(0, 6).map((sl) => (
                          <button
                            key={sl.id}
                            type="button"
                            disabled={quickPinMutation.isPending}
                            onClick={() => quickPinMutation.mutate(sl.id)}
                            className="inline-flex items-center gap-1 rounded-lg border border-zinc-200 bg-white px-2.5 py-1 text-xs text-zinc-700 transition hover:border-zinc-400 hover:bg-zinc-50 dark:border-zinc-700 dark:bg-zinc-900 dark:text-zinc-200 dark:hover:bg-zinc-800"
                          >
                            <Plus className="h-3 w-3 text-zinc-400" />
                            <span>{sl.name}</span>
                            <span className="font-mono text-[10px] tabular-nums text-zinc-400">
                              {sl.item_count}
                            </span>
                          </button>
                        ))}
                      </div>
                    ) : (
                      <button
                        type="button"
                        onClick={() => setEditorOpen(true)}
                        className="mt-3 rounded-lg border border-zinc-200 bg-white px-3 py-1 text-xs text-zinc-700 hover:bg-zinc-100 dark:border-zinc-700 dark:bg-zinc-900 dark:text-zinc-200"
                      >
                        打开配置
                      </button>
                    )}
                  </div>
                ) : (
                  <div className={`grid gap-4 ${smartListsGridClass}`}>
                    {sections.map((sec, idx) => (
                      <div
                        key={`${sec.smartlist_id}-${idx}`}
                        className="flex flex-col overflow-hidden rounded-xl border border-zinc-200/90 bg-white dark:border-zinc-800 dark:bg-zinc-900/70"
                      >
                        <div className="flex items-center justify-between gap-2 border-b border-zinc-100 px-4 py-2.5 dark:border-zinc-800/80">
                          <div className="flex min-w-0 items-center gap-2">
                            <Sparkles className="h-3.5 w-3.5 shrink-0 text-zinc-400" />
                            <h2 className="truncate text-xs font-semibold text-zinc-900 dark:text-zinc-100">
                              {sec.title}
                            </h2>
                            {!sec.missing && (
                              <span className="rounded bg-zinc-100 px-1.5 py-0 font-mono text-[10px] tabular-nums text-zinc-500 dark:bg-zinc-800 dark:text-zinc-400">
                                {sec.total}
                              </span>
                            )}
                          </div>
                          {!sec.missing ? (
                            <button
                              type="button"
                              onClick={() => onOpenSmartListInWorkbench(sec.smartlist_id)}
                              className="inline-flex shrink-0 items-center gap-0.5 text-[11px] text-zinc-500 transition hover:text-zinc-900 dark:text-zinc-400 dark:hover:text-zinc-100"
                            >
                              <span>全部</span>
                              <ArrowRight className="h-3 w-3" />
                            </button>
                          ) : (
                            <button
                              type="button"
                              onClick={() => setEditorOpen(true)}
                              className="inline-flex shrink-0 items-center gap-1 text-[11px] text-amber-600 hover:underline dark:text-amber-400"
                            >
                              <AlertTriangle className="h-3 w-3" />
                              视图已删除
                            </button>
                          )}
                        </div>

                        {sec.missing ? (
                          <div className="px-4 py-6 text-center text-xs text-zinc-400">
                            该 SmartList 已不存在，可在「自定义」中移除或替换。
                          </div>
                        ) : (sec.items ?? []).length === 0 ? (
                          <div className="px-4 py-6 text-center text-xs text-zinc-400">
                            该视图暂无匹配条目
                          </div>
                        ) : (
                          <ul className="divide-y divide-zinc-100 dark:divide-zinc-800/70">
                            {(sec.items ?? []).map((item) => {
                              const href = safeExternalHref(item.url);
                              const stars = metaNumber(item.meta, "stars");
                              const duration = formatDuration(metaNumber(item.meta, "duration"));
                              const uploader =
                                metaString(item.meta, "uploader") ||
                                metaString(item.meta, "nickname");
                              return (
                                <li
                                  key={item.id}
                                  className="flex items-start justify-between gap-2 px-4 py-2.5 transition hover:bg-zinc-50 dark:hover:bg-zinc-800/35"
                                >
                                  <div className="min-w-0 flex-1">
                                    <div className="flex items-center gap-1.5">
                                      {href ? (
                                        <a
                                          href={href}
                                          target="_blank"
                                          rel="noopener noreferrer"
                                          className="truncate text-xs font-medium text-zinc-900 hover:underline dark:text-zinc-100"
                                        >
                                          {item.title}
                                        </a>
                                      ) : (
                                        <span className="truncate text-xs font-medium text-zinc-900 dark:text-zinc-100">
                                          {item.title}
                                        </span>
                                      )}
                                    </div>
                                    <div className="mt-0.5 flex flex-wrap items-center gap-x-2 gap-y-0.5 text-[11px] text-zinc-400">
                                      <span>{extractDomain(item.url)}</span>
                                      {uploader && <span className="truncate">{uploader}</span>}
                                      {duration && (
                                        <span className="font-mono tabular-nums">{duration}</span>
                                      )}
                                      {stars !== undefined && (
                                        <span className="inline-flex items-center gap-0.5 font-mono tabular-nums">
                                          <Star className="h-2.5 w-2.5" />
                                          {formatCompactNumber(stars)}
                                        </span>
                                      )}
                                      {(item.tags ?? []).slice(0, 2).map((t) => (
                                        <TagBadge
                                          key={t.id}
                                          tag={t}
                                          compact
                                          displayMode={tagDisplay}
                                        />
                                      ))}
                                    </div>
                                  </div>
                                  <button
                                    type="button"
                                    onClick={() => onSelectItemInWorkbench(item)}
                                    title="在工作台查看详情与笔记"
                                    className="shrink-0 rounded px-1.5 py-0.5 text-[10px] text-zinc-400 transition hover:bg-zinc-100 hover:text-zinc-800 dark:hover:bg-zinc-800 dark:hover:text-zinc-200"
                                  >
                                    详情
                                  </button>
                                </li>
                              );
                            })}
                          </ul>
                        )}
                      </div>
                    ))}
                  </div>
                )}
              </section>
            )}
          </>
        )}
      </div>

      {editorOpen && view && activePreset && (
        <StartPageEditorModal
          config={view.config}
          activePresetId={activePreset.id}
          smartLists={smartLists}
          onClose={() => setEditorOpen(false)}
          onSaved={(_updated: StartPageConfigDTO, nextPresetId: string) => {
            handleSelectPreset(nextPresetId);
          }}
        />
      )}
    </div>
  );
}
