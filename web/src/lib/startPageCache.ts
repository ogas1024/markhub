import type { StartPageViewOutput } from "./types";

const START_VIEW_CACHE_PREFIX = "mh_start_view_v1:";
const START_LAST_PRESET_KEY = "mh_start_preset_v1";

const UNSAFE_CSS_PATTERNS = [
  "</style",
  "@import",
  "javascript:",
  "vbscript:",
  "expression(",
  "-moz-binding",
  "behavior:",
];

export function readLastStartPresetId(): string {
  try {
    return window.localStorage.getItem(START_LAST_PRESET_KEY) ?? "";
  } catch {
    return "";
  }
}

export function writeLastStartPresetId(presetId: string): void {
  try {
    if (presetId) {
      window.localStorage.setItem(START_LAST_PRESET_KEY, presetId);
    }
  } catch {
    // Ignore storage quota or private-mode errors.
  }
}

export function readCachedStartPageView(presetId?: string): StartPageViewOutput | undefined {
  try {
    const key = START_VIEW_CACHE_PREFIX + (presetId || "__default__");
    const raw = window.localStorage.getItem(key);
    if (!raw) return undefined;
    const parsed = JSON.parse(raw) as StartPageViewOutput;
    if (!parsed || !parsed.config || !parsed.active_preset) {
      return undefined;
    }
    return parsed;
  } catch {
    return undefined;
  }
}

export function writeCachedStartPageView(
  view: StartPageViewOutput,
  requestedPresetId?: string,
): void {
  try {
    const serialized = JSON.stringify(view);
    const activeId = view.active_preset.id;
    window.localStorage.setItem(START_VIEW_CACHE_PREFIX + activeId, serialized);
    if (!requestedPresetId || activeId === view.config.default_preset_id) {
      window.localStorage.setItem(START_VIEW_CACHE_PREFIX + "__default__", serialized);
    }
  } catch {
    // Ignore storage quota or private-mode errors.
  }
}

export function clearStartPageCache(): void {
  try {
    window.localStorage.removeItem(START_LAST_PRESET_KEY);
    const toRemove: string[] = [];
    for (let i = 0; i < window.localStorage.length; i++) {
      const k = window.localStorage.key(i);
      if (k && k.startsWith(START_VIEW_CACHE_PREFIX)) {
        toRemove.push(k);
      }
    }
    for (const k of toRemove) {
      window.localStorage.removeItem(k);
    }
  } catch {
    // Ignore storage errors.
  }
}

export function isStartPageCSSSafe(css: string): boolean {
  if (!css) return true;
  if (css.includes("\0")) return false;
  const lower = css.toLowerCase();
  const compact = lower.replace(/[\s\f\r\n\t]+/g, "");
  return !UNSAFE_CSS_PATTERNS.some(
    (pat) => lower.includes(pat) || compact.includes(pat),
  );
}

export function sanitizeStartPageCSS(css: string | undefined): string {
  const trimmed = (css ?? "").trim();
  if (!trimmed) return "";
  return isStartPageCSSSafe(trimmed) ? trimmed : "";
}

export function classifyStartLink(rawUrl: string): {
  kind: "internal" | "external" | "invalid";
  href?: string;
} {
  const u = rawUrl.trim();
  if (!u || /[\r\n\t]/.test(u)) return { kind: "invalid" };
  if (u.startsWith("/")) {
    if (u.startsWith("//")) return { kind: "invalid" };
    return { kind: "internal", href: u };
  }
  try {
    const parsed = new URL(u);
    if ((parsed.protocol === "http:" || parsed.protocol === "https:") && parsed.host) {
      return { kind: "external", href: parsed.toString() };
    }
    return { kind: "invalid" };
  } catch {
    return { kind: "invalid" };
  }
}
