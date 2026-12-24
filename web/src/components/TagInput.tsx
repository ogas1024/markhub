import { useMemo, useState, type KeyboardEvent, type ReactNode } from "react";
import { Plus } from "lucide-react";
import type { TagDTO } from "../lib/types";
import { TagBadge } from "./TagBadge";

export interface SelectedTagChip {
  id?: string;
  name: string;
  status: "formal" | "draft";
  aliases: string[];
}

interface RankedTagCandidate {
  tag: TagDTO;
  tier: number;
  quality: number;
  matchedBy: "name" | "alias" | "";
  matchedAliases: string[];
}

function scoreStringMatch(hay: string, lowerQuery: string): number {
  if (!hay) return 99;
  if (hay === lowerQuery) return 0;
  if (hay.startsWith(lowerQuery)) return 1;
  if (hay.includes(lowerQuery)) return 2;
  return 99;
}

function rankTagCandidate(tag: TagDTO, lowerQuery: string): Omit<RankedTagCandidate, "tag"> | null {
  const nameQuality = scoreStringMatch(tag.name.toLowerCase(), lowerQuery);

  const aliasHits: Array<{ alias: string; quality: number; idx: number }> = [];
  const aliases = tag.aliases ?? [];
  for (let idx = 0; idx < aliases.length; idx++) {
    const alias = aliases[idx];
    const q = scoreStringMatch(alias.toLowerCase(), lowerQuery);
    if (q < 99) {
      aliasHits.push({ alias, quality: q, idx });
    }
  }
  aliasHits.sort((a, b) => (a.quality !== b.quality ? a.quality - b.quality : a.idx - b.idx));
  const matchedAliases = aliasHits.map((h) => h.alias);
  const aliasQuality = aliasHits.length > 0 ? aliasHits[0].quality : 99;

  if (nameQuality === 99 && aliasQuality === 99) return null;

  if (tag.status === "formal") {
    if (nameQuality < 99) {
      return { tier: 0, quality: nameQuality, matchedBy: "name", matchedAliases };
    }
    return { tier: 1, quality: aliasQuality, matchedBy: "alias", matchedAliases };
  }
  if (aliasQuality < 99 && (nameQuality === 99 || aliasQuality <= nameQuality)) {
    return { tier: 2, quality: aliasQuality, matchedBy: "alias", matchedAliases };
  }
  return { tier: 3, quality: nameQuality, matchedBy: "name", matchedAliases };
}

function highlightSubstring(text: string, query: string, subtle = false): ReactNode {
  const q = query.trim();
  if (!q) return text;
  const lowerText = text.toLowerCase();
  const lowerQ = q.toLowerCase();
  const idx = lowerText.indexOf(lowerQ);
  if (idx < 0) return text;

  const markClass = subtle
    ? "rounded-xs bg-zinc-200/90 px-0.5 text-zinc-700 dark:bg-zinc-700/70 dark:text-zinc-200"
    : "rounded-xs bg-amber-200/80 px-0.5 text-zinc-950 dark:bg-amber-500/30 dark:text-amber-100";

  const out: ReactNode[] = [];
  let cursor = 0;
  let pos = idx;
  let key = 0;
  while (pos >= 0) {
    if (pos > cursor) {
      out.push(text.slice(cursor, pos));
    }
    out.push(
      <mark key={key++} className={markClass}>
        {text.slice(pos, pos + q.length)}
      </mark>,
    );
    cursor = pos + q.length;
    pos = lowerText.indexOf(lowerQ, cursor);
  }
  if (cursor < text.length) {
    out.push(text.slice(cursor));
  }
  return out;
}

export function TagInput({
  allTags,
  selected,
  onChange,
  placeholder = "搜索标签或别名，回车直接建草稿…",
  inputId,
  disabled = false,
}: {
  allTags: TagDTO[];
  selected: SelectedTagChip[];
  onChange: (next: SelectedTagChip[]) => void;
  placeholder?: string;
  inputId?: string;
  disabled?: boolean;
}) {
  const [query, setQuery] = useState("");
  const [open, setOpen] = useState(false);
  const [activeIndex, setActiveIndex] = useState(0);

  const selectedIds = useMemo(() => new Set(selected.map((s) => s.id).filter(Boolean)), [selected]);
  const selectedNames = useMemo(
    () => new Set(selected.map((s) => s.name.toLowerCase())),
    [selected],
  );

  const suggestions = useMemo<RankedTagCandidate[]>(() => {
    const q = query.trim().toLowerCase();
    const available = allTags.filter(
      (t) => !selectedIds.has(t.id) && !selectedNames.has(t.name.toLowerCase()),
    );
    if (!q) {
      return [...available]
        .sort((a, b) => {
          if (a.status !== b.status) return a.status === "formal" ? -1 : 1;
          return (b.total_item_count ?? 0) - (a.total_item_count ?? 0);
        })
        .slice(0, 8)
        .map((tag) => ({ tag, tier: 0, quality: 0, matchedBy: "", matchedAliases: [] }));
    }
    const ranked: RankedTagCandidate[] = [];
    for (const tag of available) {
      const r = rankTagCandidate(tag, q);
      if (r) ranked.push({ tag, ...r });
    }
    ranked.sort((a, b) => {
      if (a.tier !== b.tier) return a.tier - b.tier;
      if (a.quality !== b.quality) return a.quality - b.quality;
      return (b.tag.total_item_count ?? 0) - (a.tag.total_item_count ?? 0);
    });
    return ranked.slice(0, 8);
  }, [allTags, query, selectedIds, selectedNames]);

  const trimmedQuery = query.trim();
  const hasExactMatch = useMemo(() => {
    if (!trimmedQuery) return false;
    const lower = trimmedQuery.toLowerCase();
    return allTags.some(
      (t) =>
        t.name.toLowerCase() === lower ||
        (t.aliases ?? []).some((a) => a.toLowerCase() === lower),
    );
  }, [allTags, trimmedQuery]);

  const canCreateDraft =
    trimmedQuery.length > 0 &&
    !hasExactMatch &&
    !selectedNames.has(trimmedQuery.toLowerCase());

  const totalOptions = suggestions.length + (canCreateDraft ? 1 : 0);

  const addExisting = (tag: TagDTO) => {
    onChange([
      ...selected,
      {
        id: tag.id,
        name: tag.name,
        status: tag.status,
        aliases: tag.aliases ?? [],
      },
    ]);
    setQuery("");
    setActiveIndex(0);
  };

  const addDraftByName = (rawName: string) => {
    const clean = rawName.trim();
    if (!clean) return;
    if (selectedNames.has(clean.toLowerCase())) {
      setQuery("");
      return;
    }
    onChange([
      ...selected,
      {
        name: clean,
        status: "draft",
        aliases: [],
      },
    ]);
    setQuery("");
    setActiveIndex(0);
  };

  const handleKeyDown = (e: KeyboardEvent<HTMLInputElement>) => {
    if (e.key === "ArrowDown") {
      if (totalOptions > 0) {
        e.preventDefault();
        setOpen(true);
        setActiveIndex((prev) => (prev + 1) % totalOptions);
      }
      return;
    }
    if (e.key === "ArrowUp") {
      if (totalOptions > 0) {
        e.preventDefault();
        setOpen(true);
        setActiveIndex((prev) => (prev - 1 + totalOptions) % totalOptions);
      }
      return;
    }
    if (e.key === "Escape") {
      setOpen(false);
      return;
    }
    if (e.key === "Backspace" && !query && selected.length > 0) {
      onChange(selected.slice(0, -1));
      return;
    }
    if (e.key === "Enter") {
      e.preventDefault();
      if (!trimmedQuery) return;
      if (suggestions.length > 0 && activeIndex < suggestions.length) {
        addExisting(suggestions[activeIndex].tag);
        return;
      }
      if (canCreateDraft) {
        addDraftByName(trimmedQuery);
      }
    }
  };

  return (
    <div className="relative">
      <div className="flex flex-wrap items-center gap-1.5 rounded-lg border border-zinc-200 bg-white px-2.5 py-1.5 transition focus-within:border-zinc-500 dark:border-zinc-800 dark:bg-zinc-950 dark:focus-within:border-zinc-500">
        {selected.map((chip, idx) => (
          <TagBadge
            key={chip.id ?? `${chip.name}-${idx}`}
            tag={{
              id: chip.id ?? `new-${idx}`,
              name: chip.name,
              status: chip.status,
              aliases: chip.aliases,
            }}
            onRemove={disabled ? undefined : () => onChange(selected.filter((_, i) => i !== idx))}
          />
        ))}
        {!disabled && (
          <input
            id={inputId}
            type="text"
            value={query}
            onFocus={() => setOpen(true)}
            onBlur={() => setTimeout(() => setOpen(false), 140)}
            onChange={(e) => {
              setQuery(e.target.value);
              setOpen(true);
              setActiveIndex(0);
            }}
            onKeyDown={handleKeyDown}
            placeholder={selected.length === 0 ? placeholder : "继续添加标签…"}
            className="min-w-28 flex-1 bg-transparent py-0.5 text-xs text-zinc-900 outline-none placeholder:text-zinc-400 dark:text-zinc-100 dark:placeholder:text-zinc-500"
          />
        )}
      </div>

      {!disabled && open && totalOptions > 0 && (
        <div
          role="listbox"
          className="absolute z-30 mt-1 max-h-60 w-full overflow-y-auto rounded-lg border border-zinc-200 bg-white py-1 shadow-lg dark:border-zinc-800 dark:bg-zinc-900"
        >
          {suggestions.map(({ tag, matchedBy, matchedAliases }, idx) => {
            const active = idx === activeIndex;
            const showAliasHint = matchedBy === "alias" && matchedAliases.length > 0;
            return (
              <button
                key={tag.id}
                type="button"
                role="option"
                aria-selected={active}
                onMouseDown={(e) => {
                  e.preventDefault();
                  addExisting(tag);
                }}
                onMouseEnter={() => setActiveIndex(idx)}
                className={`flex w-full items-center justify-between gap-2 px-3 py-1.5 text-left text-xs ${
                  active ? "bg-zinc-100 dark:bg-zinc-800" : ""
                }`}
              >
                <div className="flex min-w-0 items-center gap-1.5">
                  <span className="truncate font-mono text-zinc-900 dark:text-zinc-100">
                    #
                    {matchedBy === "name" && trimmedQuery
                      ? highlightSubstring(tag.name, trimmedQuery, false)
                      : tag.name}
                  </span>
                  {showAliasHint && (
                    <span className="truncate text-[11px] text-zinc-400 dark:text-zinc-500">
                      ({highlightSubstring(matchedAliases[0], trimmedQuery, true)})
                    </span>
                  )}
                </div>
                <span
                  className={`shrink-0 rounded px-1.5 py-0.5 text-[10px] ${
                    tag.status === "formal"
                      ? "bg-zinc-100 text-zinc-600 dark:bg-zinc-800 dark:text-zinc-300"
                      : "border border-dashed border-amber-400 text-amber-700 dark:border-amber-700 dark:text-amber-300"
                  }`}
                >
                  {tag.status === "formal" ? "正式" : "草稿"}
                </span>
              </button>
            );
          })}

          {canCreateDraft && (
            <button
              type="button"
              role="option"
              aria-selected={activeIndex === suggestions.length}
              onMouseDown={(e) => {
                e.preventDefault();
                addDraftByName(trimmedQuery);
              }}
              onMouseEnter={() => setActiveIndex(suggestions.length)}
              className={`flex w-full items-center gap-2 border-t border-zinc-100 px-3 py-1.5 text-left text-xs text-amber-800 dark:border-zinc-800 dark:text-amber-200 ${
                activeIndex === suggestions.length ? "bg-amber-50 dark:bg-amber-950/40" : ""
              }`}
            >
              <Plus className="h-3.5 w-3.5 shrink-0" />
              <span>
                新建草稿标签 <code className="font-mono font-medium">#{trimmedQuery}</code>
              </span>
            </button>
          )}
        </div>
      )}
    </div>
  );
}
