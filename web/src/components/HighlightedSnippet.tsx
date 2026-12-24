import type { ReactNode } from "react";
import { MATCH_FIELD_LABELS } from "../lib/format";
import type { SearchMatchDTO, TextRangeDTO } from "../lib/types";

function renderHighlightedRunes(snippet: string, ranges?: TextRangeDTO[] | null): ReactNode {
  if (!ranges || ranges.length === 0) {
    return snippet;
  }
  const runes = Array.from(snippet);
  const sorted = [...ranges]
    .filter((r) => r.end > r.start && r.start < runes.length)
    .sort((a, b) => a.start - b.start);

  if (sorted.length === 0) {
    return snippet;
  }

  const out: ReactNode[] = [];
  let cursor = 0;

  for (let idx = 0; idx < sorted.length; idx++) {
    const start = Math.max(cursor, Math.min(sorted[idx].start, runes.length));
    const end = Math.max(start, Math.min(sorted[idx].end, runes.length));
    if (start > cursor) {
      out.push(runes.slice(cursor, start).join(""));
    }
    if (end > start) {
      out.push(
        <mark
          key={idx}
          className="rounded-xs bg-amber-200/80 px-0.5 text-zinc-950 dark:bg-amber-500/30 dark:text-amber-100"
        >
          {runes.slice(start, end).join("")}
        </mark>,
      );
    }
    cursor = Math.max(cursor, end);
  }

  if (cursor < runes.length) {
    out.push(runes.slice(cursor).join(""));
  }
  return out;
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
          <span className="min-w-0 break-words line-clamp-2">
            {renderHighlightedRunes(m.snippet, m.ranges)}
          </span>
        </div>
      ))}
    </div>
  );
}
