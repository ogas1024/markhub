export interface ParsedSharePayload {
  url: string;
  title: string;
  note: string;
  hasParams: boolean;
  missingUrl: boolean;
}

// Match http(s) URLs while stopping before whitespace, quotes, angle brackets,
// and fullwidth/CJK punctuation (e.g. ，。！？【】《》「」) common in mobile shares.
const HTTP_URL_RE = /https?:\/\/[^\s<>"'`\u3000-\u303F\uFF00-\uFFEF]+/i;
const SIMPLE_TRAILING_PUNCT = /[.,;:!?。，；：！？、》」』】"']+$/;

function trimExtractedURL(raw: string): string {
  let s = raw.trim();
  while (s.length > 0) {
    const trimmed = s.replace(SIMPLE_TRAILING_PUNCT, "");
    if (trimmed !== s) {
      s = trimmed;
      continue;
    }
    const last = s[s.length - 1];
    if (last === ")" || last === "]" || last === "}") {
      const open = last === ")" ? "(" : last === "]" ? "[" : "{";
      const opens = (s.match(new RegExp(`\\${open}`, "g")) ?? []).length;
      const closes = (s.match(new RegExp(`\\${last}`, "g")) ?? []).length;
      if (closes > opens) {
        s = s.slice(0, -1);
        continue;
      }
    }
    break;
  }
  return s;
}

function validateHTTPURL(raw: string): string {
  const cleaned = trimExtractedURL(raw);
  if (!cleaned) return "";
  try {
    const parsed = new URL(cleaned);
    if ((parsed.protocol === "http:" || parsed.protocol === "https:") && parsed.host) {
      return parsed.toString();
    }
    return "";
  } catch {
    return "";
  }
}

function extractFirstURL(raw: string): { url: string; matchedRaw: string } | null {
  const m = raw.match(HTTP_URL_RE);
  if (!m) return null;
  const candidate = trimExtractedURL(m[0]);
  const valid = validateHTTPURL(candidate);
  if (!valid) return null;
  return { url: valid, matchedRaw: candidate };
}

/**
 * Parses Web Share Target query params (?url=...&title=...&text=...).
 * Many Android/mobile apps embed the shared URL inside `text` alongside commentary
 * (e.g. "推荐这个教程 https://b23.tv/abc1234 重点看P2"); this extracts the URL and
 * preserves any extra commentary as the initial `note`.
 */
export function parseShareTarget(search: string): ParsedSharePayload {
  const params = new URLSearchParams(search);
  const rawUrl = (params.get("url") ?? "").trim();
  const rawTitle = (params.get("title") ?? "").trim();
  const rawText = (params.get("text") ?? "").trim();

  const hasParams = Boolean(rawUrl || rawTitle || rawText);
  if (!hasParams) {
    return { url: "", title: "", note: "", hasParams: false, missingUrl: false };
  }

  let resolvedUrl = validateHTTPURL(rawUrl);
  let remainingText = rawText;

  if (!resolvedUrl && rawText) {
    const found = extractFirstURL(rawText);
    if (found) {
      resolvedUrl = found.url;
      remainingText = rawText.replace(found.matchedRaw, "").trim();
    }
  }

  if (!resolvedUrl && rawTitle) {
    const found = extractFirstURL(rawTitle);
    if (found) {
      resolvedUrl = found.url;
    }
  }

  // Avoid duplicating the raw URL into title or note.
  let cleanTitle = rawTitle;
  if (resolvedUrl && cleanTitle && validateHTTPURL(cleanTitle) === resolvedUrl) {
    cleanTitle = "";
  }

  let cleanNote = remainingText;
  if (resolvedUrl && cleanNote && validateHTTPURL(cleanNote) === resolvedUrl) {
    cleanNote = "";
  }
  if (cleanNote && cleanTitle && cleanNote === cleanTitle) {
    cleanNote = "";
  }
  // Collapse extraneous spaces left when stripping an embedded URL.
  cleanNote = cleanNote.replace(/[ \t]{2,}/g, " ").trim();

  return {
    url: resolvedUrl,
    title: cleanTitle,
    note: cleanNote,
    hasParams: true,
    missingUrl: !resolvedUrl,
  };
}
