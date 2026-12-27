import { normalizeServerUrl } from "./browser";
import type {
  AIRecommendResponse,
  AIStatusDTO,
  BilibiliFolderPayload,
  BilibiliFollowingPayload,
  CanonicalKeysResponse,
  CreateItemResponse,
  ImportJobDTO,
  ItemDTO,
  ListFoldersResponse,
  ListTagsResponse,
  MeDTO,
} from "./types";
import type { ItemKind } from "./urlnorm";

export type FetchLike = (input: RequestInfo | URL, init?: RequestInit) => Promise<Response>;

export class MarkHubApiError extends Error {
  readonly status: number;

  constructor(status: number, message: string) {
    super(message);
    this.name = "MarkHubApiError";
    this.status = status;
  }
}

export interface CreateItemPayload {
  url: string;
  title?: string;
  note?: string;
  folder_id?: string | null;
  tag_ids?: string[];
  tag_names?: string[];
  thumbnail_source_url?: string;
  capture_channel?: "extension";
  append_hint_to_note?: boolean;
}

export interface UpdateItemPayload {
  title?: string;
  note?: string;
  append_note?: string;
  folder_id?: string | null;
  tag_ids?: string[];
  tag_names?: string[];
  add_tag_names?: string[];
}

export interface AIRecommendRequestPayload {
  url: string;
  title?: string;
  description?: string;
  platform?: string;
  kind?: ItemKind;
  folder_id?: string | null;
}

export interface ImportBilibiliPayload {
  folders?: BilibiliFolderPayload[];
  followings?: BilibiliFollowingPayload[];
  preserve_folders?: boolean;
  group_as_draft_tag?: boolean;
  target_folder_id?: string;
}

export interface ImportYouTubeJSONPayload {
  mode: "json";
  data: Record<string, unknown>;
  preserve_folders?: boolean;
  group_as_draft_tag?: boolean;
  target_folder_id?: string;
}

export interface ImportXJSONPayload {
  data: Record<string, unknown>;
  preserve_folders?: boolean;
  group_as_draft_tag?: boolean;
  target_folder_id?: string;
}

export interface ImportForumJSONPayload {
  mode: "file";
  forum_type?: "discourse" | "reddit" | "json";
  base_url?: string;
  data: Record<string, unknown>;
  preserve_folders?: boolean;
  group_as_draft_tag?: boolean;
  target_folder_id?: string;
}

export class MarkHubApiClient {
  private readonly baseUrl: string;
  private readonly token: string;
  private readonly fetchImpl: FetchLike;

  constructor(opts: { serverUrl: string; apiToken: string; fetchImpl?: FetchLike }) {
    this.baseUrl = normalizeServerUrl(opts.serverUrl);
    this.token = opts.apiToken.trim();
    this.fetchImpl = opts.fetchImpl ?? globalThis.fetch.bind(globalThis);
    if (!this.baseUrl) {
      throw new Error("MarkHub 服务器地址未配置");
    }
    if (!this.token) {
      throw new Error("MarkHub API Token 未配置");
    }
  }

  private async request<T>(
    path: string,
    init: { method?: string; body?: unknown; signal?: AbortSignal } = {},
  ): Promise<T> {
    const headers: Record<string, string> = {
      Authorization: `Bearer ${this.token}`,
      Accept: "application/json",
    };
    let serializedBody: string | undefined;
    if (init.body !== undefined) {
      headers["Content-Type"] = "application/json";
      serializedBody = JSON.stringify(init.body);
    }

    // Security invariant (A11): ALWAYS omit browser cookies when communicating with MarkHub.
    let resp: Response;
    try {
      resp = await this.fetchImpl(`${this.baseUrl}${path}`, {
        method: init.method ?? "GET",
        headers,
        body: serializedBody,
        credentials: "omit",
        signal: init.signal,
      });
    } catch (err) {
      throw formatFetchNetworkError(err, this.baseUrl);
    }

    if (!resp.ok) {
      const detail = await extractResponseError(resp);
      throw new MarkHubApiError(resp.status, detail);
    }
    return (await resp.json()) as T;
  }

  getMe(): Promise<MeDTO> {
    return this.request<MeDTO>("/api/v1/auth/me");
  }

  listCanonicalKeys(): Promise<CanonicalKeysResponse> {
    return this.request<CanonicalKeysResponse>("/api/v1/items/canonical-keys");
  }

  listFolders(): Promise<ListFoldersResponse> {
    return this.request<ListFoldersResponse>("/api/v1/folders");
  }

  listTags(): Promise<ListTagsResponse> {
    return this.request<ListTagsResponse>("/api/v1/tags");
  }

  getAIStatus(): Promise<AIStatusDTO> {
    return this.request<AIStatusDTO>("/api/v1/ai/status");
  }

  getItem(itemId: string): Promise<ItemDTO> {
    return this.request<ItemDTO>(`/api/v1/items/${encodeURIComponent(itemId)}`);
  }

  createItem(payload: CreateItemPayload): Promise<CreateItemResponse> {
    return this.request<CreateItemResponse>("/api/v1/items", {
      method: "POST",
      body: {
        ...payload,
        capture_channel: "extension",
      },
    });
  }

  updateItem(itemId: string, payload: UpdateItemPayload): Promise<ItemDTO> {
    return this.request<ItemDTO>(`/api/v1/items/${encodeURIComponent(itemId)}`, {
      method: "PATCH",
      body: payload,
    });
  }

  /**
   * Uploads raw image bytes (JPEG/WebP/PNG) to atomically replace an Item's local WebP thumbnail.
   * Security invariant (A11): omits browser cookies and transmits ONLY compressed image bytes.
   */
  async uploadItemThumbnail(
    itemId: string,
    bytes: Uint8Array,
    contentType = "application/octet-stream",
    signal?: AbortSignal,
  ): Promise<ItemDTO> {
    const payload = new Uint8Array(bytes.byteLength);
    payload.set(bytes);
    let resp: Response;
    try {
      resp = await this.fetchImpl(
        `${this.baseUrl}/api/v1/items/${encodeURIComponent(itemId)}/thumbnail`,
        {
          method: "PUT",
          headers: {
            Authorization: `Bearer ${this.token}`,
            Accept: "application/json",
            "Content-Type": contentType || "application/octet-stream",
          },
          body: payload,
          credentials: "omit",
          signal,
        },
      );
    } catch (err) {
      throw formatFetchNetworkError(err, this.baseUrl);
    }
    if (!resp.ok) {
      const detail = await extractResponseError(resp);
      throw new MarkHubApiError(resp.status, detail);
    }
    return (await resp.json()) as ItemDTO;
  }

  /**
   * Requests real-time AI folder & Formal Tag recommendations with strict timeout and
   * silent graceful degradation (A10): never throws or blocks saving.
   */
  async recommendOrganization(
    payload: AIRecommendRequestPayload,
    timeoutMs = 8000,
  ): Promise<AIRecommendResponse> {
    const controller = new AbortController();
    const timer = setTimeout(() => controller.abort(), timeoutMs);
    try {
      const res = await this.request<AIRecommendResponse>("/api/v1/ai/recommend", {
        method: "POST",
        body: payload,
        signal: controller.signal,
      });
      return {
        ...res,
        tags: Array.isArray(res.tags) ? res.tags : [],
      };
    } catch {
      return {
        available: false,
        degraded: true,
        reason: "unreachable",
        tags: [],
      };
    } finally {
      clearTimeout(timer);
    }
  }

  importBilibili(payload: ImportBilibiliPayload, signal?: AbortSignal): Promise<ImportJobDTO> {
    return this.request<ImportJobDTO>("/api/v1/imports/bilibili", {
      method: "POST",
      body: payload,
      signal,
    });
  }

  importYouTube(payload: ImportYouTubeJSONPayload, signal?: AbortSignal): Promise<ImportJobDTO> {
    return this.request<ImportJobDTO>("/api/v1/imports/youtube", {
      method: "POST",
      body: payload,
      signal,
    });
  }

  importX(payload: ImportXJSONPayload, signal?: AbortSignal): Promise<ImportJobDTO> {
    return this.request<ImportJobDTO>("/api/v1/imports/x", {
      method: "POST",
      body: payload,
      signal,
    });
  }

  importForum(payload: ImportForumJSONPayload, signal?: AbortSignal): Promise<ImportJobDTO> {
    return this.request<ImportJobDTO>("/api/v1/imports/forum", {
      method: "POST",
      body: payload,
      signal,
    });
  }

  getImportJob(jobId: string, signal?: AbortSignal): Promise<ImportJobDTO> {
    return this.request<ImportJobDTO>(`/api/v1/imports/jobs/${encodeURIComponent(jobId)}`, {
      signal,
    });
  }
}

async function extractResponseError(resp: Response): Promise<string> {
  try {
    const data = (await resp.json()) as {
      detail?: string;
      title?: string;
      errors?: Array<{ message?: string; location?: string }>;
    };
    if (Array.isArray(data.errors) && data.errors.length > 0) {
      const first = data.errors[0];
      if (first?.message) {
        return first.location ? `${first.location}: ${first.message}` : first.message;
      }
    }
    if (data.detail) return data.detail;
    if (data.title) return data.title;
  } catch {
    // fallback to HTTP status
  }
  if (resp.status === 401) return "认证失败（401），请检查 API Token";
  if (resp.status === 403) return "权限不足（403），需要 read_write API Token";
  return `请求失败（HTTP ${resp.status}）`;
}

const NETWORK_ERROR_RE = /networkerror|failed to fetch|load failed|fetch failed/i;

export function formatFetchNetworkError(err: unknown, baseUrl: string): unknown {
  if (
    typeof err === "object" &&
    err !== null &&
    "name" in err &&
    (err as { name?: unknown }).name === "AbortError"
  ) {
    return err;
  }
  const isNetworkError =
    err instanceof TypeError ||
    (err instanceof Error && NETWORK_ERROR_RE.test(err.message));
  if (!isNetworkError) {
    return err instanceof Error ? err : new Error(String(err));
  }
  const raw = err instanceof Error && err.message ? err.message : "NetworkError";
  return new Error(
    `无法连接到 MarkHub（${baseUrl}）：${raw}。请检查：1) 扩展设置中是否已授予该站点的主机访问权限（Firefox / Zen 建议在独立设置页重新授权）；2) 服务器地址与端口是否正确；3) HTTPS 证书是否受浏览器信任；4) 代理、VPN 或反向代理配置是否拦截了请求。`,
  );
}
