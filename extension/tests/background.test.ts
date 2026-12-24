import { describe, expect, it, vi } from "vitest";
import {
  BackgroundController,
  DEFAULT_ICON_PATHS,
  SAVED_ICON_PATHS,
} from "../src/background/controller";
import type { FetchLike } from "../src/shared/apiClient";
import type { WebExtAPI } from "../src/shared/browser";
import type { AIRecommendResponse, LocalLookupResult } from "../src/shared/messages";
import { ExtensionStorage, MemoryStorageArea } from "../src/shared/storage";
import { DEFAULT_BILIBILI_SYNC_OPTIONS, DEFAULT_SETTINGS } from "../src/shared/types";

function jsonResp(body: unknown, status = 200): Response {
  return new Response(JSON.stringify(body), {
    status,
    headers: { "Content-Type": "application/json" },
  });
}

function createMockExt() {
  const action = {
    setIcon: vi.fn(async () => {}),
    setBadgeText: vi.fn(async () => {}),
    setBadgeBackgroundColor: vi.fn(async () => {}),
    setTitle: vi.fn(async () => {}),
  };
  const alarms = {
    create: vi.fn(async () => {}),
    clear: vi.fn(async () => true),
  };
  const tabs = {
    query: vi.fn(async () => [{ id: 1, url: "https://www.bilibili.com/video/BV17x411w7KC" }]),
    get: vi.fn(async (id: number) => ({
      id,
      url: "https://www.bilibili.com/video/BV17x411w7KC",
    })),
    create: vi.fn(async (opts: { url: string }) => ({ id: 99, url: opts.url })),
    sendMessage: vi.fn(async () => null),
  };
  const ext: WebExtAPI = { action, alarms, tabs };
  return { ext, action, alarms, tabs };
}

describe("BackgroundController zero-telemetry browsing & lifecycle (A11 & A10)", () => {
  it("highlights saved pages purely from local cache with ZERO network calls while browsing (A11)", async () => {
    const storage = new ExtensionStorage(new MemoryStorageArea());
    const { ext, action } = createMockExt();

    let allowNetwork = true;
    const fetchSpy = vi.fn<FetchLike>(async (input) => {
      if (!allowNetwork) {
        throw new Error(`Unexpected browsing network request to ${String(input)}`);
      }
      const url = String(input);
      if (url.endsWith("/api/v1/items/canonical-keys")) {
        return jsonResp({
          keys: [
            {
              item_id: "itm_1",
              canonical_key: "bilibili:video:BV17x411w7KC",
              platform: "bilibili",
              kind: "video",
              folder_id: "fld_net",
            },
            {
              item_id: "itm_2",
              canonical_key: "github:repo:ogas1024/markhub",
              platform: "github",
              kind: "repo",
              folder_id: null,
            },
          ],
          total: 2,
        });
      }
      if (url.endsWith("/api/v1/folders")) {
        return jsonResp({
          structure_version: 1,
          inbox_count: 1,
          trash_count: 0,
          folders: [],
          tree: [
            {
              id: "fld_tech",
              parent_id: null,
              name: "技术",
              icon: "",
              sort_order: 0,
              is_private: false,
              item_count: 0,
              subtree_item_count: 1,
              children: [
                {
                  id: "fld_net",
                  parent_id: "fld_tech",
                  name: "家庭网络",
                  icon: "",
                  sort_order: 0,
                  is_private: false,
                  item_count: 1,
                  subtree_item_count: 1,
                  children: [],
                },
              ],
            },
            {
              id: "fld_priv",
              parent_id: null,
              name: "隐私目录",
              icon: "lock",
              sort_order: 1,
              is_private: true,
              item_count: 0,
              subtree_item_count: 0,
              children: [],
            },
          ],
        });
      }
      if (url.endsWith("/api/v1/tags")) {
        return jsonResp({
          tags: [
            {
              id: "tag_1",
              name: "tech/soft-router",
              aliases: ["软路由", "openwrt"],
              status: "formal",
            },
          ],
          stats: { formal_count: 1, draft_count: 0, overdue_draft_count: 0, needs_cleanup: false },
        });
      }
      if (url.endsWith("/api/v1/ai/status")) {
        return jsonResp({
          enabled: true,
          configured: true,
          recommend_enabled: true,
          enrich_enabled: true,
          enrich_paused: false,
          has_fallback: false,
          prompt_version: "v1",
        });
      }
      return jsonResp({}, 404);
    });

    const controller = new BackgroundController({ ext, storage, fetchImpl: fetchSpy });

    // 1. Save settings & perform initial cache sync
    const saveRes = await controller.saveSettings(
      {
        ...DEFAULT_SETTINGS,
        serverUrl: "https://markhub.example.com",
        apiToken: "mh_rw_token",
      },
      true,
    );
    expect(saveRes.ok).toBe(true);
    expect(fetchSpy).toHaveBeenCalledTimes(4);

    // 2. Cut off ALL network calls — browsing MUST remain 100% local!
    fetchSpy.mockClear();
    action.setIcon.mockClear();
    action.setBadgeText.mockClear();
    action.setTitle.mockClear();
    allowNetwork = false;

    const savedLookup = (await controller.handleMessage(
      {
        type: "CHECK_LOCAL_URL",
        url: "https://www.bilibili.com/video/BV17x411w7KC?spm_id_from=333&p=2",
        tabId: 42,
      },
    )) as LocalLookupResult;

    expect(savedLookup.saved).toBe(true);
    expect(savedLookup.folderPath).toBe("技术 / 家庭网络");
    expect(action.setIcon).toHaveBeenCalledWith({ tabId: 42, path: SAVED_ICON_PATHS });
    expect(action.setBadgeText).toHaveBeenCalledWith({ tabId: 42, text: "✓" });
    expect(action.setTitle).toHaveBeenCalledWith({
      tabId: 42,
      title: "MarkHub · 已收藏于 技术 / 家庭网络",
    });

    const unsavedLookup = await controller.evaluateTab(43, "https://example.org/never-saved");
    expect(unsavedLookup.saved).toBe(false);
    expect(action.setIcon).toHaveBeenCalledWith({ tabId: 43, path: DEFAULT_ICON_PATHS });
    expect(action.setBadgeText).toHaveBeenCalledWith({ tabId: 43, text: "" });

    // Private folder never calls third-party AI API
    const privateAiRes = (await controller.handleMessage({
      type: "GET_AI_RECOMMEND",
      payload: {
        url: "https://bank.example.com",
        title: "Bank",
        folder_id: "fld_priv",
      },
    })) as AIRecommendResponse;
    expect(privateAiRes.available).toBe(false);
    expect(privateAiRes.reason).toBe("private_folder");

    // ZERO network calls throughout browsing & private folder check!
    expect(fetchSpy).not.toHaveBeenCalled();
  });

  it("updates local hash cache optimistically on SAVE_ITEM and refreshes cache after Bilibili sync", async () => {
    const storage = new ExtensionStorage(new MemoryStorageArea());
    const { ext, action } = createMockExt();

    let canonicalKeysCalls = 0;
    const fetchSpy = vi.fn<FetchLike>(async (input) => {
      const url = String(input);
      if (url.endsWith("/api/v1/items")) {
        return jsonResp(
          {
            duplicate: false,
            item: {
              id: "itm_saved",
              url: "https://example.com/rust-guide",
              canonical_key: "url:example.com/rust-guide",
              platform: "web",
              kind: "link",
              title: "Rust Guide",
              original_title: "Rust Guide",
              note: "",
              folder_id: null,
              meta: {},
              capture_channel: "extension",
              created_at: "2026-12-24T04:00:00Z",
              updated_at: "2026-12-24T04:00:00Z",
              tags: [],
            },
          },
          201,
        );
      }
      if (url.includes("api.bilibili.com/x/web-interface/nav")) {
        return jsonResp({ code: 0, data: { isLogin: true, mid: 1, uname: "ogas" } });
      }
      if (url.includes("api.bilibili.com/x/v3/fav/folder/created/list-all")) {
        return jsonResp({ code: 0, data: { list: [{ id: 1, title: "默认" }] } });
      }
      if (url.includes("api.bilibili.com/x/v3/fav/resource/list")) {
        return jsonResp({
          code: 0,
          data: { has_more: false, medias: [{ id: 2, bvid: "BV1xx411c7mD", title: "Demo" }] },
        });
      }
      if (url.endsWith("/api/v1/imports/bilibili")) {
        return jsonResp({
          id: "job_9",
          kind: "import_bilibili",
          source: "bilibili",
          status: "done",
          attempts: 1,
          max_attempts: 3,
          report: {
            source: "bilibili",
            phase: "done",
            total: 1,
            processed: 1,
            created: 1,
            updated: 0,
            skipped: 0,
            tombstoned: 0,
            failed: 0,
            thumbnails_queued: 1,
            folders_created: 0,
            draft_tags_created: 1,
          },
          created_at: "2026-12-24T04:00:00Z",
          updated_at: "2026-12-24T04:00:00Z",
        });
      }
      if (url.endsWith("/api/v1/items/canonical-keys")) {
        canonicalKeysCalls += 1;
        return jsonResp({
          keys: [
            {
              item_id: "itm_bili_synced",
              canonical_key: "bilibili:video:BV1xx411c7mD",
              platform: "bilibili",
              kind: "video",
              folder_id: null,
            },
          ],
          total: 1,
        });
      }
      if (url.endsWith("/api/v1/folders")) {
        return jsonResp({ structure_version: 1, inbox_count: 1, trash_count: 0, folders: [], tree: [] });
      }
      if (url.endsWith("/api/v1/tags")) {
        return jsonResp({
          tags: [],
          stats: { formal_count: 0, draft_count: 0, overdue_draft_count: 0, needs_cleanup: false },
        });
      }
      if (url.endsWith("/api/v1/ai/status")) {
        return jsonResp({ enabled: false, configured: false, recommend_enabled: false });
      }
      return jsonResp({}, 200);
    });

    const controller = new BackgroundController({
      ext,
      storage,
      fetchImpl: fetchSpy,
      sleep: async () => {},
      biliTiming: { minJitterMs: 0, maxJitterMs: 0, pollIntervalMs: 0 },
    });

    await controller.saveSettings(
      { ...DEFAULT_SETTINGS, serverUrl: "https://markhub.example.com", apiToken: "mh_rw" },
      false,
    );

    await controller.handleMessage({
      type: "SAVE_ITEM",
      payload: { url: "https://example.com/rust-guide?utm_source=x", title: "Rust Guide" },
      tabId: 7,
    });

    const localHit = await controller.checkUrlLocally("https://example.com/rust-guide");
    expect(localHit.saved).toBe(true);
    expect(localHit.itemId).toBe("itm_saved");
    expect(action.setIcon).toHaveBeenCalledWith({ tabId: 7, path: SAVED_ICON_PATHS });

    // Trigger Bilibili sync and verify cache refreshes automatically on completion
    await controller.startBilibiliSync({
      ...DEFAULT_BILIBILI_SYNC_OPTIONS,
      includeCollectedFolders: false,
      includeFollowings: false,
    });
    const finalBili = await controller.waitForBilibiliSync();
    expect(finalBili?.status).toBe("done");
    expect(canonicalKeysCalls).toBe(1);

    const syncedHit = await controller.checkUrlLocally("https://www.bilibili.com/video/BV1xx411c7mD");
    expect(syncedHit.saved).toBe(true);
    expect(syncedHit.itemId).toBe("itm_bili_synced");
  });

  it("ignores legacy tagDisplayMode key when loading existing ExtensionSettings", async () => {
    const area = new MemoryStorageArea();
    await area.set({
      "markhub:settings": {
        serverUrl: "https://markhub.example.com",
        apiToken: "mh_legacy",
        aiRecommendEnabled: false,
        platformIndicatorMode: "saved_only",
        tagDisplayMode: "zh",
        syncIntervalMinutes: 15,
      },
    });
    const storage = new ExtensionStorage(area);
    const loaded = await storage.getSettings();
    expect(loaded).toEqual({
      serverUrl: "https://markhub.example.com",
      apiToken: "mh_legacy",
      aiRecommendEnabled: false,
      platformIndicatorMode: "saved_only",
      syncIntervalMinutes: 15,
    });
    expect("tagDisplayMode" in loaded).toBe(false);
  });
});
