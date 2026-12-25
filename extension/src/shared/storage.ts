import { getWebExt, type WebExtStorageArea } from "./browser";
import {
  DEFAULT_BILIBILI_SYNC_OPTIONS,
  DEFAULT_SETTINGS,
  EMPTY_KEY_CACHE,
  IDLE_BILIBILI_SYNC_STATE,
  type BilibiliSyncOptions,
  type BilibiliSyncState,
  type CachedAIStatus,
  type CachedFolder,
  type ExtensionSettings,
  type LocalKeyCache,
  type TagDTO,
} from "./types";

export const STORAGE_KEYS = {
  settings: "markhub:settings",
  keyCache: "markhub:key_cache",
  folders: "markhub:folders",
  tags: "markhub:tags",
  aiStatus: "markhub:ai_status",
  biliSyncState: "markhub:bili_sync_state",
  biliSyncOptions: "markhub:bili_sync_options",
} as const;

export class MemoryStorageArea implements WebExtStorageArea {
  private readonly data = new Map<string, unknown>();

  async get(
    keys?: string | string[] | Record<string, unknown> | null,
  ): Promise<Record<string, unknown>> {
    const out: Record<string, unknown> = {};
    if (keys == null) {
      for (const [k, v] of this.data.entries()) {
        out[k] = structuredClone(v);
      }
      return out;
    }
    if (typeof keys === "string") {
      if (this.data.has(keys)) {
        out[keys] = structuredClone(this.data.get(keys));
      }
      return out;
    }
    if (Array.isArray(keys)) {
      for (const k of keys) {
        if (this.data.has(k)) {
          out[k] = structuredClone(this.data.get(k));
        }
      }
      return out;
    }
    for (const [k, fallback] of Object.entries(keys)) {
      out[k] = this.data.has(k) ? structuredClone(this.data.get(k)) : fallback;
    }
    return out;
  }

  async set(items: Record<string, unknown>): Promise<void> {
    for (const [k, v] of Object.entries(items)) {
      this.data.set(k, structuredClone(v));
    }
  }

  async remove(keys: string | string[]): Promise<void> {
    const list = typeof keys === "string" ? [keys] : keys;
    for (const k of list) {
      this.data.delete(k);
    }
  }
}

export class ExtensionStorage {
  private readonly area: WebExtStorageArea;

  constructor(area?: WebExtStorageArea) {
    this.area = area ?? getWebExt().storage?.local ?? new MemoryStorageArea();
  }

  async getSettings(): Promise<ExtensionSettings> {
    const raw = await this.area.get(STORAGE_KEYS.settings);
    const saved = raw[STORAGE_KEYS.settings] as Partial<ExtensionSettings> | undefined;
    return {
      serverUrl:
        typeof saved?.serverUrl === "string" ? saved.serverUrl : DEFAULT_SETTINGS.serverUrl,
      apiToken:
        typeof saved?.apiToken === "string" ? saved.apiToken : DEFAULT_SETTINGS.apiToken,
      aiRecommendEnabled:
        typeof saved?.aiRecommendEnabled === "boolean"
          ? saved.aiRecommendEnabled
          : DEFAULT_SETTINGS.aiRecommendEnabled,
      autoCaptureThumbnail:
        typeof saved?.autoCaptureThumbnail === "boolean"
          ? saved.autoCaptureThumbnail
          : DEFAULT_SETTINGS.autoCaptureThumbnail,
      platformIndicatorMode:
        saved?.platformIndicatorMode === "always" ||
        saved?.platformIndicatorMode === "saved_only" ||
        saved?.platformIndicatorMode === "off"
          ? saved.platformIndicatorMode
          : DEFAULT_SETTINGS.platformIndicatorMode,
      syncIntervalMinutes:
        typeof saved?.syncIntervalMinutes === "number" && Number.isFinite(saved.syncIntervalMinutes)
          ? saved.syncIntervalMinutes
          : DEFAULT_SETTINGS.syncIntervalMinutes,
    };
  }

  async setSettings(settings: ExtensionSettings): Promise<void> {
    await this.area.set({ [STORAGE_KEYS.settings]: settings });
  }

  async getKeyCache(): Promise<LocalKeyCache> {
    const raw = await this.area.get(STORAGE_KEYS.keyCache);
    const saved = raw[STORAGE_KEYS.keyCache] as Partial<LocalKeyCache> | undefined;
    if (!saved || saved.version !== 1 || typeof saved.byHash !== "object" || !saved.byHash) {
      return { ...EMPTY_KEY_CACHE, byHash: {} };
    }
    return {
      version: 1,
      syncedAt: typeof saved.syncedAt === "string" ? saved.syncedAt : null,
      total: typeof saved.total === "number" ? saved.total : Object.keys(saved.byHash).length,
      byHash: saved.byHash,
    };
  }

  async setKeyCache(cache: LocalKeyCache): Promise<void> {
    await this.area.set({ [STORAGE_KEYS.keyCache]: cache });
  }

  async getFolders(): Promise<CachedFolder[]> {
    const raw = await this.area.get(STORAGE_KEYS.folders);
    const saved = raw[STORAGE_KEYS.folders];
    return Array.isArray(saved) ? (saved as CachedFolder[]) : [];
  }

  async setFolders(folders: CachedFolder[]): Promise<void> {
    await this.area.set({ [STORAGE_KEYS.folders]: folders });
  }

  async getTags(): Promise<TagDTO[]> {
    const raw = await this.area.get(STORAGE_KEYS.tags);
    const saved = raw[STORAGE_KEYS.tags];
    return Array.isArray(saved) ? (saved as TagDTO[]) : [];
  }

  async setTags(tags: TagDTO[]): Promise<void> {
    await this.area.set({ [STORAGE_KEYS.tags]: tags });
  }

  async getAIStatus(): Promise<CachedAIStatus> {
    const raw = await this.area.get(STORAGE_KEYS.aiStatus);
    const saved = raw[STORAGE_KEYS.aiStatus] as Partial<CachedAIStatus> | undefined;
    return {
      enabled: Boolean(saved?.enabled),
      configured: Boolean(saved?.configured),
      recommendEnabled: Boolean(saved?.recommendEnabled),
      checkedAt: typeof saved?.checkedAt === "string" ? saved.checkedAt : null,
    };
  }

  async setAIStatus(status: CachedAIStatus): Promise<void> {
    await this.area.set({ [STORAGE_KEYS.aiStatus]: status });
  }

  async getBilibiliSyncState(): Promise<BilibiliSyncState> {
    const raw = await this.area.get(STORAGE_KEYS.biliSyncState);
    const saved = raw[STORAGE_KEYS.biliSyncState] as Partial<BilibiliSyncState> | undefined;
    return {
      ...IDLE_BILIBILI_SYNC_STATE,
      ...(saved ?? {}),
    };
  }

  async setBilibiliSyncState(state: BilibiliSyncState): Promise<void> {
    await this.area.set({ [STORAGE_KEYS.biliSyncState]: state });
  }

  async getBilibiliSyncOptions(): Promise<BilibiliSyncOptions> {
    const raw = await this.area.get(STORAGE_KEYS.biliSyncOptions);
    const saved = raw[STORAGE_KEYS.biliSyncOptions] as Partial<BilibiliSyncOptions> | undefined;
    return {
      ...DEFAULT_BILIBILI_SYNC_OPTIONS,
      ...(saved ?? {}),
    };
  }

  async setBilibiliSyncOptions(options: BilibiliSyncOptions): Promise<void> {
    await this.area.set({ [STORAGE_KEYS.biliSyncOptions]: options });
  }
}
