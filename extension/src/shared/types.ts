import type { ItemKind } from "./urlnorm";

export type PlatformIndicatorMode = "always" | "saved_only" | "off";

export interface ExtensionSettings {
  serverUrl: string;
  apiToken: string;
  aiRecommendEnabled: boolean;
  autoCaptureThumbnail: boolean;
  platformIndicatorMode: PlatformIndicatorMode;
  syncIntervalMinutes: number;
}

export const DEFAULT_SETTINGS: ExtensionSettings = {
  serverUrl: "",
  apiToken: "",
  aiRecommendEnabled: true,
  autoCaptureThumbnail: true,
  platformIndicatorMode: "always",
  syncIntervalMinutes: 30,
};

// ---------- Backend DTO Types (aligned with openapi/openapi.json) ----------

export interface MeDTO {
  actor: string;
  auth_method: "session" | "token";
  scope: "admin" | "read_only" | "read_write";
  totp_enabled: boolean;
}

export interface FolderDTO {
  id: string;
  parent_id?: string | null;
  name: string;
  icon: string;
  sort_order: number;
  is_private: boolean;
  item_count: number;
  subtree_item_count: number;
}

export interface FolderTreeNodeDTO extends FolderDTO {
  children: FolderTreeNodeDTO[];
}

export interface ListFoldersResponse {
  structure_version: number;
  inbox_count: number;
  trash_count: number;
  folders: FolderDTO[];
  tree: FolderTreeNodeDTO[];
}

export interface TagDTO {
  id: string;
  parent_id?: string | null;
  name: string;
  aliases: string[];
  status: "formal" | "draft";
  description?: string;
  item_count?: number;
  total_item_count?: number;
  matched_by?: "name" | "alias";
  matched_aliases?: string[];
}

export interface ListTagsResponse {
  tags: TagDTO[];
  stats: {
    formal_count: number;
    draft_count: number;
    overdue_draft_count: number;
    needs_cleanup: boolean;
  };
}

export interface ItemDTO {
  id: string;
  url: string;
  canonical_key: string;
  platform: string;
  kind: ItemKind;
  external_id?: string | null;
  title: string;
  original_title: string;
  note: string;
  folder_id?: string | null;
  folder_name?: string;
  thumbnail_path?: string;
  thumbnail_source_url?: string;
  ai_summary?: string;
  keywords?: string;
  meta: Record<string, unknown>;
  capture_channel: "web" | "extension" | "import" | "tg_bot" | "api";
  created_at: string;
  updated_at: string;
  tags: TagDTO[];
}

export interface CreateItemResponse {
  duplicate: boolean;
  item: ItemDTO;
  hints?: Record<string, string>;
  suggested_note_append?: string;
}

export interface CanonicalKeyDTO {
  item_id: string;
  canonical_key: string;
  platform: string;
  kind: ItemKind;
  folder_id?: string | null;
  has_thumbnail?: boolean;
}

export interface CanonicalKeysResponse {
  keys: CanonicalKeyDTO[];
  total: number;
}

export interface AIStatusDTO {
  enabled: boolean;
  configured: boolean;
  recommend_enabled: boolean;
  enrich_enabled: boolean;
  enrich_paused: boolean;
  has_fallback: boolean;
  prompt_version: string;
}

export interface AIFolderSuggestionDTO {
  id: string;
  name: string;
  path: string;
  reason?: string;
}

export interface AITagSuggestionDTO {
  id: string;
  name: string;
}

export interface AIRecommendResponse {
  available: boolean;
  degraded?: boolean;
  reason?: string;
  provider_used?: string;
  model_used?: string;
  folder?: AIFolderSuggestionDTO | null;
  tags: AITagSuggestionDTO[];
}

export interface ImportReportDTO {
  source: "raindrop" | "github" | "bilibili" | "youtube" | "x" | "forum";
  phase: "queued" | "fetching" | "importing" | "done" | "failed";
  total: number;
  processed: number;
  created: number;
  updated: number;
  skipped: number;
  tombstoned: number;
  failed: number;
  thumbnails_queued: number;
  folders_created: number;
  draft_tags_created: number;
  errors?: Array<{ url?: string; title?: string; reason: string }>;
}

export interface ImportJobDTO {
  id: string;
  kind:
    | "import_raindrop"
    | "import_github"
    | "import_bilibili"
    | "import_youtube"
    | "import_x"
    | "import_forum";
  source: "raindrop" | "github" | "bilibili" | "youtube" | "x" | "forum";
  status: "queued" | "running" | "done" | "failed";
  attempts: number;
  max_attempts: number;
  last_error?: string;
  report: ImportReportDTO;
  created_at: string;
  updated_at: string;
}

export interface CollectedPageBatch {
  supported: boolean;
  source: "youtube" | "x" | "forum";
  forumType?: "discourse" | "reddit" | "json";
  baseUrl?: string;
  label: string;
  count: number;
  hint: string;
  payload: Record<string, unknown>;
}

// ---------- Local Cache Types ----------

export interface CachedKeyRecord {
  itemId: string;
  folderId: string | null;
  platform: string;
  kind: ItemKind;
  hasThumbnail?: boolean;
}

export interface LocalKeyCache {
  version: 1;
  syncedAt: string | null;
  total: number;
  byHash: Record<string, CachedKeyRecord>;
}

export const EMPTY_KEY_CACHE: LocalKeyCache = {
  version: 1,
  syncedAt: null,
  total: 0,
  byHash: {},
};

export interface CachedFolder {
  id: string;
  parentId: string | null;
  name: string;
  path: string;
  depth: number;
  isPrivate: boolean;
  itemCount: number;
}

export interface CachedAIStatus {
  enabled: boolean;
  configured: boolean;
  recommendEnabled: boolean;
  checkedAt: string | null;
}

export interface LocalLookupResult {
  supported: boolean;
  configured: boolean;
  saved: boolean;
  normalizedUrl?: string;
  canonicalKey?: string;
  keyHash?: string;
  platform?: string;
  kind?: ItemKind;
  hints?: Record<string, string>;
  suggestedNoteAppend?: string;
  itemId?: string;
  folderId?: string | null;
  folderName?: string;
  folderPath?: string;
  hasThumbnail?: boolean;
  isPlatformEntity?: boolean;
  indicatorMode?: PlatformIndicatorMode;
  serverUrl?: string;
}

// ---------- Page Metadata Extracted Locally in Active Tab ----------

export interface PageMetadata {
  url: string;
  title: string;
  description: string;
  thumbnailUrl: string;
}

// ---------- Bilibili One-Click Sync Types ----------

export interface BilibiliUpperPayload {
  mid?: number;
  name?: string;
  face?: string;
}

export interface BilibiliMediaPayload {
  bvid?: string;
  aid?: number;
  title?: string;
  intro?: string;
  cover?: string;
  duration?: number;
  attr?: number;
  pubtime?: number;
  fav_time?: number;
  link?: string;
  upper?: BilibiliUpperPayload;
}

export interface BilibiliFolderPayload {
  id?: number;
  title: string;
  items: BilibiliMediaPayload[];
}

export interface BilibiliFollowingPayload {
  mid: number;
  uname: string;
  sign?: string;
  face?: string;
  mtime?: number;
  tags?: string[];
}

export interface BilibiliSyncOptions {
  includeCreatedFolders: boolean;
  includeCollectedFolders: boolean;
  includeFollowings: boolean;
  preserveFolders: boolean;
  groupAsDraftTag: boolean;
  targetFolderId: string;
}

export const DEFAULT_BILIBILI_SYNC_OPTIONS: BilibiliSyncOptions = {
  includeCreatedFolders: true,
  includeCollectedFolders: true,
  includeFollowings: true,
  preserveFolders: false,
  groupAsDraftTag: true,
  targetFolderId: "",
};

export interface BilibiliSyncState {
  status: "idle" | "running" | "uploading" | "polling" | "done" | "error" | "cancelled";
  phase: string;
  detail: string;
  accountName?: string;
  foldersFound: number;
  foldersDone: number;
  videosCollected: number;
  followingsCollected: number;
  jobId?: string;
  importReport?: ImportReportDTO;
  error?: string;
  startedAt?: string;
  finishedAt?: string;
}

export const IDLE_BILIBILI_SYNC_STATE: BilibiliSyncState = {
  status: "idle",
  phase: "",
  detail: "",
  foldersFound: 0,
  foldersDone: 0,
  videosCollected: 0,
  followingsCollected: 0,
};
