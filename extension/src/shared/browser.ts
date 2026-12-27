/**
 * Cross-browser WebExtension API compatibility shim.
 *
 * Works seamlessly on Zen Browser / Firefox MV3 (native `browser.*` Promises)
 * and Chromium / Chrome MV3 (`chrome.*` Promises).
 */

export interface WebExtStorageArea {
  get(keys?: string | string[] | Record<string, unknown> | null): Promise<Record<string, unknown>>;
  set(items: Record<string, unknown>): Promise<void>;
  remove(keys: string | string[]): Promise<void>;
}

export interface WebExtTab {
  id?: number;
  windowId?: number;
  url?: string;
  title?: string;
  active?: boolean;
  status?: string;
  openerTabId?: number;
}

export interface CaptureVisibleTabOptions {
  format?: "jpeg" | "png";
  quality?: number;
}

export interface WebExtAPI {
  storage?: {
    local: WebExtStorageArea;
  };
  tabs?: {
    query(queryInfo: { active?: boolean; currentWindow?: boolean }): Promise<WebExtTab[]>;
    get(tabId: number): Promise<WebExtTab>;
    create(createProperties: { url: string }): Promise<WebExtTab>;
    sendMessage(tabId: number, message: unknown): Promise<unknown>;
    captureVisibleTab?: (
      windowId?: number,
      options?: CaptureVisibleTabOptions,
    ) => Promise<string>;
    onCreated?: { addListener(cb: (tab: WebExtTab) => void): void };
    onRemoved?: { addListener(cb: (tabId: number) => void): void };
    onActivated?: { addListener(cb: (activeInfo: { tabId: number }) => void): void };
    onUpdated?: {
      addListener(
        cb: (tabId: number, changeInfo: { url?: string; status?: string }, tab: WebExtTab) => void,
      ): void;
    };
  };
  action?: {
    setIcon(details: { tabId?: number; path: Record<string, string> }): Promise<void>;
    setBadgeText(details: { tabId?: number; text: string }): Promise<void>;
    setBadgeBackgroundColor(details: { tabId?: number; color: string }): Promise<void>;
    setTitle(details: { tabId?: number; title: string }): Promise<void>;
  };
  runtime?: {
    sendMessage(message: unknown): Promise<unknown>;
    openOptionsPage?: () => Promise<void>;
    getURL?: (path: string) => string;
    onMessage?: {
      addListener(
        cb: (
          message: unknown,
          sender: { tab?: WebExtTab },
          sendResponse: (response?: unknown) => void,
        ) => boolean | Promise<unknown> | void,
      ): void;
    };
    onInstalled?: { addListener(cb: () => void): void };
    onStartup?: { addListener(cb: () => void): void };
  };
  alarms?: {
    create(name: string, alarmInfo: { periodInMinutes: number }): void | Promise<void>;
    clear(name: string): Promise<boolean>;
    onAlarm?: { addListener(cb: (alarm: { name: string }) => void): void };
  };
  permissions?: {
    contains(permissions: { origins: string[] }): Promise<boolean>;
    request(permissions: { origins: string[] }): Promise<boolean>;
  };
}

export function getWebExt(): WebExtAPI {
  const g = globalThis as unknown as { browser?: WebExtAPI; chrome?: WebExtAPI };
  return g.browser ?? g.chrome ?? {};
}

export function normalizeServerUrl(raw: string): string {
  const trimmed = raw.trim();
  if (!trimmed) return "";
  const parsed = new URL(trimmed);
  if (parsed.protocol !== "http:" && parsed.protocol !== "https:") {
    throw new Error("服务器地址必须以 http:// 或 https:// 开头");
  }
  const cleanPath = parsed.pathname.replace(/\/+$/, "");
  return `${parsed.origin}${cleanPath}`;
}

export function originMatchPattern(rawUrl: string): string | null {
  try {
    const parsed = new URL(rawUrl.trim());
    if (parsed.protocol !== "http:" && parsed.protocol !== "https:") {
      return null;
    }
    return `${parsed.origin}/*`;
  } catch {
    return null;
  }
}

/**
 * Checks whether a tab URL belongs to the user's configured MarkHub instance origin (and base path).
 */
export function isMarkHubServerUrl(
  rawUrl: string | undefined | null,
  serverUrl: string | undefined | null,
): boolean {
  if (!rawUrl || !serverUrl) return false;
  try {
    const candidate = new URL(rawUrl);
    const base = new URL(normalizeServerUrl(serverUrl));
    if (candidate.origin !== base.origin) return false;
    const basePath = base.pathname.replace(/\/+$/, "");
    if (!basePath) return true;
    return candidate.pathname === basePath || candidate.pathname.startsWith(`${basePath}/`);
  } catch {
    return false;
  }
}

export async function hasOriginPermissions(
  origins: string[],
  ext: WebExtAPI = getWebExt(),
): Promise<boolean> {
  if (!ext.permissions?.contains) {
    return true;
  }
  try {
    return await ext.permissions.contains({ origins });
  } catch {
    return true;
  }
}

export async function requestOriginPermissions(
  origins: string[],
  ext: WebExtAPI = getWebExt(),
): Promise<boolean> {
  const unique = Array.from(new Set(origins.map((o) => o.trim()).filter(Boolean)));
  if (unique.length === 0 || !ext.permissions?.request) {
    return true;
  }
  try {
    // Must be called synchronously inside a user-gesture handler (no preceding await such as
    // permissions.contains) so Firefox / Zen MV3 preserves the user-input context.
    return Boolean(await ext.permissions.request({ origins: unique }));
  } catch {
    return false;
  }
}

/**
 * Requests Firefox/Zen MV3 host permission for a single origin directly inside a user gesture.
 * Does not call `permissions.contains()` first (which breaks Firefox/Zen user-gesture propagation)
 * and never swallows denial/throw as `true`.
 */
export function ensureOriginPermission(
  originPattern: string,
  ext: WebExtAPI = getWebExt(),
): Promise<boolean> {
  return requestOriginPermissions([originPattern], ext);
}

export async function openExtensionOptionsPage(ext: WebExtAPI = getWebExt()): Promise<boolean> {
  if (ext.runtime?.openOptionsPage) {
    try {
      await ext.runtime.openOptionsPage();
      return true;
    } catch {
      // fall through to tabs.create
    }
  }
  if (ext.runtime?.getURL && ext.tabs?.create) {
    try {
      await ext.tabs.create({ url: ext.runtime.getURL("options.html") });
      return true;
    } catch {
      return false;
    }
  }
  return false;
}
