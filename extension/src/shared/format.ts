import type { TagDTO } from "./types";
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

export interface RankedTagMatch {
  tier: number;
  quality: number;
  matchedBy: "name" | "alias";
  matchedAliases: string[];
}

/**
 * Mirrors Web TagInput & Go core autocomplete priority:
 * formal (direct name) -> formal (alias) -> draft (alias) -> draft (name).
 */
export function rankTagCandidate(tag: TagDTO, lowerQuery: string): RankedTagMatch | null {
  const scoreStr = (hay: string): number => {
    if (!hay) return 99;
    if (hay === lowerQuery) return 0;
    if (hay.startsWith(lowerQuery)) return 1;
    if (hay.includes(lowerQuery)) return 2;
    return 99;
  };

  const nameQuality = scoreStr(tag.name.toLowerCase());
  const aliasHits: Array<{ alias: string; quality: number; idx: number }> = [];
  for (let idx = 0; idx < (tag.aliases ?? []).length; idx++) {
    const alias = tag.aliases[idx];
    const q = scoreStr(alias.toLowerCase());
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

export function formatSyncTimestamp(iso: string | null): string {
  if (!iso) return "尚未同步";
  const date = new Date(iso);
  if (Number.isNaN(date.getTime())) return "尚未同步";
  const pad = (n: number) => String(n).padStart(2, "0");
  return `${date.getFullYear()}-${pad(date.getMonth() + 1)}-${pad(date.getDate())} ${pad(date.getHours())}:${pad(date.getMinutes())}`;
}
