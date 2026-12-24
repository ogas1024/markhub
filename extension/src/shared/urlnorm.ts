import sharedRules from "../../../shared/url-rules.json";

export type ItemKind = "video" | "repo" | "account" | "link";

export interface URLRule {
  id: string;
  platform: string;
  kind: ItemKind;
  hosts: string[];
  path_regex?: string;
  extract?: string;
  query_id_param?: string;
  exclude_first_segment?: string[];
  canonical_template?: string;
  external_id_template?: string;
  preserve_hint_params?: string[];
  hint_groups?: Record<string, number>;
}

export interface URLRuleset {
  version: number;
  short_link_hosts?: string[];
  strip_query_params: string[];
  rules: URLRule[];
}

export interface NormalizeResult {
  normalizedUrl: string;
  canonicalKey: string;
  platform: string;
  kind: ItemKind;
  externalId: string;
  ruleId: string;
  hints: Record<string, string>;
  isShortLink: boolean;
}

const BILIBILI_TABLE =
  "FcwAPNKTMug3GV5Lj7EJnHpWsx4tb8haYeviqBz6rkCy12mUSDQX9RdoZf";
const BILIBILI_MAX_AID = 1n << 51n;
const BILIBILI_XOR_CODE = 23442827791579n;
const BILIBILI_BASE = 58n;

const YT_ID_RE = /^[0-9A-Za-z_-]{6,32}$/;
const YT_PATH_RE = /^\/(?:shorts|embed|live|v)\/([0-9A-Za-z_-]{6,32})(?:\/|$)/;
const TEMPLATE_VAR_RE = /\{([0-9A-Za-z_]+)(?:\|(lower))?\}/g;

export function avToBv(aid: bigint | number): string {
  const n = typeof aid === "bigint" ? aid : BigInt(aid);
  if (n <= 0n || n >= BILIBILI_MAX_AID) {
    throw new Error(`invalid bilibili aid: ${n.toString()}`);
  }
  const bytes = ["B", "V", "1", "0", "0", "0", "0", "0", "0", "0", "0", "0"];
  let idx = 11;
  let tmp = (BILIBILI_MAX_AID | n) ^ BILIBILI_XOR_CODE;
  while (tmp > 0n) {
    bytes[idx] = BILIBILI_TABLE[Number(tmp % BILIBILI_BASE)];
    tmp /= BILIBILI_BASE;
    idx--;
  }
  [bytes[3], bytes[9]] = [bytes[9], bytes[3]];
  [bytes[4], bytes[7]] = [bytes[7], bytes[4]];
  return bytes.join("");
}

function normalizeBilibiliVideoId(raw: string): string | null {
  if (raw.startsWith("BV")) {
    return raw;
  }
  const lower = raw.toLowerCase();
  if (lower.startsWith("av")) {
    const digits = lower.slice(2);
    if (!/^\d+$/.test(digits)) {
      return null;
    }
    try {
      return avToBv(BigInt(digits));
    } catch {
      return null;
    }
  }
  return null;
}

interface CompiledRule {
  rule: URLRule;
  hosts: Set<string>;
  excludeFirst: Set<string>;
  preserveHints: Set<string>;
  pathRe: RegExp | null;
}

interface StripPattern {
  prefix: boolean;
  value: string;
}

interface QueryPair {
  key: string;
  val: string;
}

export class URLNormalizer {
  private readonly shortLinkHosts: Set<string>;
  private readonly stripPatterns: StripPattern[];
  private readonly rules: CompiledRule[];

  constructor(ruleset: URLRuleset) {
    this.shortLinkHosts = new Set(
      (ruleset.short_link_hosts ?? []).map((h) => h.trim().toLowerCase()).filter(Boolean),
    );
    this.stripPatterns = ruleset.strip_query_params
      .map((p) => p.trim().toLowerCase())
      .filter(Boolean)
      .map((p) =>
        p.endsWith("*")
          ? { prefix: true, value: p.slice(0, -1) }
          : { prefix: false, value: p },
      );
    this.rules = ruleset.rules.map((rule) => ({
      rule,
      hosts: new Set(rule.hosts.map((h) => h.trim().toLowerCase())),
      excludeFirst: new Set(
        (rule.exclude_first_segment ?? []).map((s) => s.trim().toLowerCase()),
      ),
      preserveHints: new Set(
        (rule.preserve_hint_params ?? []).map((p) => p.trim().toLowerCase()),
      ),
      pathRe: rule.path_regex ? new RegExp(rule.path_regex) : null,
    }));
  }

  normalize(rawUrl: string): NormalizeResult {
    const trimmed = rawUrl.trim();
    if (!trimmed) {
      throw new Error("url is required");
    }
    if (!/^https?:\/\/[^/\s?#]+/i.test(trimmed)) {
      throw new Error("url must be http(s) with a non-empty host");
    }
    let parsed: URL;
    try {
      parsed = new URL(trimmed);
    } catch {
      throw new Error("invalid url");
    }
    const scheme = parsed.protocol.replace(/:$/, "").toLowerCase();
    if (scheme !== "http" && scheme !== "https") {
      throw new Error("url scheme must be http or https");
    }
    const host = parsed.hostname.toLowerCase();
    if (!host) {
      throw new Error("url host is required");
    }

    let port = parsed.port;
    if ((scheme === "http" && port === "80") || (scheme === "https" && port === "443")) {
      port = "";
    }
    const hostPort = port ? `${host}:${port}` : host;

    const rawPath = parsed.pathname || "/";
    let cleanPath = rawPath;
    if (cleanPath.length > 1) {
      cleanPath = cleanPath.replace(/\/+$/, "") || "/";
    }

    const rawQuery = parsed.search.startsWith("?") ? parsed.search.slice(1) : parsed.search;
    const origQuery = parseQueryPairs(rawQuery);

    let matched: CompiledRule | null = null;
    let matchedVars: Record<string, string> = {};
    for (const cr of this.rules) {
      const vars = matchRule(cr, host, rawPath, origQuery);
      if (vars !== null) {
        matched = cr;
        matchedVars = vars;
        break;
      }
    }

    const hints: Record<string, string> = {};
    const keptQuery: QueryPair[] = [];
    for (const qp of origQuery) {
      const lk = qp.key.toLowerCase();
      if (matched && matched.preserveHints.has(lk)) {
        if (qp.val !== "" && !(lk in hints)) {
          hints[lk] = qp.val;
        }
        keptQuery.push(qp);
        continue;
      }
      if (this.shouldStripParam(lk)) {
        continue;
      }
      keptQuery.push(qp);
    }

    if (matched?.rule.hint_groups) {
      for (const [name, idx] of Object.entries(matched.rule.hint_groups)) {
        const val = matchedVars[String(idx)];
        if (val) {
          hints[name] = val;
        }
      }
    }

    keptQuery.sort((a, b) => {
      if (a.key < b.key) return -1;
      if (a.key > b.key) return 1;
      if (a.val < b.val) return -1;
      if (a.val > b.val) return 1;
      return 0;
    });

    const encodedQuery = encodeQueryPairs(keptQuery);
    const normalizedUrl = encodedQuery
      ? `${scheme}://${hostPort}${cleanPath}?${encodedQuery}`
      : `${scheme}://${hostPort}${cleanPath}`;
    const fallbackCanonical = encodedQuery
      ? `url:${hostPort}${cleanPath}?${encodedQuery}`
      : `url:${hostPort}${cleanPath}`;

    if (matched) {
      return {
        normalizedUrl,
        canonicalKey: matched.rule.canonical_template
          ? renderTemplate(matched.rule.canonical_template, matchedVars)
          : fallbackCanonical,
        platform: matched.rule.platform,
        kind: matched.rule.kind,
        externalId: matched.rule.external_id_template
          ? renderTemplate(matched.rule.external_id_template, matchedVars)
          : "",
        ruleId: matched.rule.id,
        hints,
        isShortLink: false,
      };
    }

    return {
      normalizedUrl,
      canonicalKey: fallbackCanonical,
      platform: "web",
      kind: "link",
      externalId: "",
      ruleId: "",
      hints,
      isShortLink: this.shortLinkHosts.has(host),
    };
  }

  private shouldStripParam(lowerKey: string): boolean {
    for (const pat of this.stripPatterns) {
      if (pat.prefix) {
        if (lowerKey.startsWith(pat.value)) return true;
      } else if (lowerKey === pat.value) {
        return true;
      }
    }
    return false;
  }
}

function matchRule(
  cr: CompiledRule,
  host: string,
  rawPath: string,
  query: QueryPair[],
): Record<string, string> | null {
  if (!cr.hosts.has(host)) {
    return null;
  }
  if (cr.excludeFirst.size > 0) {
    const seg = firstPathSegment(rawPath).toLowerCase();
    if (cr.excludeFirst.has(seg)) {
      return null;
    }
  }

  const vars: Record<string, string> = {};
  if (cr.rule.extract === "youtube_video_id") {
    const id = extractYouTubeVideoId(host, rawPath, query);
    if (!id) return null;
    vars.id = id;
    return vars;
  }
  if (cr.rule.query_id_param) {
    const val = firstQueryValue(query, cr.rule.query_id_param);
    if (!val) return null;
    vars[cr.rule.query_id_param] = val;
    return vars;
  }
  if (cr.pathRe) {
    const m = cr.pathRe.exec(rawPath);
    if (!m) return null;
    for (let i = 1; i < m.length; i++) {
      vars[String(i)] = m[i] ?? "";
    }
    if (cr.rule.platform === "bilibili" && cr.rule.kind === "video" && vars["1"]) {
      const bvid = normalizeBilibiliVideoId(vars["1"]);
      if (!bvid) return null;
      vars.bvid = bvid;
    }
    return vars;
  }
  return vars;
}

function firstPathSegment(p: string): string {
  const trimmed = p.startsWith("/") ? p.slice(1) : p;
  const idx = trimmed.indexOf("/");
  return idx >= 0 ? trimmed.slice(0, idx) : trimmed;
}

function extractYouTubeVideoId(host: string, rawPath: string, query: QueryPair[]): string {
  if (host === "youtu.be") {
    const seg = firstPathSegment(rawPath);
    return YT_ID_RE.test(seg) ? seg : "";
  }
  const clean = rawPath.replace(/\/+$/, "");
  if (clean === "/watch") {
    const v = firstQueryValue(query, "v");
    return YT_ID_RE.test(v) ? v : "";
  }
  const m = YT_PATH_RE.exec(rawPath);
  return m && m[1] ? m[1] : "";
}

function renderTemplate(tmpl: string, vars: Record<string, string>): string {
  return tmpl.replace(TEMPLATE_VAR_RE, (_full, name: string, mod?: string) => {
    const val = vars[name] ?? "";
    return mod === "lower" ? val.toLowerCase() : val;
  });
}

function parseQueryPairs(rawQuery: string): QueryPair[] {
  if (!rawQuery) return [];
  const out: QueryPair[] = [];
  for (const part of rawQuery.split("&")) {
    if (!part) continue;
    const eq = part.indexOf("=");
    const rawK = eq >= 0 ? part.slice(0, eq) : part;
    const rawV = eq >= 0 ? part.slice(eq + 1) : "";
    out.push({
      key: decodeQueryComponent(rawK),
      val: eq >= 0 ? decodeQueryComponent(rawV) : "",
    });
  }
  return out;
}

function decodeQueryComponent(raw: string): string {
  try {
    return decodeURIComponent(raw.replace(/\+/g, " "));
  } catch {
    return raw;
  }
}

function firstQueryValue(pairs: QueryPair[], key: string): string {
  for (const p of pairs) {
    if (p.key === key && p.val !== "") {
      return p.val;
    }
  }
  return "";
}

function encodeQueryPairs(pairs: QueryPair[]): string {
  return pairs
    .map((p) => `${encodeRFC3986(p.key)}=${encodeRFC3986(p.val)}`)
    .join("&");
}

function encodeRFC3986(s: string): string {
  return encodeURIComponent(s).replace(/[!'()*]/g, (c) =>
    `%${c.charCodeAt(0).toString(16).toUpperCase().padStart(2, "0")}`,
  );
}

/**
 * Mirrors Go urlnorm.FormatHintNote identically so client-side duplicate hint previews
 * match server-side note appends character-for-character.
 */
export function formatHintNote(hints: Record<string, string>, normalizedUrl = ""): string {
  const keys = Object.keys(hints);
  if (keys.length === 0) return "";
  const priority = ["p", "t", "floor"];
  const seen = new Set<string>();
  const parts: string[] = [];

  const appendPart = (k: string) => {
    const v = hints[k];
    if (!v) return;
    seen.add(k);
    if (k === "p") {
      parts.push(`P${v}`);
    } else if (k === "t") {
      parts.push(`t=${v}`);
    } else if (k === "floor") {
      parts.push(`#${v}`);
    } else {
      parts.push(`${k}=${v}`);
    }
  };

  for (const k of priority) {
    appendPart(k);
  }
  const extras = keys.filter((k) => !seen.has(k)).sort();
  for (const k of extras) {
    appendPart(k);
  }
  if (parts.length === 0) return "";
  return normalizedUrl ? `${parts.join(" · ")} (${normalizedUrl})` : parts.join(" · ");
}

export function isSupportedHttpUrl(rawUrl: string | undefined | null): boolean {
  if (!rawUrl) return false;
  return /^https?:\/\/[^/\s?#]+/i.test(rawUrl.trim());
}

export const defaultNormalizer = new URLNormalizer(sharedRules as URLRuleset);

export function normalizeUrl(rawUrl: string): NormalizeResult {
  return defaultNormalizer.normalize(rawUrl);
}
