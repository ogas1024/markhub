import { hashCanonicalKey } from "./hash";
import {
  DEFAULT_SETTINGS,
  type CachedFolder,
  type CachedKeyRecord,
  type CanonicalKeyDTO,
  type ExtensionSettings,
  type FolderTreeNodeDTO,
  type ItemDTO,
  type LocalKeyCache,
  type LocalLookupResult,
} from "./types";
import { formatHintNote, isSupportedHttpUrl, normalizeUrl, type ItemKind } from "./urlnorm";

export function isPlatformIndicatorEntity(platform: string, kind: ItemKind): boolean {
  if (platform === "bilibili" && (kind === "video" || kind === "account")) return true;
  if (platform === "youtube" && (kind === "video" || kind === "account")) return true;
  if (platform === "github" && kind === "repo") return true;
  return false;
}

export function flattenFolderTree(
  nodes: FolderTreeNodeDTO[],
  parentPath = "",
  depth = 0,
): CachedFolder[] {
  const out: CachedFolder[] = [];
  for (const node of nodes) {
    const path = parentPath ? `${parentPath} / ${node.name}` : node.name;
    out.push({
      id: node.id,
      parentId: node.parent_id ?? null,
      name: node.name,
      path,
      depth,
      isPrivate: Boolean(node.is_private),
      itemCount: node.item_count ?? 0,
    });
    if (Array.isArray(node.children) && node.children.length > 0) {
      out.push(...flattenFolderTree(node.children, path, depth + 1));
    }
  }
  return out;
}

export function buildLocalKeyCache(
  entries: CanonicalKeyDTO[],
  syncedAt: string,
): LocalKeyCache {
  const byHash: Record<string, CachedKeyRecord> = {};
  for (const entry of entries) {
    if (!entry.canonical_key) continue;
    const keyHash = hashCanonicalKey(entry.canonical_key);
    byHash[keyHash] = {
      itemId: entry.item_id,
      folderId: entry.folder_id ?? null,
      platform: entry.platform,
      kind: entry.kind,
      ...(typeof entry.has_thumbnail === "boolean"
        ? { hasThumbnail: entry.has_thumbnail }
        : {}),
    };
  }
  return {
    version: 1,
    syncedAt,
    total: Object.keys(byHash).length,
    byHash,
  };
}

/**
 * Pure synchronous local lookup against the SHA-256 canonical-key hash cache.
 * Guarantees ZERO network requests while browsing (F-EXT-2 & A11).
 */
export function lookupUrlLocally(
  rawUrl: string | undefined | null,
  cache: LocalKeyCache,
  folders: CachedFolder[],
  settings: ExtensionSettings = DEFAULT_SETTINGS,
): LocalLookupResult {
  const configured = Boolean(settings.serverUrl.trim() && settings.apiToken.trim());
  if (!isSupportedHttpUrl(rawUrl)) {
    return {
      supported: false,
      configured,
      saved: false,
      indicatorMode: settings.platformIndicatorMode,
      serverUrl: settings.serverUrl,
    };
  }

  let normalized;
  try {
    normalized = normalizeUrl(rawUrl!);
  } catch {
    return {
      supported: false,
      configured,
      saved: false,
      indicatorMode: settings.platformIndicatorMode,
      serverUrl: settings.serverUrl,
    };
  }

  const keyHash = hashCanonicalKey(normalized.canonicalKey);
  const hit = cache.byHash[keyHash];
  const suggestedNoteAppend = formatHintNote(normalized.hints, normalized.normalizedUrl);
  const isPlatformEntity = isPlatformIndicatorEntity(normalized.platform, normalized.kind);

  if (!hit) {
    return {
      supported: true,
      configured,
      saved: false,
      normalizedUrl: normalized.normalizedUrl,
      canonicalKey: normalized.canonicalKey,
      keyHash,
      platform: normalized.platform,
      kind: normalized.kind,
      hints: normalized.hints,
      suggestedNoteAppend,
      isPlatformEntity,
      indicatorMode: settings.platformIndicatorMode,
      serverUrl: settings.serverUrl,
    };
  }

  const folder = hit.folderId ? folders.find((f) => f.id === hit.folderId) : undefined;
  return {
    supported: true,
    configured,
    saved: true,
    normalizedUrl: normalized.normalizedUrl,
    canonicalKey: normalized.canonicalKey,
    keyHash,
    platform: hit.platform || normalized.platform,
    kind: hit.kind || normalized.kind,
    hints: normalized.hints,
    suggestedNoteAppend,
    itemId: hit.itemId,
    folderId: hit.folderId,
    folderName: folder ? folder.name : "Inbox",
    folderPath: folder ? folder.path : "Inbox",
    ...(typeof hit.hasThumbnail === "boolean" ? { hasThumbnail: hit.hasThumbnail } : {}),
    isPlatformEntity,
    indicatorMode: settings.platformIndicatorMode,
    serverUrl: settings.serverUrl,
  };
}

export function upsertLocalCacheItem(
  cache: LocalKeyCache,
  item: Pick<ItemDTO, "id" | "canonical_key" | "platform" | "kind" | "folder_id"> & {
    thumbnail_path?: string;
  },
): LocalKeyCache {
  if (!item.canonical_key) return cache;
  const keyHash = hashCanonicalKey(item.canonical_key);
  const existing = cache.byHash[keyHash];
  const hasThumbnail =
    typeof item.thumbnail_path === "string"
      ? item.thumbnail_path.trim().length > 0
      : existing?.hasThumbnail;
  const nextByHash: Record<string, CachedKeyRecord> = {
    ...cache.byHash,
    [keyHash]: {
      itemId: item.id,
      folderId: item.folder_id ?? null,
      platform: item.platform,
      kind: item.kind,
      ...(typeof hasThumbnail === "boolean" ? { hasThumbnail } : {}),
    },
  };
  return {
    ...cache,
    total: Object.keys(nextByHash).length,
    byHash: nextByHash,
  };
}

export function markLocalCacheItemThumbnail(
  cache: LocalKeyCache,
  itemId: string,
  hasThumbnail = true,
): LocalKeyCache {
  let changed = false;
  const nextByHash: Record<string, CachedKeyRecord> = {};
  for (const [hash, rec] of Object.entries(cache.byHash)) {
    if (rec.itemId === itemId) {
      changed = true;
      nextByHash[hash] = { ...rec, hasThumbnail };
    } else {
      nextByHash[hash] = rec;
    }
  }
  if (!changed) return cache;
  return {
    ...cache,
    byHash: nextByHash,
  };
}

export function removeLocalCacheItemById(cache: LocalKeyCache, itemId: string): LocalKeyCache {
  const nextByHash: Record<string, CachedKeyRecord> = {};
  for (const [hash, rec] of Object.entries(cache.byHash)) {
    if (rec.itemId !== itemId) {
      nextByHash[hash] = rec;
    }
  }
  return {
    ...cache,
    total: Object.keys(nextByHash).length,
    byHash: nextByHash,
  };
}
