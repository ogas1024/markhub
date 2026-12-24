import type { TagDTO, TagDisplayMode } from "./types";
import type { ItemKind } from "./urlnorm";

export function platformLabel(platform: string): string {
  switch (platform) {
    case "bilibili":
      return "B 站";
    case "youtube":
      return "YouTube";
    case "github":
      return "GitHub";
    case "x":
      return "X";
    case "linuxdo":
      return "Linux.DO";
    case "nodeseek":
      return "NodeSeek";
    case "nga":
      return "NGA";
    case "reddit":
      return "Reddit";
    default:
      return "网页";
  }
}

export function kindLabel(kind: ItemKind): string {
  switch (kind) {
    case "video":
      return "视频";
    case "repo":
      return "仓库";
    case "account":
      return "主页";
    default:
      return "链接";
  }
}

export function tagPrimaryName(
  tag: Pick<TagDTO, "name_en" | "name_zh">,
  mode: TagDisplayMode,
): string {
  if (mode === "zh" && tag.name_zh) {
    return tag.name_zh;
  }
  return tag.name_en;
}

/**
 * Mirrors Web TagInput & Go core autocomplete priority:
 * formal (direct bilingual name) -> aliases -> draft.
 */
export function rankTagCandidate(
  tag: TagDTO,
  lowerQuery: string,
): { tier: number; quality: number; matchedBy: string } | null {
  const en = tag.name_en.toLowerCase();
  const zh = (tag.name_zh ?? "").toLowerCase();
  const scoreStr = (hay: string): number => {
    if (!hay) return 99;
    if (hay === lowerQuery) return 0;
    if (hay.startsWith(lowerQuery)) return 1;
    if (hay.includes(lowerQuery)) return 2;
    return 99;
  };

  const enScore = scoreStr(en);
  const zhScore = scoreStr(zh);
  const directQuality = Math.min(enScore, zhScore);
  const directField = enScore <= zhScore ? "name_en" : "name_zh";

  let aliasQuality = 99;
  for (const a of tag.aliases ?? []) {
    aliasQuality = Math.min(aliasQuality, scoreStr(a.toLowerCase()));
  }

  if (directQuality === 99 && aliasQuality === 99) return null;

  if (tag.status === "formal") {
    if (directQuality < 99) return { tier: 0, quality: directQuality, matchedBy: directField };
    return { tier: 1, quality: aliasQuality, matchedBy: "alias" };
  }
  if (aliasQuality < 99 && (directQuality === 99 || aliasQuality <= directQuality)) {
    return { tier: 2, quality: aliasQuality, matchedBy: "alias" };
  }
  return { tier: 3, quality: directQuality, matchedBy: directField };
}

export function formatSyncTimestamp(iso: string | null): string {
  if (!iso) return "尚未同步";
  const date = new Date(iso);
  if (Number.isNaN(date.getTime())) return "尚未同步";
  const pad = (n: number) => String(n).padStart(2, "0");
  return `${date.getFullYear()}-${pad(date.getMonth() + 1)}-${pad(date.getDate())} ${pad(date.getHours())}:${pad(date.getMinutes())}`;
}
