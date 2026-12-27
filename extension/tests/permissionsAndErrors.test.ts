import { describe, expect, it, vi } from "vitest";
import { MarkHubApiClient, formatFetchNetworkError } from "../src/shared/apiClient";
import {
  ensureOriginPermission,
  openExtensionOptionsPage,
  requestOriginPermissions,
  type WebExtAPI,
} from "../src/shared/browser";

describe("Firefox/Zen MV3 host permissions (#101)", () => {
  it("invokes permissions.request synchronously without calling permissions.contains", async () => {
    let calledSynchronously = false;
    const contains = vi.fn(async () => true);
    const request = vi.fn(async () => {
      calledSynchronously = true;
      return true;
    });
    const ext: WebExtAPI = {
      permissions: { contains, request },
    };

    const promise = ensureOriginPermission("https://markhub.example.com/*", ext);
    // Must have been invoked synchronously before any await/microtask yield
    expect(calledSynchronously).toBe(true);
    expect(request).toHaveBeenCalledTimes(1);
    expect(request).toHaveBeenCalledWith({ origins: ["https://markhub.example.com/*"] });
    expect(contains).not.toHaveBeenCalled();
    await expect(promise).resolves.toBe(true);
  });

  it("batches and deduplicates multiple origins in a single permissions.request call", async () => {
    const contains = vi.fn(async () => false);
    const request = vi.fn(async () => true);
    const ext: WebExtAPI = {
      permissions: { contains, request },
    };

    const granted = await requestOriginPermissions(
      [
        "https://api.bilibili.com/*",
        "https://markhub.example.com/*",
        "https://api.bilibili.com/*",
        "  ",
      ],
      ext,
    );

    expect(granted).toBe(true);
    expect(contains).not.toHaveBeenCalled();
    expect(request).toHaveBeenCalledTimes(1);
    expect(request).toHaveBeenCalledWith({
      origins: ["https://api.bilibili.com/*", "https://markhub.example.com/*"],
    });
  });

  it("returns false (never swallows as true) when permissions.request returns false or throws", async () => {
    const deniedExt: WebExtAPI = {
      permissions: {
        contains: vi.fn(async () => false),
        request: vi.fn(async () => false),
      },
    };
    await expect(
      ensureOriginPermission("https://markhub.example.com/*", deniedExt),
    ).resolves.toBe(false);

    const throwingExt: WebExtAPI = {
      permissions: {
        contains: vi.fn(async () => false),
        request: vi.fn(async () => {
          throw new Error("permissions.request may only be called from a user input handler");
        }),
      },
    };
    await expect(
      ensureOriginPermission("https://markhub.example.com/*", throwingExt),
    ).resolves.toBe(false);
    await expect(
      requestOriginPermissions(["https://markhub.example.com/*"], throwingExt),
    ).resolves.toBe(false);
  });

  it("opens options.html via runtime.openOptionsPage with tabs.create fallback", async () => {
    const openOptionsPage = vi.fn(async () => {});
    await expect(
      openExtensionOptionsPage({ runtime: { sendMessage: vi.fn(), openOptionsPage } }),
    ).resolves.toBe(true);
    expect(openOptionsPage).toHaveBeenCalledTimes(1);

    const createTab = vi.fn(async () => ({ id: 9 }));
    const fallbackExt: WebExtAPI = {
      runtime: {
        sendMessage: vi.fn(),
        getURL: (path) => `moz-extension://ext-id/${path}`,
      },
      tabs: {
        query: vi.fn(),
        get: vi.fn(),
        create: createTab,
        sendMessage: vi.fn(),
      },
    };
    await expect(openExtensionOptionsPage(fallbackExt)).resolves.toBe(true);
    expect(createTab).toHaveBeenCalledWith({ url: "moz-extension://ext-id/options.html" });
  });
});

describe("MarkHubApiClient NetworkError guidance (#101)", () => {
  it("translates Firefox NetworkError into actionable Chinese troubleshooting hints", async () => {
    const client = new MarkHubApiClient({
      serverUrl: "https://markhub.example.com",
      apiToken: "mh_test_token",
      fetchImpl: vi.fn(async () => {
        throw new TypeError("NetworkError when attempting to fetch resource.");
      }),
    });

    await expect(client.getMe()).rejects.toThrow(/无法连接到 MarkHub（https:\/\/markhub\.example\.com）/);
    await expect(client.getMe()).rejects.toThrow(/主机访问权限/);
    await expect(client.getMe()).rejects.toThrow(/HTTPS 证书/);
  });

  it("translates Chromium Failed to fetch on thumbnail upload as well", async () => {
    const client = new MarkHubApiClient({
      serverUrl: "https://markhub.example.com",
      apiToken: "mh_test_token",
      fetchImpl: vi.fn(async () => {
        throw new TypeError("Failed to fetch");
      }),
    });

    await expect(
      client.uploadItemThumbnail("itm_1", new Uint8Array([1, 2, 3]), "image/webp"),
    ).rejects.toThrow(/无法连接到 MarkHub/);
  });

  it("preserves AbortError without rewriting it as a network error", () => {
    const abortErr = new DOMException("The operation was aborted.", "AbortError");
    const out = formatFetchNetworkError(abortErr, "https://markhub.example.com");
    expect(out).toBe(abortErr);
  });
});
