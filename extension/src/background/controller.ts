import { MarkHubApiClient, type FetchLike } from "../shared/apiClient";
import {
  runBilibiliOneClickSync,
  type BilibiliSyncTiming,
} from "../shared/bilibiliSync";
import { getWebExt, normalizeServerUrl, type WebExtAPI } from "../shared/browser";
import {
  buildLocalKeyCache,
  flattenFolderTree,
  lookupUrlLocally,
  upsertLocalCacheItem,
} from "../shared/localCache";
import type {
  AIRecommendResponse,
  BilibiliSyncActionResponse,
  ExtMessage,
  ItemDetailResponse,
  LocalLookupResult,
  PopupBootstrapResponse,
  PushCollectedBatchResponse,
  SaveItemResponse,
  SimpleOkResponse,
  SyncCacheResponse,
  TestConnectionResponse,
} from "../shared/messages";
import { ExtensionStorage } from "../shared/storage";
import {
  IDLE_BILIBILI_SYNC_STATE,
  type BilibiliSyncOptions,
  type BilibiliSyncState,
  type CachedAIStatus,
  type CachedFolder,
  type ExtensionSettings,
  type LocalKeyCache,
  type TagDTO,
} from "../shared/types";

export const SYNC_ALARM_NAME = "markhub-cache-sync";

export const DEFAULT_ICON_PATHS = {
  16: "icons/default-16.png",
  32: "icons/default-32.png",
  48: "icons/default-48.png",
};

export const SAVED_ICON_PATHS = {
  16: "icons/saved-16.png",
  32: "icons/saved-32.png",
  48: "icons/saved-48.png",
};

export interface BackgroundControllerDeps {
  ext?: WebExtAPI;
  storage?: ExtensionStorage;
  fetchImpl?: FetchLike;
  now?: () => Date;
  sleep?: (ms: number, signal?: AbortSignal) => Promise<void>;
  biliTiming?: BilibiliSyncTiming;
}

/**
 * Pure, dependency-injected background controller.
 *
 * Key invariant (F-EXT-2 & A11):
 * `evaluateTabUrl`, `checkUrlLocally`, and `getPopupBootstrap` NEVER perform network requests;
 * they resolve saved status purely from the local SHA-256 canonical-key hash cache.
 */
export class BackgroundController {
  private readonly ext: WebExtAPI;
  private readonly storage: ExtensionStorage;
  private readonly fetchImpl?: FetchLike;
  private readonly now: () => Date;
  private readonly sleep?: (ms: number, signal?: AbortSignal) => Promise<void>;
  private readonly biliTiming?: BilibiliSyncTiming;

  private loaded = false;
  private settings!: ExtensionSettings;
  private keyCache!: LocalKeyCache;
  private folders: CachedFolder[] = [];
  private tags: TagDTO[] = [];
  private aiStatus: CachedAIStatus = {
    enabled: false,
    configured: false,
    recommendEnabled: false,
    checkedAt: null,
  };
  private biliSyncState: BilibiliSyncState = { ...IDLE_BILIBILI_SYNC_STATE };
  private biliSyncAbort: AbortController | null = null;
  private biliSyncPromise: Promise<BilibiliSyncState> | null = null;

  constructor(deps: BackgroundControllerDeps = {}) {
    this.ext = deps.ext ?? getWebExt();
    this.storage = deps.storage ?? new ExtensionStorage(this.ext.storage?.local);
    this.fetchImpl = deps.fetchImpl;
    this.now = deps.now ?? (() => new Date());
    this.sleep = deps.sleep;
    this.biliTiming = deps.biliTiming;
  }

  async ensureLoaded(): Promise<void> {
    if (this.loaded) return;
    const [settings, keyCache, folders, tags, aiStatus, biliSyncState] = await Promise.all([
      this.storage.getSettings(),
      this.storage.getKeyCache(),
      this.storage.getFolders(),
      this.storage.getTags(),
      this.storage.getAIStatus(),
      this.storage.getBilibiliSyncState(),
    ]);
    this.settings = settings;
    this.keyCache = keyCache;
    this.folders = folders;
    this.tags = tags;
    this.aiStatus = aiStatus;
    this.biliSyncState =
      biliSyncState.status === "running" ||
      biliSyncState.status === "uploading" ||
      biliSyncState.status === "polling"
        ? { ...IDLE_BILIBILI_SYNC_STATE }
        : biliSyncState;
    this.loaded = true;
  }

  private createClient(serverUrl = this.settings.serverUrl, apiToken = this.settings.apiToken) {
    return new MarkHubApiClient({
      serverUrl,
      apiToken,
      fetchImpl: this.fetchImpl,
    });
  }

  /**
   * Pure local URL lookup — ZERO network requests (A11).
   */
  async checkUrlLocally(url: string | undefined | null, tabId?: number): Promise<LocalLookupResult> {
    await this.ensureLoaded();
    const result = lookupUrlLocally(url, this.keyCache, this.folders, this.settings);
    if (typeof tabId === "number") {
      await this.applyToolbarActionState(tabId, result);
    }
    return result;
  }

  /**
   * Updates toolbar icon, badge, and tooltip for a tab purely from local cache (ZERO network).
   */
  async evaluateTab(tabId: number, url?: string): Promise<LocalLookupResult> {
    await this.ensureLoaded();
    let targetUrl = url;
    if (targetUrl === undefined && this.ext.tabs?.get) {
      try {
        const tab = await this.ext.tabs.get(tabId);
        targetUrl = tab.url;
      } catch {
        targetUrl = undefined;
      }
    }
    return this.checkUrlLocally(targetUrl, tabId);
  }

  async refreshActiveTabBadge(): Promise<void> {
    if (!this.ext.tabs?.query) return;
    try {
      const tabs = await this.ext.tabs.query({ active: true, currentWindow: true });
      const active = tabs[0];
      if (active && typeof active.id === "number") {
        await this.checkUrlLocally(active.url, active.id);
      }
    } catch {
      // ignore if no active window/tab
    }
  }

  private async applyToolbarActionState(tabId: number, lookup: LocalLookupResult): Promise<void> {
    const action = this.ext.action;
    if (!action) return;
    try {
      if (lookup.saved) {
        await Promise.all([
          action.setIcon({ tabId, path: SAVED_ICON_PATHS }),
          action.setBadgeText({ tabId, text: "✓" }),
          action.setBadgeBackgroundColor({ tabId, color: "#059669" }),
          action.setTitle({
            tabId,
            title: `MarkHub · 已收藏于 ${lookup.folderPath || "Inbox"}`,
          }),
        ]);
      } else {
        await Promise.all([
          action.setIcon({ tabId, path: DEFAULT_ICON_PATHS }),
          action.setBadgeText({ tabId, text: "" }),
          action.setTitle({
            tabId,
            title: lookup.configured
              ? "MarkHub · 点击收藏当前页面"
              : "MarkHub · 请先配置服务器与 Token",
          }),
        ]);
      }
    } catch {
      // Tab might have closed before action state settled.
    }
  }

  async schedulePeriodicSync(): Promise<void> {
    await this.ensureLoaded();
    if (!this.ext.alarms) return;
    try {
      await this.ext.alarms.clear(SYNC_ALARM_NAME);
      const mins = this.settings.syncIntervalMinutes;
      if (mins >= 5 && this.settings.serverUrl && this.settings.apiToken) {
        await this.ext.alarms.create(SYNC_ALARM_NAME, { periodInMinutes: mins });
      }
    } catch {
      // ignore alarm scheduling errors in restricted contexts
    }
  }

  async syncLocalCache(): Promise<SyncCacheResponse> {
    await this.ensureLoaded();
    if (!this.settings.serverUrl.trim() || !this.settings.apiToken.trim()) {
      return {
        ok: false,
        total: this.keyCache.total,
        syncedAt: this.keyCache.syncedAt,
        folderCount: this.folders.length,
        tagCount: this.tags.length,
        error: "请先配置 MarkHub 服务器地址和 API Token",
      };
    }

    try {
      const client = this.createClient();
      const [keysResp, foldersResp, tagsResp, aiResp] = await Promise.all([
        client.listCanonicalKeys(),
        client.listFolders(),
        client.listTags(),
        client.getAIStatus().catch(() => null),
      ]);

      const syncedAt = this.now().toISOString();
      const nextCache = buildLocalKeyCache(keysResp.keys ?? [], syncedAt);
      const nextFolders = flattenFolderTree(foldersResp.tree ?? []);
      const nextTags = tagsResp.tags ?? [];
      const nextAI: CachedAIStatus = aiResp
        ? {
            enabled: Boolean(aiResp.enabled),
            configured: Boolean(aiResp.configured),
            recommendEnabled: Boolean(aiResp.recommend_enabled),
            checkedAt: syncedAt,
          }
        : {
            enabled: false,
            configured: false,
            recommendEnabled: false,
            checkedAt: syncedAt,
          };

      this.keyCache = nextCache;
      this.folders = nextFolders;
      this.tags = nextTags;
      this.aiStatus = nextAI;

      await Promise.all([
        this.storage.setKeyCache(nextCache),
        this.storage.setFolders(nextFolders),
        this.storage.setTags(nextTags),
        this.storage.setAIStatus(nextAI),
      ]);

      await this.refreshActiveTabBadge();

      return {
        ok: true,
        total: nextCache.total,
        syncedAt,
        folderCount: nextFolders.length,
        tagCount: nextTags.length,
      };
    } catch (err) {
      return {
        ok: false,
        total: this.keyCache.total,
        syncedAt: this.keyCache.syncedAt,
        folderCount: this.folders.length,
        tagCount: this.tags.length,
        error: err instanceof Error ? err.message : String(err),
      };
    }
  }

  async testConnection(serverUrl: string, apiToken: string): Promise<TestConnectionResponse> {
    try {
      const client = this.createClient(serverUrl, apiToken);
      const me = await client.getMe();
      return { ok: true, me };
    } catch (err) {
      return {
        ok: false,
        error: err instanceof Error ? err.message : String(err),
      };
    }
  }

  async saveSettings(
    incoming: ExtensionSettings,
    triggerSync = true,
  ): Promise<SimpleOkResponse> {
    await this.ensureLoaded();
    try {
      const normalizedUrl = incoming.serverUrl.trim()
        ? normalizeServerUrl(incoming.serverUrl)
        : "";
      const next: ExtensionSettings = {
        serverUrl: normalizedUrl,
        apiToken: incoming.apiToken.trim(),
        aiRecommendEnabled: Boolean(incoming.aiRecommendEnabled),
        platformIndicatorMode: incoming.platformIndicatorMode,
        tagDisplayMode: incoming.tagDisplayMode,
        syncIntervalMinutes:
          Number.isFinite(incoming.syncIntervalMinutes) && incoming.syncIntervalMinutes >= 0
            ? Math.round(incoming.syncIntervalMinutes)
            : 30,
      };
      this.settings = next;
      await this.storage.setSettings(next);
      await this.schedulePeriodicSync();
      if (triggerSync && next.serverUrl && next.apiToken) {
        const syncRes = await this.syncLocalCache();
        if (!syncRes.ok) {
          return { ok: true, error: syncRes.error };
        }
      } else {
        await this.refreshActiveTabBadge();
      }
      return { ok: true };
    } catch (err) {
      return {
        ok: false,
        error: err instanceof Error ? err.message : String(err),
      };
    }
  }

  async getPopupBootstrap(url?: string): Promise<PopupBootstrapResponse> {
    await this.ensureLoaded();
    const biliSyncOptions = await this.storage.getBilibiliSyncOptions();
    const lookup = lookupUrlLocally(url, this.keyCache, this.folders, this.settings);
    return {
      settings: this.settings,
      lookup,
      folders: this.folders,
      tags: this.tags,
      aiStatus: this.aiStatus,
      cacheMeta: {
        syncedAt: this.keyCache.syncedAt,
        total: this.keyCache.total,
      },
      biliSyncState: this.biliSyncState,
      biliSyncOptions,
    };
  }

  async startBilibiliSync(options: BilibiliSyncOptions): Promise<BilibiliSyncActionResponse> {
    await this.ensureLoaded();
    if (!this.settings.serverUrl || !this.settings.apiToken) {
      return {
        ok: false,
        state: this.biliSyncState,
        error: "请先在设置页配置 MarkHub 服务器地址和读写 API Token",
      };
    }
    if (this.biliSyncPromise) {
      return {
        ok: true,
        state: this.biliSyncState,
      };
    }

    await this.storage.setBilibiliSyncOptions(options);
    const abortController = new AbortController();
    this.biliSyncAbort = abortController;

    const client = this.createClient();
    const runPromise = runBilibiliOneClickSync({
      options,
      apiClient: client,
      fetchImpl: this.fetchImpl,
      signal: abortController.signal,
      sleep: this.sleep,
      now: this.now,
      timing: this.biliTiming,
      onProgress: async (nextState) => {
        this.biliSyncState = nextState;
        await this.storage.setBilibiliSyncState(nextState);
      },
    })
      .then(async (finalState) => {
        this.biliSyncState = finalState;
        await this.storage.setBilibiliSyncState(finalState);
        if (finalState.status === "done") {
          await this.syncLocalCache();
        }
        return finalState;
      })
      .finally(() => {
        this.biliSyncAbort = null;
        this.biliSyncPromise = null;
      });

    this.biliSyncPromise = runPromise;
    return { ok: true, state: this.biliSyncState };
  }

  waitForBilibiliSync(): Promise<BilibiliSyncState> | null {
    return this.biliSyncPromise;
  }

  async cancelBilibiliSync(): Promise<BilibiliSyncActionResponse> {
    await this.ensureLoaded();
    if (this.biliSyncAbort) {
      this.biliSyncAbort.abort();
    }
    return { ok: true, state: this.biliSyncState };
  }

  async handleMessage(
    msg: ExtMessage,
    sender?: { tab?: { id?: number } },
  ): Promise<unknown> {
    await this.ensureLoaded();

    switch (msg.type) {
      case "CHECK_LOCAL_URL":
        return this.checkUrlLocally(msg.url, msg.tabId ?? sender?.tab?.id);

      case "GET_POPUP_BOOTSTRAP":
        return this.getPopupBootstrap(msg.url);

      case "SYNC_CACHE":
        return this.syncLocalCache();

      case "TEST_CONNECTION":
        return this.testConnection(msg.serverUrl, msg.apiToken);

      case "SAVE_SETTINGS":
        return this.saveSettings(msg.settings, msg.triggerSync ?? true);

      case "GET_ITEM_DETAIL": {
        try {
          const item = await this.createClient().getItem(msg.itemId);
          return { ok: true, item } satisfies ItemDetailResponse;
        } catch (err) {
          return {
            ok: false,
            error: err instanceof Error ? err.message : String(err),
          } satisfies ItemDetailResponse;
        }
      }

      case "SAVE_ITEM": {
        try {
          const client = this.createClient();
          const result = await client.createItem(msg.payload);
          this.keyCache = upsertLocalCacheItem(this.keyCache, result.item);
          await this.storage.setKeyCache(this.keyCache);

          if ((msg.payload.tag_names?.length ?? 0) > 0) {
            try {
              const tagsResp = await client.listTags();
              this.tags = tagsResp.tags ?? this.tags;
              await this.storage.setTags(this.tags);
            } catch {
              // keep existing tag cache
            }
          }

          if (typeof msg.tabId === "number") {
            await this.checkUrlLocally(msg.payload.url, msg.tabId);
          } else {
            await this.refreshActiveTabBadge();
          }

          return { ok: true, result } satisfies SaveItemResponse;
        } catch (err) {
          return {
            ok: false,
            error: err instanceof Error ? err.message : String(err),
          } satisfies SaveItemResponse;
        }
      }

      case "UPDATE_ITEM": {
        try {
          const client = this.createClient();
          const item = await client.updateItem(msg.itemId, msg.payload);
          this.keyCache = upsertLocalCacheItem(this.keyCache, item);
          await this.storage.setKeyCache(this.keyCache);

          if ((msg.payload.tag_names?.length ?? 0) > 0 || (msg.payload.add_tag_names?.length ?? 0) > 0) {
            try {
              const tagsResp = await client.listTags();
              this.tags = tagsResp.tags ?? this.tags;
              await this.storage.setTags(this.tags);
            } catch {
              // keep existing tag cache
            }
          }

          if (typeof msg.tabId === "number") {
            await this.checkUrlLocally(item.url, msg.tabId);
          } else {
            await this.refreshActiveTabBadge();
          }

          return { ok: true, item } satisfies ItemDetailResponse;
        } catch (err) {
          return {
            ok: false,
            error: err instanceof Error ? err.message : String(err),
          } satisfies ItemDetailResponse;
        }
      }

      case "GET_AI_RECOMMEND": {
        if (
          !this.settings.aiRecommendEnabled ||
          !this.aiStatus.recommendEnabled ||
          !this.settings.serverUrl ||
          !this.settings.apiToken
        ) {
          return {
            available: false,
            reason: "disabled",
            tags: [],
          } satisfies AIRecommendResponse;
        }
        if (msg.payload.folder_id) {
          const target = this.folders.find((f) => f.id === msg.payload.folder_id);
          if (target?.isPrivate) {
            return {
              available: false,
              reason: "private_folder",
              tags: [],
            } satisfies AIRecommendResponse;
          }
        }
        return this.createClient().recommendOrganization(msg.payload);
      }

      case "START_BILIBILI_SYNC":
        return this.startBilibiliSync(msg.options);

      case "CANCEL_BILIBILI_SYNC":
        return this.cancelBilibiliSync();

      case "GET_BILIBILI_SYNC_STATE":
        return this.biliSyncState;

      case "PUSH_COLLECTED_BATCH": {
        if (!this.settings.serverUrl || !this.settings.apiToken) {
          return {
            ok: false,
            error: "请先在设置页配置 MarkHub 服务器地址和读写 API Token",
          } satisfies PushCollectedBatchResponse;
        }
        try {
          const client = this.createClient();
          const commonOpts = {
            preserve_folders: msg.options.preserveFolders,
            group_as_draft_tag: msg.options.groupAsDraftTag,
            ...(!msg.options.preserveFolders && msg.options.targetFolderId
              ? { target_folder_id: msg.options.targetFolderId }
              : {}),
          };
          let job =
            msg.batch.source === "youtube"
              ? await client.importYouTube({
                  mode: "json",
                  data: msg.batch.payload,
                  ...commonOpts,
                })
              : msg.batch.source === "x"
                ? await client.importX({
                    data: msg.batch.payload,
                    ...commonOpts,
                  })
                : await client.importForum({
                    mode: "file",
                    forum_type: msg.batch.forumType ?? "json",
                    ...(msg.batch.baseUrl ? { base_url: msg.batch.baseUrl } : {}),
                    data: msg.batch.payload,
                    ...commonOpts,
                  });

          // Brief bounded poll so small batches display final report immediately in popup.
          const sleepFn =
            this.sleep ??
            ((ms: number) => new Promise<void>((resolve) => setTimeout(resolve, ms)));
          for (let i = 0; i < 10 && (job.status === "queued" || job.status === "running"); i++) {
            await sleepFn(250);
            job = await client.getImportJob(job.id);
          }
          if (job.status === "done") {
            await this.syncLocalCache();
          }
          return { ok: true, job } satisfies PushCollectedBatchResponse;
        } catch (err) {
          return {
            ok: false,
            error: err instanceof Error ? err.message : String(err),
          } satisfies PushCollectedBatchResponse;
        }
      }

      case "OPEN_MARKHUB": {
        if (!this.settings.serverUrl || !this.ext.tabs?.create) {
          return { ok: false } satisfies SimpleOkResponse;
        }
        const target = msg.itemId
          ? `${this.settings.serverUrl}/?item=${encodeURIComponent(msg.itemId)}`
          : this.settings.serverUrl;
        await this.ext.tabs.create({ url: target });
        return { ok: true } satisfies SimpleOkResponse;
      }

      default:
        return { ok: false, error: "unknown message type" } satisfies SimpleOkResponse;
    }
  }
}
