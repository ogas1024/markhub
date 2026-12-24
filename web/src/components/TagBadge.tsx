import { X } from "lucide-react";
import { tagPrimaryName, tagSecondaryName } from "../lib/format";
import type { TagDTO, TagDisplayMode } from "../lib/types";

export function TagBadge({
  tag,
  displayMode = "en",
  onClick,
  onRemove,
  compact = false,
}: {
  tag: Pick<TagDTO, "id" | "name_en" | "name_zh" | "status" | "aliases">;
  displayMode?: TagDisplayMode;
  onClick?: () => void;
  onRemove?: () => void;
  compact?: boolean;
}) {
  const primary = tagPrimaryName(tag, displayMode);
  const secondary = tagSecondaryName(tag, displayMode);
  const isDraft = tag.status === "draft";
  const aliases = tag.aliases && tag.aliases.length > 0 ? ` · 别名: ${tag.aliases.join(", ")}` : "";
  const titleText = [
    secondary ? `${primary} (${secondary})` : primary,
    isDraft ? "草稿标签" : "正式标签",
  ].join(" · ") + aliases;

  const baseClass = isDraft
    ? "border-dashed border-amber-400/80 bg-amber-50/60 text-amber-900 dark:border-amber-700/80 dark:bg-amber-950/30 dark:text-amber-200"
    : "border-zinc-200 bg-zinc-100/80 text-zinc-700 dark:border-zinc-700/80 dark:bg-zinc-800/70 dark:text-zinc-200";

  const sizeClass = compact ? "px-1.5 py-0 text-[11px] leading-5" : "px-2 py-0.5 text-[11px]";

  return (
    <span
      title={titleText}
      className={`inline-flex max-w-full items-center gap-1 rounded-md border font-mono ${baseClass} ${sizeClass}`}
    >
      {onClick ? (
        <button
          type="button"
          onClick={(e) => {
            e.stopPropagation();
            onClick();
          }}
          className="truncate text-left hover:underline"
        >
          #{primary}
        </button>
      ) : (
        <span className="truncate">#{primary}</span>
      )}
      {onRemove && (
        <button
          type="button"
          aria-label={`移除标签 ${primary}`}
          onClick={(e) => {
            e.stopPropagation();
            onRemove();
          }}
          className="ml-0.5 rounded-xs p-0.5 text-zinc-400 transition hover:bg-zinc-200/70 hover:text-zinc-900 dark:hover:bg-zinc-700 dark:hover:text-zinc-100"
        >
          <X className="h-2.5 w-2.5" />
        </button>
      )}
    </span>
  );
}
