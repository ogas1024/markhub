import type {
  AIRecommendRequestPayload,
  CreateItemPayload,
  UpdateItemPayload,
} from "./apiClient";
import type {
  AIRecommendResponse,
  BilibiliSyncOptions,
  BilibiliSyncState,
  CachedAIStatus,
  CachedFolder,
  CollectedPageBatch,
  CreateItemResponse,
  ExtensionSettings,
  ImportJobDTO,
  ItemDTO,
  LocalLookupResult,
  MeDTO,
  PageMetadata,
  TagDTO,
} from "./types";

export type ExtMessage =
  | { type: "CHECK_LOCAL_URL"; url: string; tabId?: number }
  | { type: "GET_POPUP_BOOTSTRAP"; url?: string }
  | { type: "SYNC_CACHE" }
  | { type: "TEST_CONNECTION"; serverUrl: string; apiToken: string }
  | { type: "SAVE_SETTINGS"; settings: ExtensionSettings; triggerSync?: boolean }
  | { type: "GET_ITEM_DETAIL"; itemId: string }
  | { type: "SAVE_ITEM"; payload: CreateItemPayload; tabId?: number }
  | { type: "UPDATE_ITEM"; itemId: string; payload: UpdateItemPayload; tabId?: number }
  | { type: "CAPTURE_ITEM_THUMBNAIL"; itemId: string; tabId?: number }
  | { type: "GET_AI_RECOMMEND"; payload: AIRecommendRequestPayload }
  | { type: "START_BILIBILI_SYNC"; options: BilibiliSyncOptions }
  | { type: "CANCEL_BILIBILI_SYNC" }
  | { type: "GET_BILIBILI_SYNC_STATE" }
  | {
      type: "PUSH_COLLECTED_BATCH";
      batch: CollectedPageBatch;
      options: { preserveFolders: boolean; groupAsDraftTag: boolean; targetFolderId?: string };
    }
  | { type: "OPEN_MARKHUB"; itemId?: string }
  | { type: "GET_PAGE_META" }
  | { type: "COLLECT_PAGE_ITEMS" };

export interface PopupBootstrapResponse {
  settings: ExtensionSettings;
  lookup: LocalLookupResult;
  folders: CachedFolder[];
  tags: TagDTO[];
  aiStatus: CachedAIStatus;
  cacheMeta: {
    syncedAt: string | null;
    total: number;
  };
  biliSyncState: BilibiliSyncState;
  biliSyncOptions: BilibiliSyncOptions;
}

export interface SyncCacheResponse {
  ok: boolean;
  total: number;
  syncedAt: string | null;
  folderCount: number;
  tagCount: number;
  error?: string;
}

export interface TestConnectionResponse {
  ok: boolean;
  me?: MeDTO;
  error?: string;
}

export interface SaveItemResponse {
  ok: boolean;
  result?: CreateItemResponse;
  error?: string;
}

export interface ItemDetailResponse {
  ok: boolean;
  item?: ItemDTO;
  error?: string;
}

export interface SimpleOkResponse {
  ok: boolean;
  error?: string;
}

export interface BilibiliSyncActionResponse {
  ok: boolean;
  state: BilibiliSyncState;
  error?: string;
}

export interface PushCollectedBatchResponse {
  ok: boolean;
  job?: ImportJobDTO;
  error?: string;
}

export type { AIRecommendResponse, LocalLookupResult, PageMetadata };
