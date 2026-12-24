import type { PageMetadata } from "../shared/types";

function readMetaContent(doc: Document, selectors: string[]): string {
  for (const selector of selectors) {
    const el = doc.querySelector(selector);
    const content = el?.getAttribute("content")?.trim();
    if (content) return content;
  }
  return "";
}

function normalizeThumbnailUrl(raw: string, baseUrl: string): string {
  const s = raw.trim();
  if (!s) return "";
  if (s.startsWith("//")) return `https:${s}`;
  try {
    const parsed = new URL(s, baseUrl);
    if (parsed.protocol === "http:" || parsed.protocol === "https:") {
      return parsed.toString();
    }
  } catch {
    // ignore malformed image URLs
  }
  return "";
}

function isHostOrSubdomain(host: string, domain: string): boolean {
  return host === domain || host.endsWith(`.${domain}`);
}

function cleanPageTitle(rawTitle: string, hostname: string): string {
  let title = rawTitle.trim();
  const host = hostname.toLowerCase();
  if (isHostOrSubdomain(host, "bilibili.com")) {
    title = title.replace(/_哔哩哔哩_bilibili$/i, "").trim();
  } else if (isHostOrSubdomain(host, "youtube.com")) {
    title = title.replace(/^\(\d+\)\s*/, "").replace(/\s*-\s*YouTube$/i, "").trim();
  }
  return title || rawTitle.trim();
}

/**
 * Extracts lightweight metadata purely from the current active tab DOM.
 * Never makes any network calls and never touches cookies.
 */
export function extractPageMetadata(doc: Document, href: string): PageMetadata {
  let hostname = "";
  try {
    hostname = new URL(href).hostname;
  } catch {
    hostname = "";
  }

  const ogTitle = readMetaContent(doc, [
    'meta[property="og:title"]',
    'meta[name="twitter:title"]',
  ]);
  const title = cleanPageTitle(doc.title || ogTitle || href, hostname);

  const description = readMetaContent(doc, [
    'meta[name="description"]',
    'meta[property="og:description"]',
    'meta[name="twitter:description"]',
  ]).slice(0, 1000);

  const rawImage = readMetaContent(doc, [
    'meta[property="og:image"]',
    'meta[name="twitter:image"]',
    'meta[itemprop="image"]',
  ]);
  const thumbnailUrl = normalizeThumbnailUrl(rawImage, href);

  return {
    url: href,
    title,
    description,
    thumbnailUrl,
  };
}
