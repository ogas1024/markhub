import type { ReactNode } from "react";
import { MATCH_FIELD_LABELS } from "../lib/format";
import type { SearchMatchDTO, TextRangeDTO } from "../lib/types";

const PRIMARY_MARK_CLASS =
  "rounded-xs bg-amber-200/80 px-0.5 text-zinc-950 dark:bg-amber-500/30 dark:text-amber-100";
const SUBTLE_ALIAS_MARK_CLASS =
  "rounded-xs bg-zinc-200/90 px-0.5 text-zinc-700 dark:bg-zinc-700/70 dark:text-zinc-200";

function renderHighlightedSlice(
  runes: string[],
  sliceStart: number,
  sliceEnd: number,
  ranges: TextRangeDTO[] | null | undefined,
  markClass: string,
): ReactNode {
  if (!ranges || ranges.length === 0) {
    return runes.slice(sliceStart, sliceEnd).join("");
  }
  const sorted = [...ranges]
    .filter((r) => r.end > sliceStart && r.start < sliceEnd && r.end > r.start)
    .sort((a, b) => a.start - b.start);

  if (sorted.length === 0) {
    return runes.slice(sliceStart, sliceEnd).join("");
  }

  const out: ReactNode[] = [];
  let cursor = sliceStart;

  for (let idx = 0; idx < sorted.length; idx++) {
    const start = Math.max(cursor, Math.min(sorted[idx].start, sliceEnd));
    const end = Math.max(start, Math.min(sorted[idx].end, sliceEnd));
    if (start > cursor) {
      out.push(runes.slice(cursor, start).join(""));
    }
    if (end > start) {
      out.push(
        <mark key={idx} className={markClass}>
          {runes.slice(start, end).join("")}
        </mark>,
      );
    }
    cursor = Math.max(cursor, end);
  }

  if (cursor < sliceEnd) {
    out.push(runes.slice(cursor, sliceEnd).join(""));
  }
  return out;
}

function renderMatchContent(m: SearchMatchDTO): ReactNode {
  const runes = Array.from(m.snippet);
  if (m.field === "tag_alias" && m.snippet.endsWith(")")) {
    const openIdx = m.snippet.lastIndexOf(" (");
    if (openIdx > 0) {
      const splitRune = Array.from(m.snippet.slice(0, openIdx)).length;
      return (
        <>
          <span className="text-zinc-800 dark:text-zinc-200">
            {runes.slice(0, splitRune).join("")}
          </span>
          <span className="text-zinc-400 dark:text-zinc-500">
            {renderHighlightedSlice(runes, splitRune, runes.length, m.ranges, SUBTLE_ALIAS_MARK_CLASS)}
          </span>
        </>
      );
    }
    return (
      <span className="text-zinc-500 dark:text-zinc-400">
        {renderHighlightedSlice(runes, 0, runes.length, m.ranges, SUBTLE_ALIAS_MARK_CLASS)}
      </span>
    );
  }
  return renderHighlightedSlice(runes, 0, runes.length, m.ranges, PRIMARY_MARK_CLASS);
}

export function HighlightedMatches({
  matches,
  maxItems = 2,
}: {
  matches?: SearchMatchDTO[] | null;
  maxItems?: number;
}) {
  if (!matches || matches.length === 0) {
    return null;
  }
  const visible = matches.slice(0, maxItems);
  return (
    <div className="mt-1.5 space-y-1">
      {visible.map((m, idx) => (
        <div
          key={`${m.field}-${idx}`}
          className="flex items-start gap-1.5 text-[11px] leading-relaxed text-zinc-600 dark:text-zinc-400"
        >
          <span className="mt-0.5 shrink-0 rounded border border-zinc-200 bg-zinc-100 px-1 py-0 text-[10px] font-medium text-zinc-600 dark:border-zinc-700 dark:bg-zinc-800/80 dark:text-zinc-300">
            命中：{MATCH_FIELD_LABELS[m.field] ?? m.field}
          </span>
          <span className="min-w-0 break-words line-clamp-2">{renderMatchContent(m)}</span>
        </div>
      ))}
    </div>
  );
}
