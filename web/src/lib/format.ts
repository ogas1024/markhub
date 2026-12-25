import type {
  DiffFolderNodeDTO,
  FolderDTO,
  FolderTreeNodeDTO,
  ItemKind,
  SearchMatchDTO,
  SmartListTreeNodeDTO,
} from "./types";

export const PLATFORM_LABELS: Record<string, string> = {
  bilibili: "B 站",
  github: "GitHub",
  youtube: "YouTube",
  x: "X",
  linuxdo: "Linux.DO",
  nodeseek: "NodeSeek",
  nga: "NGA",
  reddit: "Reddit",
  web: "网页",
};

export const KIND_LABELS: Record<ItemKind, string> = {
  video: "视频",
  repo: "仓库",
  account: "账号",
  link: "链接",
};

export const MATCH_FIELD_LABELS: Record<SearchMatchDTO["field"], string> = {
  title: "标题",
  tags: "标签",
  tag_alias: "标签别名",
  note: "笔记",
  keywords: "关键词",
  readme: "README",
  meta: "元数据",
  ai_summary: "AI 摘要",
  url: "URL",
};

export function platformLabel(platform: string): string {
  return PLATFORM_LABELS[platform] ?? platform;
}

export function kindLabel(kind: ItemKind): string {
  return KIND_LABELS[kind] ?? kind;
}

export function formatRelativeDate(iso?: string | null): string {
  if (!iso) return "—";
  const d = new Date(iso);
  if (Number.isNaN(d.getTime())) return iso;
  const now = Date.now();
  const diffMs = now - d.getTime();
  const diffMin = Math.floor(diffMs / 60_000);
  if (diffMin >= 0 && diffMin < 1) return "刚刚";
  if (diffMin >= 1 && diffMin < 60) return `${diffMin} 分钟前`;
  const diffHr = Math.floor(diffMin / 60);
  if (diffHr >= 1 && diffHr < 24) return `${diffHr} 小时前`;
  const diffDay = Math.floor(diffHr / 24);
  if (diffDay >= 1 && diffDay < 14) return `${diffDay} 天前`;
  return formatDateShort(iso);
}

export function formatDateShort(iso?: string | null): string {
  if (!iso) return "—";
  const d = new Date(iso);
  if (Number.isNaN(d.getTime())) return iso;
  const y = d.getFullYear();
  const m = String(d.getMonth() + 1).padStart(2, "0");
  const day = String(d.getDate()).padStart(2, "0");
  return `${y}-${m}-${day}`;
}

export function formatDateTime(iso?: string | null): string {
  if (!iso) return "—";
  const d = new Date(iso);
  if (Number.isNaN(d.getTime())) return iso;
  const y = d.getFullYear();
  const m = String(d.getMonth() + 1).padStart(2, "0");
  const day = String(d.getDate()).padStart(2, "0");
  const hh = String(d.getHours()).padStart(2, "0");
  const mm = String(d.getMinutes()).padStart(2, "0");
  return `${y}-${m}-${day} ${hh}:${mm}`;
}

export function formatDuration(seconds: unknown): string {
  const num = typeof seconds === "number" ? seconds : Number(seconds);
  if (!Number.isFinite(num) || num <= 0) return "";
  const total = Math.floor(num);
  const h = Math.floor(total / 3600);
  const m = Math.floor((total % 3600) / 60);
  const s = total % 60;
  if (h > 0) {
    return `${h}:${String(m).padStart(2, "0")}:${String(s).padStart(2, "0")}`;
  }
  return `${m}:${String(s).padStart(2, "0")}`;
}

export function formatBytes(bytes?: number | null): string {
  if (!bytes || bytes <= 0) return "0 B";
  const units = ["B", "KB", "MB", "GB"];
  let idx = 0;
  let val = bytes;
  while (val >= 1024 && idx < units.length - 1) {
    val /= 1024;
    idx++;
  }
  return `${val < 10 && idx > 0 ? val.toFixed(1) : Math.round(val)} ${units[idx]}`;
}

export function formatCompactNumber(value: unknown): string {
  const num = typeof value === "number" ? value : Number(value);
  if (!Number.isFinite(num)) return "—";
  if (num >= 10000) return `${(num / 1000).toFixed(1)}k`;
  if (num >= 1000) return `${(num / 1000).toFixed(1)}k`;
  return String(num);
}

export function extractDomain(rawUrl: string): string {
  try {
    return new URL(rawUrl).hostname.replace(/^www\./, "");
  } catch {
    return rawUrl;
  }
}

export function formatDisplayUrl(rawUrl: string): string {
  const trimmed = rawUrl.trim();
  if (!trimmed) return "";
  try {
    const u = new URL(trimmed);
    if (u.protocol !== "http:" && u.protocol !== "https:") {
      return trimmed;
    }
    const host = u.host.replace(/^www\./i, "");
    let pathname = u.pathname;
    try {
      pathname = decodeURI(pathname);
    } catch {
      // keep raw pathname when percent-encoding is malformed
    }
    const cleanPath = pathname.replace(/\/+$/, "");
    return `${host}${cleanPath}${u.search}`;
  } catch {
    return trimmed
      .replace(/^https?:\/\//i, "")
      .replace(/^www\./i, "")
      .replace(/\/+$/, "");
  }
}

export function safeExternalHref(rawUrl: string): string | undefined {
  try {
    const u = new URL(rawUrl);
    if (u.protocol === "http:" || u.protocol === "https:") {
      return u.toString();
    }
    return undefined;
  } catch {
    return undefined;
  }
}

export interface FlatFolderOption {
  id: string;
  name: string;
  path: string;
  depth: number;
  isPrivate: boolean;
}

export function flattenFolderTree(
  nodes: FolderTreeNodeDTO[] | null | undefined,
  parentPath = "",
  depth = 0,
  parentPrivate = false,
): FlatFolderOption[] {
  if (!nodes || nodes.length === 0) return [];
  const out: FlatFolderOption[] = [];
  for (const n of nodes) {
    const path = parentPath ? `${parentPath} / ${n.name}` : n.name;
    const isPrivate = parentPrivate || n.is_private;
    out.push({ id: n.id, name: n.name, path, depth, isPrivate });
    if (n.children && n.children.length > 0) {
      out.push(...flattenFolderTree(n.children, path, depth + 1, isPrivate));
    }
  }
  return out;
}

export interface FlatSmartListOption {
  id: string;
  name: string;
  path: string;
  depth: number;
  parentId?: string;
}

export function flattenSmartListTree(
  nodes: SmartListTreeNodeDTO[] | null | undefined,
  parentPath = "",
  depth = 0,
): FlatSmartListOption[] {
  if (!nodes || nodes.length === 0) return [];
  const out: FlatSmartListOption[] = [];
  for (const n of nodes) {
    const path = parentPath ? `${parentPath} / ${n.name}` : n.name;
    out.push({ id: n.id, name: n.name, path, depth, parentId: n.parent_id });
    if (n.children && n.children.length > 0) {
      out.push(...flattenSmartListTree(n.children, path, depth + 1));
    }
  }
  return out;
}

export function computeDiffSubtreeCount(node: DiffFolderNodeDTO): number {
  const direct = node.item_count ?? 0;
  const children = node.children ?? [];
  return children.reduce((sum, child) => sum + computeDiffSubtreeCount(child), direct);
}

export function buildFolderPathMap(folders: FolderDTO[] | null | undefined): Map<string, string> {
  const byId = new Map<string, FolderDTO>();
  for (const f of folders ?? []) {
    byId.set(f.id, f);
  }
  const cache = new Map<string, string>();
  const resolve = (id: string, seen = new Set<string>()): string => {
    const cached = cache.get(id);
    if (cached) return cached;
    const f = byId.get(id);
    if (!f) return "";
    if (!f.parent_id || seen.has(f.parent_id)) {
      cache.set(id, f.name);
      return f.name;
    }
    seen.add(id);
    const parent = resolve(f.parent_id, seen);
    const full = parent ? `${parent} / ${f.name}` : f.name;
    cache.set(id, full);
    return full;
  };
  for (const f of folders ?? []) {
    resolve(f.id);
  }
  return cache;
}

export function metaString(meta: Record<string, unknown> | undefined, key: string): string {
  const val = meta?.[key];
  return typeof val === "string" ? val : "";
}

export function metaNumber(meta: Record<string, unknown> | undefined, key: string): number | undefined {
  const val = meta?.[key];
  if (typeof val === "number" && Number.isFinite(val)) return val;
  return undefined;
}

export function metaBoolean(meta: Record<string, unknown> | undefined, key: string): boolean {
  return meta?.[key] === true;
}

export function metaStringArray(meta: Record<string, unknown> | undefined, key: string): string[] {
  const val = meta?.[key];
  if (!Array.isArray(val)) return [];
  return val.filter((x): x is string => typeof x === "string" && x.trim() !== "");
}
