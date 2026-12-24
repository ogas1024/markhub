import { useMemo, useState, type KeyboardEvent, type ReactNode } from "react";
import { Plus } from "lucide-react";
import { rankTagCandidate } from "../shared/format";
import type { TagDTO } from "../shared/types";

export interface SelectedTagChip {
  id?: string;
  name: string;
  status: "formal" | "draft";
  aliases: string[];
}

interface RankedCandidate {
  tag: TagDTO;
  tier: number;
  quality: number;
  matchedBy: "name" | "alias" | "";
  matchedAliases: string[];
}

function highlightSubstring(text: string, query: string, subtle = false): ReactNode {
  const q = query.trim();
  if (!q) return text;
  const lowerText = text.toLowerCase();
  const lowerQ = q.toLowerCase();
  const idx = lowerText.indexOf(lowerQ);
  if (idx < 0) return text;

  const markClass = subtle ? "mh-mark-alias" : "mh-mark-primary";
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
  placeholder = "搜索标签或别名，回车建草稿…",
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

  const selectedIds = useMemo(
    () => new Set(selected.map((s) => s.id).filter(Boolean)),
    [selected],
  );
  const selectedNames = useMemo(
    () => new Set(selected.map((s) => s.name.toLowerCase())),
    [selected],
  );

  const suggestions = useMemo<RankedCandidate[]>(() => {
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

    const ranked: RankedCandidate[] = [];
    for (const tag of available) {
      const hit = rankTagCandidate(tag, q);
      if (hit) ranked.push({ tag, ...hit });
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
    <div className="mh-tag-box">
      <div className="mh-tag-input-wrap">
        {selected.map((chip, idx) => {
          const tooltip =
            chip.aliases && chip.aliases.length > 0
              ? `${chip.name} · 别名: ${chip.aliases.join(", ")}`
              : chip.name;
          return (
            <span
              key={chip.id ?? `${chip.name}-${idx}`}
              title={tooltip}
              className={`mh-tag-chip mh-mono ${chip.status === "draft" ? "is-draft" : ""}`}
            >
              <span>#{chip.name}</span>
              {!disabled && (
                <button
                  type="button"
                  aria-label={`移除标签 ${chip.name}`}
                  className="mh-tag-remove"
                  onClick={() => onChange(selected.filter((_, i) => i !== idx))}
                >
                  ×
                </button>
              )}
            </span>
          );
        })}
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
            placeholder={selected.length === 0 ? placeholder : "继续添加…"}
            className="mh-tag-input"
          />
        )}
      </div>

      {!disabled && open && totalOptions > 0 && (
        <div role="listbox" className="mh-dropdown">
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
                className={`mh-dropdown-item ${active ? "is-active" : ""}`}
              >
                <div className="mh-row" style={{ minWidth: 0, gap: 5 }}>
                  <span className="mh-mono mh-truncate">
                    #
                    {matchedBy === "name" && trimmedQuery
                      ? highlightSubstring(tag.name, trimmedQuery, false)
                      : tag.name}
                  </span>
                  {showAliasHint && (
                    <span className="mh-alias-hint mh-truncate">
                      ({highlightSubstring(matchedAliases[0], trimmedQuery, true)})
                    </span>
                  )}
                </div>
                <span className="mh-pill">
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
              className={`mh-dropdown-item is-create ${
                activeIndex === suggestions.length ? "is-active" : ""
              }`}
            >
              <span className="mh-row" style={{ gap: 5 }}>
                <Plus size={12} />
                <span>
                  新建草稿标签 <code className="mh-mono">#{trimmedQuery}</code>
                </span>
              </span>
            </button>
          )}
        </div>
      )}
    </div>
  );
}
