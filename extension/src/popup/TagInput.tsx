import { useMemo, useState, type KeyboardEvent } from "react";
import { Plus } from "lucide-react";
import { rankTagCandidate, tagPrimaryName } from "../shared/format";
import type { TagDTO, TagDisplayMode } from "../shared/types";

export interface SelectedTagChip {
  id?: string;
  name_en: string;
  name_zh: string;
  status: "formal" | "draft";
  aliases: string[];
}

export function TagInput({
  allTags,
  selected,
  onChange,
  displayMode = "en",
  placeholder = "搜中/英文或别名，回车建草稿…",
  inputId,
  disabled = false,
}: {
  allTags: TagDTO[];
  selected: SelectedTagChip[];
  onChange: (next: SelectedTagChip[]) => void;
  displayMode?: TagDisplayMode;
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
    () => new Set(selected.map((s) => s.name_en.toLowerCase())),
    [selected],
  );

  const suggestions = useMemo(() => {
    const q = query.trim().toLowerCase();
    const available = allTags.filter(
      (t) => !selectedIds.has(t.id) && !selectedNames.has(t.name_en.toLowerCase()),
    );
    if (!q) {
      return [...available]
        .sort((a, b) => {
          if (a.status !== b.status) return a.status === "formal" ? -1 : 1;
          return (b.total_item_count ?? 0) - (a.total_item_count ?? 0);
        })
        .slice(0, 8)
        .map((tag) => ({ tag, matchedBy: "" }));
    }

    const ranked: Array<{ tag: TagDTO; tier: number; quality: number; matchedBy: string }> = [];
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
        t.name_en.toLowerCase() === lower ||
        (t.name_zh ?? "").toLowerCase() === lower ||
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
        name_en: tag.name_en,
        name_zh: tag.name_zh ?? "",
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
        name_en: clean,
        name_zh: "",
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
          const primary = tagPrimaryName(chip, displayMode);
          const tooltip = chip.name_zh && chip.name_zh !== primary
            ? `${chip.name_en} · ${chip.name_zh}`
            : chip.name_en;
          return (
            <span
              key={chip.id ?? `${chip.name_en}-${idx}`}
              title={tooltip}
              className={`mh-tag-chip mh-mono ${chip.status === "draft" ? "is-draft" : ""}`}
            >
              <span>#{primary}</span>
              {!disabled && (
                <button
                  type="button"
                  aria-label={`移除标签 ${primary}`}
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
          {suggestions.map(({ tag, matchedBy }, idx) => {
            const active = idx === activeIndex;
            const primary = tagPrimaryName(tag, displayMode);
            const secondary =
              displayMode === "en"
                ? tag.name_zh && tag.name_zh !== tag.name_en
                  ? tag.name_zh
                  : ""
                : tag.name_en !== primary
                  ? tag.name_en
                  : "";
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
                <div style={{ minWidth: 0 }}>
                  <div className="mh-row" style={{ gap: 6 }}>
                    <span className="mh-mono mh-truncate">{primary}</span>
                    {secondary && <span className="mh-muted mh-truncate">{secondary}</span>}
                  </div>
                  {matchedBy === "alias" && tag.aliases.length > 0 && (
                    <div className="mh-muted mh-truncate">别名：{tag.aliases.join(", ")}</div>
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
