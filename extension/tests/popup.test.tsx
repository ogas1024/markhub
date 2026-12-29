import { cleanup, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";
import { PopupApp } from "../src/popup/App";
import type { ExtMessage, PopupBootstrapResponse } from "../src/shared/messages";
import {
  DEFAULT_BILIBILI_SYNC_OPTIONS,
  DEFAULT_SETTINGS,
  IDLE_BILIBILI_SYNC_STATE,
} from "../src/shared/types";

afterEach(() => {
  cleanup();
});

function buildBootstrap(overrides: Partial<PopupBootstrapResponse> = {}): PopupBootstrapResponse {
  return {
    settings: {
      ...DEFAULT_SETTINGS,
      serverUrl: "https://markhub.example.com",
      apiToken: "mh_rw_token",
    },
    lookup: {
      supported: true,
      configured: true,
      saved: false,
      normalizedUrl: "https://github.com/ogas1024/markhub",
      canonicalKey: "github:repo:ogas1024/markhub",
      platform: "github",
      kind: "repo",
      isPlatformEntity: true,
      indicatorMode: "always",
    },
    folders: [
      {
        id: "fld_tech",
        parentId: null,
        name: "技术",
        path: "技术",
        depth: 0,
        isPrivate: false,
        itemCount: 3,
      },
      {
        id: "fld_priv",
        parentId: null,
        name: "私人财务",
        path: "私人财务",
        depth: 0,
        isPrivate: true,
        itemCount: 1,
      },
    ],
    tags: [
      {
        id: "tag_sr",
        name: "tech/soft-router",
        aliases: ["软路由", "openwrt"],
        status: "formal",
        total_item_count: 10,
      },
    ],
    aiStatus: {
      enabled: true,
      configured: true,
      recommendEnabled: true,
      checkedAt: "2026-12-24T04:00:00Z",
    },
    cacheMeta: {
      syncedAt: "2026-12-24T04:00:00Z",
      total: 3200,
    },
    biliSyncState: IDLE_BILIBILI_SYNC_STATE,
    biliSyncOptions: DEFAULT_BILIBILI_SYNC_OPTIONS,
    ...overrides,
  };
}

describe("Popup UI flows (F-EXT-1, F-EXT-2, F-EXT-4, A10, A11)", () => {
  it("shows async AI recommendation, supports bilingual tag + draft creation, and saves item", async () => {
    const messages: ExtMessage[] = [];
    const sendMessage = vi.fn(async (msg: ExtMessage) => {
      messages.push(msg);
      if (msg.type === "GET_POPUP_BOOTSTRAP") {
        return buildBootstrap();
      }
      if (msg.type === "GET_AI_RECOMMEND") {
        return {
          available: true,
          folder: { id: "fld_tech", name: "技术", path: "技术", reason: "开源项目" },
          tags: [{ id: "tag_sr", name: "tech/soft-router" }],
        };
      }
      if (msg.type === "SAVE_ITEM") {
        return {
          ok: true,
          result: {
            duplicate: false,
            item: {
              id: "itm_created",
              url: msg.payload.url,
              canonical_key: "github:repo:ogas1024/markhub",
              platform: "github",
              kind: "repo",
              title: msg.payload.title || "MarkHub",
              original_title: "MarkHub",
              note: msg.payload.note || "",
              folder_id: msg.payload.folder_id ?? null,
              meta: {},
              capture_channel: "extension",
              created_at: "2026-12-24T04:00:00Z",
              updated_at: "2026-12-24T04:00:00Z",
              tags: [],
            },
          },
        };
      }
      return { ok: true };
    });

    render(
      <PopupApp
        initialTabMeta={{
          tabId: 11,
          pageMeta: {
            url: "https://github.com/ogas1024/markhub",
            title: "ogas1024/markhub",
            description: "Personal bookmark library",
            thumbnailUrl: "https://opengraph.githubassets.com/1/ogas1024/markhub",
          },
        }}
        sendMessageOverride={sendMessage}
      />,
    );

    // Async AI recommendation appears and can be accepted in one click
    await waitFor(() => {
      expect(screen.getByTestId("ai-recommend-box")).toBeInTheDocument();
      expect(screen.getByText("一键采纳")).toBeInTheDocument();
    });
    fireEvent.click(screen.getByText("一键采纳"));

    // Type a brand new tag and press Enter to zero-friction create a Draft Tag
    const tagInput = screen.getByLabelText(/虚线为草稿标签/);
    fireEvent.change(tagInput, { target: { value: "自托管书签" } });
    fireEvent.keyDown(tagInput, { key: "Enter" });
    expect(screen.getByText("#自托管书签")).toBeInTheDocument();

    // Add personal note and save
    fireEvent.change(screen.getByLabelText(/个人笔记/), { target: { value: "核心书签库" } });
    fireEvent.click(screen.getByRole("button", { name: "保存到 MarkHub" }));

    await waitFor(() => {
      expect(screen.getByText("已保存到 MarkHub")).toBeInTheDocument();
    });

    const saveMsg = messages.find((m) => m.type === "SAVE_ITEM");
    expect(saveMsg).toMatchObject({
      type: "SAVE_ITEM",
      tabId: 11,
      payload: {
        url: "https://github.com/ogas1024/markhub",
        folder_id: "fld_tech",
        tag_ids: ["tag_sr"],
        tag_names: ["自托管书签"],
        note: "核心书签库",
        capture_channel: "extension",
      },
    });
  });

  it("silently degrades AI recommendation when AI is unavailable/unreachable (A10)", async () => {
    const sendMessage = vi.fn(async (msg: ExtMessage) => {
      if (msg.type === "GET_POPUP_BOOTSTRAP") {
        return buildBootstrap();
      }
      if (msg.type === "GET_AI_RECOMMEND") {
        return { available: false, degraded: true, reason: "unreachable", tags: [] };
      }
      return { ok: true };
    });

    render(
      <PopupApp
        initialTabMeta={{
          tabId: 12,
          pageMeta: {
            url: "https://example.com/post",
            title: "Example Post",
            description: "",
            thumbnailUrl: "",
          },
        }}
        sendMessageOverride={sendMessage}
      />,
    );

    await waitFor(() => {
      expect(screen.getByRole("button", { name: "保存到 MarkHub" })).toBeEnabled();
    });
    expect(screen.queryByTestId("ai-recommend-box")).not.toBeInTheDocument();
    expect(screen.queryByRole("alert")).not.toBeInTheDocument();
  });

  it("shows already-saved folder and one-click hint append for Bilibili video part/timestamp", async () => {
    const sendMessage = vi.fn(async (msg: ExtMessage) => {
      if (msg.type === "GET_POPUP_BOOTSTRAP") {
        return buildBootstrap({
          lookup: {
            supported: true,
            configured: true,
            saved: true,
            itemId: "itm_bili",
            folderId: "fld_tech",
            folderPath: "技术",
            platform: "bilibili",
            kind: "video",
            hints: { p: "2", t: "120" },
            suggestedNoteAppend:
              "P2 · t=120 (https://www.bilibili.com/video/BV17x411w7KC?p=2&t=120)",
          },
        });
      }
      if (msg.type === "GET_ITEM_DETAIL") {
        return {
          ok: true,
          item: {
            id: "itm_bili",
            url: "https://www.bilibili.com/video/BV17x411w7KC",
            canonical_key: "bilibili:video:BV17x411w7KC",
            platform: "bilibili",
            kind: "video",
            title: "OpenWrt 指南",
            original_title: "OpenWrt 指南",
            note: "老笔记",
            folder_id: "fld_tech",
            folder_name: "技术",
            meta: {},
            capture_channel: "extension",
            created_at: "2026-12-24T04:00:00Z",
            updated_at: "2026-12-24T04:00:00Z",
            tags: [],
          },
        };
      }
      if (msg.type === "UPDATE_ITEM") {
        return {
          ok: true,
          item: {
            id: "itm_bili",
            url: "https://www.bilibili.com/video/BV17x411w7KC",
            canonical_key: "bilibili:video:BV17x411w7KC",
            platform: "bilibili",
            kind: "video",
            title: "OpenWrt 指南",
            original_title: "OpenWrt 指南",
            note: "老笔记\n- P2 · t=120 (https://www.bilibili.com/video/BV17x411w7KC?p=2&t=120)",
            folder_id: "fld_tech",
            folder_name: "技术",
            meta: {},
            capture_channel: "extension",
            created_at: "2026-12-24T04:00:00Z",
            updated_at: "2026-12-24T04:00:00Z",
            tags: [],
          },
        };
      }
      return { ok: true };
    });

    render(
      <PopupApp
        initialTabMeta={{
          tabId: 15,
          pageMeta: {
            url: "https://www.bilibili.com/video/BV17x411w7KC?p=2&t=120",
            title: "OpenWrt 指南",
            description: "",
            thumbnailUrl: "",
          },
        }}
        sendMessageOverride={sendMessage}
      />,
    );

    await waitFor(() => {
      expect(screen.getByText(/已收藏 · 技术/)).toBeInTheDocument();
      expect(screen.getByRole("button", { name: /追加到笔记/ })).toBeInTheDocument();
    });

    fireEvent.click(screen.getByRole("button", { name: /追加到笔记/ }));

    await waitFor(() => {
      expect(screen.getByText(/已将当前分 P \/ 时间点 \/ 楼层追加到笔记/)).toBeInTheDocument();
    });
    expect(sendMessage).toHaveBeenCalledWith(
      expect.objectContaining({
        type: "UPDATE_ITEM",
        itemId: "itm_bili",
        payload: {
          append_note: "P2 · t=120 (https://www.bilibili.com/video/BV17x411w7KC?p=2&t=120)",
        },
      }),
    );
  });

  it("starts Bilibili one-click sync from Bilibili Sync tab and displays privacy notice & progress", async () => {
    const sendMessage = vi.fn(async (msg: ExtMessage) => {
      if (msg.type === "GET_POPUP_BOOTSTRAP") {
        return buildBootstrap();
      }
      if (msg.type === "START_BILIBILI_SYNC") {
        return {
          ok: true,
          state: {
            status: "done",
            phase: "done",
            detail: "同步完成：新增 12、补全 0、跳过 4、墓碑拦截 1",
            accountName: "ogas",
            foldersFound: 2,
            foldersDone: 2,
            videosCollected: 15,
            followingsCollected: 2,
            importReport: {
              source: "bilibili",
              phase: "done",
              total: 17,
              processed: 17,
              created: 12,
              updated: 0,
              skipped: 4,
              tombstoned: 1,
              failed: 0,
              thumbnails_queued: 12,
              folders_created: 0,
              draft_tags_created: 2,
            },
          },
        };
      }
      return { ok: true };
    });

    render(
      <PopupApp
        initialTabMeta={{
          tabId: 16,
          pageMeta: {
            url: "https://www.bilibili.com/video/BV17x411w7KC",
            title: "Test",
            description: "",
            thumbnailUrl: "",
          },
        }}
        sendMessageOverride={sendMessage}
      />,
    );

    await waitFor(() => {
      expect(screen.getByRole("button", { name: /B 站同步/ })).toBeInTheDocument();
    });

    fireEvent.click(screen.getByRole("button", { name: /B 站同步/ }));
    expect(screen.getByText(/Cookie 永不离开本机/)).toBeInTheDocument();

    fireEvent.click(screen.getByRole("button", { name: /一键同步 B 站到 MarkHub/ }));

    await waitFor(() => {
      expect(screen.getByTestId("bili-sync-progress")).toBeInTheDocument();
      expect(screen.getByText("同步完成")).toBeInTheDocument();
      expect(screen.getByText("新增 12")).toBeInTheDocument();
      expect(screen.getByText("墓碑拦截 1")).toBeInTheDocument();
    });
  });

  it("tests connection, saves settings, and warns when using a read_only API token", async () => {
    const sendMessage = vi.fn(async (msg: ExtMessage) => {
      if (msg.type === "GET_POPUP_BOOTSTRAP") {
        return buildBootstrap({
          settings: { ...DEFAULT_SETTINGS },
          lookup: { supported: true, configured: false, saved: false },
          cacheMeta: { syncedAt: null, total: 0 },
        });
      }
      if (msg.type === "TEST_CONNECTION") {
        return {
          ok: true,
          me: {
            actor: "zen-ro",
            auth_method: "token",
            scope: "read_only",
            totp_enabled: false,
          },
        };
      }
      if (msg.type === "SAVE_SETTINGS") {
        return { ok: true };
      }
      return { ok: true };
    });

    render(
      <PopupApp
        initialTabMeta={{
          tabId: 17,
          pageMeta: {
            url: "https://example.com",
            title: "Example",
            description: "",
            thumbnailUrl: "",
          },
        }}
        sendMessageOverride={sendMessage}
      />,
    );

    // Unconfigured popup opens straight to Settings tab
    await waitFor(() => {
      expect(screen.getByLabelText("服务器地址")).toBeInTheDocument();
    });

    fireEvent.change(screen.getByLabelText("服务器地址"), {
      target: { value: "https://markhub.example.com" },
    });
    fireEvent.change(screen.getByLabelText(/API Token/), {
      target: { value: "mh_ro_token" },
    });
    fireEvent.click(screen.getByRole("button", { name: "保存并测试连接" }));

    await waitFor(() => {
      expect(screen.getByText(/当前 Token 为 read_only/)).toBeInTheDocument();
    });
    expect(sendMessage).toHaveBeenCalledWith({
      type: "TEST_CONNECTION",
      serverUrl: "https://markhub.example.com",
      apiToken: "mh_ro_token",
    });
    expect(sendMessage).toHaveBeenCalledWith(
      expect.objectContaining({
        type: "SAVE_SETTINGS",
        triggerSync: true,
      }),
    );
  });

  it("#52: TagInput shows muted parenthesized alias on alias match, clean primary highlight on name match, and no tagDisplayMode setting", async () => {
    const sendMessage = vi.fn(async (msg: ExtMessage) => {
      if (msg.type === "GET_POPUP_BOOTSTRAP") {
        return buildBootstrap({
          aiStatus: { enabled: false, configured: false, recommendEnabled: false, checkedAt: null },
        });
      }
      return { ok: true };
    });

    render(
      <PopupApp
        initialTabMeta={{
          tabId: 18,
          pageMeta: {
            url: "https://example.com/openwrt",
            title: "OpenWrt",
            description: "",
            thumbnailUrl: "",
          },
        }}
        sendMessageOverride={sendMessage}
      />,
    );

    const tagInput = await screen.findByLabelText(/标签/);
    fireEvent.focus(tagInput);

    // Alias hit displays #primary + muted parenthesized (软路由) with subtle <mark>
    fireEvent.change(tagInput, { target: { value: "软路由" } });
    const aliasMark = await screen.findByText("软路由");
    expect(aliasMark.tagName.toLowerCase()).toBe("mark");
    expect(aliasMark).toHaveClass("mh-mark-alias");
    const aliasOption = aliasMark.closest("button");
    expect(aliasOption?.textContent).toContain("#tech/soft-router");
    expect(aliasOption?.textContent).toContain("(软路由)");

    // Primary name hit highlights primary name without rendering alias clutter
    fireEvent.change(tagInput, { target: { value: "soft-router" } });
    const primaryMark = await screen.findByText("soft-router");
    expect(primaryMark.tagName.toLowerCase()).toBe("mark");
    expect(primaryMark).toHaveClass("mh-mark-primary");
    const primaryOption = primaryMark.closest("button");
    expect(primaryOption?.textContent).toContain("#tech/soft-router");
    expect(primaryOption?.textContent).not.toContain("(软路由)");

    // Settings tab no longer renders tagDisplayMode dropdown
    fireEvent.click(screen.getByRole("button", { name: /设置/ }));
    expect(await screen.findByLabelText("服务器地址")).toBeInTheDocument();
    expect(screen.queryByLabelText(/标签主显示/)).not.toBeInTheDocument();
  });

  it("#64: supports manual thumbnail capture on saved items and auto-capture opt-out toggle in settings", async () => {
    const messages: ExtMessage[] = [];
    const sendMessage = vi.fn(async (msg: ExtMessage) => {
      messages.push(msg);
      if (msg.type === "GET_POPUP_BOOTSTRAP") {
        return buildBootstrap({
          lookup: {
            supported: true,
            configured: true,
            saved: true,
            itemId: "itm_spa",
            folderId: "fld_tech",
            folderPath: "技术",
            hasThumbnail: true,
            platform: "web",
            kind: "link",
          },
        });
      }
      if (msg.type === "GET_ITEM_DETAIL") {
        return {
          ok: true,
          item: {
            id: "itm_spa",
            url: "https://spa.example.com/app",
            canonical_key: "url:spa.example.com/app",
            platform: "web",
            kind: "link",
            title: "Private SPA",
            original_title: "Private SPA",
            note: "",
            folder_id: "fld_tech",
            folder_name: "技术",
            thumbnail_path: "ab/itm_spa.webp",
            meta: {},
            capture_channel: "extension",
            created_at: "2026-12-25T00:00:00Z",
            updated_at: "2026-12-25T00:00:00Z",
            tags: [],
          },
        };
      }
      if (msg.type === "CAPTURE_ITEM_THUMBNAIL") {
        return {
          ok: true,
          item: {
            id: "itm_spa",
            url: "https://spa.example.com/app",
            canonical_key: "url:spa.example.com/app",
            platform: "web",
            kind: "link",
            title: "Private SPA",
            original_title: "Private SPA",
            note: "",
            folder_id: "fld_tech",
            folder_name: "技术",
            thumbnail_path: "ab/itm_spa.webp",
            meta: { thumbnail_kind: "cover", thumbnail_source: "upload" },
            capture_channel: "extension",
            created_at: "2026-12-25T00:00:00Z",
            updated_at: "2026-12-25T00:05:00Z",
            tags: [],
          },
        };
      }
      if (msg.type === "TEST_CONNECTION") {
        return {
          ok: true,
          me: { actor: "zen-rw", auth_method: "token", scope: "read_write", totp_enabled: false },
        };
      }
      if (msg.type === "SAVE_SETTINGS") {
        return { ok: true };
      }
      return { ok: true };
    });

    render(
      <PopupApp
        initialTabMeta={{
          tabId: 55,
          pageMeta: {
            url: "https://spa.example.com/app",
            title: "Private SPA",
            description: "",
            thumbnailUrl: "",
          },
        }}
        sendMessageOverride={sendMessage}
      />,
    );

    const captureBtn = await screen.findByRole("button", { name: /截取当前页更新缩略图/ });
    fireEvent.click(captureBtn);

    await waitFor(() => {
      expect(screen.getByText("已截取当前页并更新缩略图")).toBeInTheDocument();
    });
    expect(messages).toContainEqual({
      type: "CAPTURE_ITEM_THUMBNAIL",
      itemId: "itm_spa",
      tabId: 55,
    });

    // Switch to Settings tab and opt out of automatic thumbnail capture
    fireEvent.click(screen.getByRole("button", { name: /设置/ }));
    const autoCaptureCheckbox = await screen.findByLabelText(/从 MarkHub 打开缺失缩略图的已收藏网页时/);
    expect(autoCaptureCheckbox).toBeChecked();
    fireEvent.click(autoCaptureCheckbox);
    expect(autoCaptureCheckbox).not.toBeChecked();

    fireEvent.click(screen.getByRole("button", { name: "保存并测试连接" }));
    await waitFor(() => {
      expect(messages).toContainEqual(
        expect.objectContaining({
          type: "SAVE_SETTINGS",
          settings: expect.objectContaining({
            autoCaptureThumbnail: false,
          }),
        }),
      );
    });
  });

  it("#101: SettingsPanel blocks TEST_CONNECTION on host permission denial/throw and offers options page", async () => {
    const contains = vi.fn(async () => true);
    const request = vi.fn(async () => {
      throw new Error("permissions.request may only be called from a user input handler");
    });
    const openOptionsPage = vi.fn(async () => {});
    const sendMessage = vi.fn(async (msg: ExtMessage) => {
      if (msg.type === "GET_POPUP_BOOTSTRAP") {
        return buildBootstrap({
          settings: { ...DEFAULT_SETTINGS },
          lookup: { supported: true, configured: false, saved: false },
          cacheMeta: { syncedAt: null, total: 0 },
        });
      }
      return { ok: true };
    });

    render(
      <PopupApp
        ext={{
          permissions: { contains, request },
          runtime: { sendMessage, openOptionsPage },
        }}
        initialTabMeta={{
          tabId: 71,
          pageMeta: {
            url: "https://example.com",
            title: "Example",
            description: "",
            thumbnailUrl: "",
          },
        }}
        sendMessageOverride={sendMessage}
      />,
    );

    await waitFor(() => {
      expect(screen.getByLabelText("服务器地址")).toBeInTheDocument();
    });
    contains.mockClear();

    fireEvent.change(screen.getByLabelText("服务器地址"), {
      target: { value: "https://markhub.example.com" },
    });
    fireEvent.change(screen.getByLabelText(/API Token/), {
      target: { value: "mh_rw_token" },
    });
    fireEvent.click(screen.getByRole("button", { name: "保存并测试连接" }));

    // permissions.request must be invoked directly without calling permissions.contains first
    expect(request).toHaveBeenCalledTimes(1);
    expect(request).toHaveBeenCalledWith({ origins: ["https://markhub.example.com/*"] });
    expect(contains).not.toHaveBeenCalled();

    await waitFor(() => {
      expect(screen.getByRole("alert")).toHaveTextContent(/未授予访问 https:\/\/markhub\.example\.com\/\* 的主机权限/);
    });
    expect(sendMessage).not.toHaveBeenCalledWith(expect.objectContaining({ type: "TEST_CONNECTION" }));
    expect(sendMessage).not.toHaveBeenCalledWith(expect.objectContaining({ type: "SAVE_SETTINGS" }));

    fireEvent.click(screen.getByRole("button", { name: /打开独立设置页/ }));
    expect(openOptionsPage).toHaveBeenCalledTimes(1);
  });

  it("#101: BilibiliSyncPanel batches Bilibili + MarkHub origins into a single permissions.request call", async () => {
    const contains = vi.fn(async () => false);
    const request = vi.fn(async () => false);
    const openOptionsPage = vi.fn(async () => {});
    const sendMessage = vi.fn(async (msg: ExtMessage) => {
      if (msg.type === "GET_POPUP_BOOTSTRAP") {
        return buildBootstrap();
      }
      return { ok: true };
    });

    render(
      <PopupApp
        ext={{
          permissions: { contains, request },
          runtime: { sendMessage, openOptionsPage },
        }}
        initialTabMeta={{
          tabId: 72,
          pageMeta: {
            url: "https://www.bilibili.com/video/BV17x411w7KC",
            title: "Test",
            description: "",
            thumbnailUrl: "",
          },
        }}
        sendMessageOverride={sendMessage}
      />,
    );

    await waitFor(() => {
      expect(screen.getByRole("button", { name: /B 站同步/ })).toBeInTheDocument();
    });
    fireEvent.click(screen.getByRole("button", { name: /B 站同步/ }));
    fireEvent.click(screen.getByRole("button", { name: /一键同步 B 站到 MarkHub/ }));

    expect(request).toHaveBeenCalledTimes(1);
    expect(request).toHaveBeenCalledWith({
      origins: ["https://api.bilibili.com/*", "https://markhub.example.com/*"],
    });
    expect(contains).not.toHaveBeenCalled();

    await waitFor(() => {
      expect(screen.getByRole("alert")).toHaveTextContent(/未授予访问/);
    });
    expect(sendMessage).not.toHaveBeenCalledWith(expect.objectContaining({ type: "START_BILIBILI_SYNC" }));

    fireEvent.click(screen.getByRole("button", { name: /打开独立设置页/ }));
    expect(openOptionsPage).toHaveBeenCalledTimes(1);
  });

  it("#112: SavePanel uses FolderTreeSelect and clears AI suggestion when selecting a private folder", async () => {
    const sendMessage = vi.fn(async (msg: ExtMessage) => {
      if (msg.type === "GET_POPUP_BOOTSTRAP") {
        return buildBootstrap({
          folders: [
            {
              id: "fld_tech",
              parentId: null,
              name: "技术",
              path: "技术",
              depth: 0,
              isPrivate: false,
              itemCount: 3,
            },
            {
              id: "fld_net",
              parentId: "fld_tech",
              name: "家庭网络",
              path: "技术 / 家庭网络",
              depth: 1,
              isPrivate: false,
              itemCount: 2,
            },
            {
              id: "fld_priv",
              parentId: null,
              name: "私人财务",
              path: "私人财务",
              depth: 0,
              isPrivate: true,
              itemCount: 1,
            },
          ],
        });
      }
      if (msg.type === "GET_AI_RECOMMEND") {
        return {
          available: true,
          folder: { id: "fld_tech", name: "技术", path: "技术", reason: "开源项目" },
          tags: [],
        };
      }
      return { ok: true };
    });

    render(
      <PopupApp
        initialTabMeta={{
          tabId: 80,
          pageMeta: {
            url: "https://github.com/ogas1024/markhub",
            title: "ogas1024/markhub",
            description: "Personal bookmark library",
            thumbnailUrl: "",
          },
        }}
        sendMessageOverride={sendMessage}
      />,
    );

    await waitFor(() => {
      expect(screen.getByTestId("ai-recommend-box")).toBeInTheDocument();
    });

    // Folder trigger is a tree dropdown button, not a native <select>
    const folderTrigger = screen.getByLabelText(/文件夹/);
    expect(folderTrigger.tagName.toLowerCase()).toBe("button");
    expect(folderTrigger).toHaveAttribute("aria-expanded", "false");

    // Select private folder -> AI box clears and privacy notice appears
    fireEvent.click(folderTrigger);
    fireEvent.click(screen.getByRole("option", { name: /私人财务/ }));

    expect(screen.queryByTestId("ai-recommend-box")).not.toBeInTheDocument();
    expect(screen.getByText(/隐私文件夹（不调用 AI）/)).toBeInTheDocument();
    expect(folderTrigger).toHaveTextContent("私人财务");
  });

  it("#112: PageCollectPanel and BilibiliSyncPanel use FolderTreeSelect for target folder", async () => {
    const messages: ExtMessage[] = [];
    const sendMessage = vi.fn(async (msg: ExtMessage) => {
      messages.push(msg);
      if (msg.type === "GET_POPUP_BOOTSTRAP") {
        return buildBootstrap({
          folders: [
            {
              id: "fld_tech",
              parentId: null,
              name: "技术",
              path: "技术",
              depth: 0,
              isPrivate: false,
              itemCount: 3,
            },
            {
              id: "fld_net",
              parentId: "fld_tech",
              name: "家庭网络",
              path: "技术 / 家庭网络",
              depth: 1,
              isPrivate: false,
              itemCount: 2,
            },
          ],
        });
      }
      if (msg.type === "PUSH_COLLECTED_BATCH") {
        return {
          ok: true,
          job: {
            id: "job_1",
            kind: "import_youtube",
            source: "youtube",
            status: "done",
            attempts: 1,
            max_attempts: 3,
            report: {
              source: "youtube",
              phase: "done",
              total: 2,
              processed: 2,
              created: 2,
              updated: 0,
              skipped: 0,
              tombstoned: 0,
              failed: 0,
              thumbnails_queued: 0,
              folders_created: 0,
              draft_tags_created: 0,
            },
            created_at: "2026-12-29T00:00:00Z",
            updated_at: "2026-12-29T00:00:00Z",
          },
        };
      }
      if (msg.type === "START_BILIBILI_SYNC") {
        return { ok: true, state: IDLE_BILIBILI_SYNC_STATE };
      }
      return { ok: true };
    });

    const tabsSendMessage = vi.fn(async () => ({
      supported: true,
      source: "youtube",
      label: "YouTube 播放列表",
      count: 2,
      hint: "已识别 2 条视频",
      payload: { items: [] },
    }));

    render(
      <PopupApp
        ext={{
          permissions: {
            contains: vi.fn(async () => true),
            request: vi.fn(async () => true),
          },
          tabs: {
            query: vi.fn(async () => []),
            get: vi.fn(async () => ({})),
            create: vi.fn(async () => ({})),
            sendMessage: tabsSendMessage,
          },
          runtime: { sendMessage },
        }}
        initialTabMeta={{
          tabId: 81,
          pageMeta: {
            url: "https://www.youtube.com/playlist?list=WL",
            title: "Watch Later",
            description: "",
            thumbnailUrl: "",
          },
        }}
        sendMessageOverride={sendMessage}
      />,
    );

    // 1. PageCollectPanel
    await waitFor(() => {
      expect(screen.getByRole("button", { name: /页内采集/ })).toBeInTheDocument();
    });
    fireEvent.click(screen.getByRole("button", { name: /页内采集/ }));

    const collectFolderBtn = await screen.findByLabelText("目标文件夹（可选）");
    expect(collectFolderBtn.tagName.toLowerCase()).toBe("button");
    fireEvent.click(collectFolderBtn);
    fireEvent.click(screen.getByRole("button", { name: "展开 技术" }));
    fireEvent.click(screen.getByRole("option", { name: /家庭网络/ }));
    expect(collectFolderBtn).toHaveTextContent("技术 / 家庭网络");

    fireEvent.click(screen.getByRole("button", { name: /推送 2 条到 MarkHub/ }));
    await waitFor(() => {
      expect(messages).toContainEqual(
        expect.objectContaining({
          type: "PUSH_COLLECTED_BATCH",
          options: expect.objectContaining({ targetFolderId: "fld_net" }),
        }),
      );
    });

    // 2. BilibiliSyncPanel
    fireEvent.click(screen.getByRole("button", { name: /B 站同步/ }));
    const biliFolderBtn = await screen.findByLabelText("目标文件夹（可选）");
    expect(biliFolderBtn.tagName.toLowerCase()).toBe("button");
    fireEvent.click(biliFolderBtn);
    fireEvent.click(screen.getByRole("button", { name: "展开 技术" }));
    fireEvent.click(screen.getByRole("option", { name: /家庭网络/ }));
    expect(biliFolderBtn).toHaveTextContent("技术 / 家庭网络");

    fireEvent.click(screen.getByRole("button", { name: /一键同步 B 站到 MarkHub/ }));
    await waitFor(() => {
      expect(messages).toContainEqual(
        expect.objectContaining({
          type: "START_BILIBILI_SYNC",
          options: expect.objectContaining({ targetFolderId: "fld_net" }),
        }),
      );
    });
  });
});
