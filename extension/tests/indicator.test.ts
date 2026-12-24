import { beforeEach, describe, expect, it, vi } from "vitest";
import { INDICATOR_HOST_ID, PlatformIndicatorController } from "../src/content/indicator";
import { extractPageMetadata } from "../src/content/pageMeta";
import type { ExtMessage, LocalLookupResult } from "../src/shared/messages";

describe("Platform page indicator & DOM metadata extraction (F-EXT-3)", () => {
  beforeEach(() => {
    document.head.innerHTML = "";
    document.body.innerHTML = "";
    window.history.replaceState({}, "", "/");
  });

  it("extracts clean title, description, and protocol-normalized og:image from DOM", () => {
    document.head.innerHTML = `
      <meta name="description" content="详细配置家庭网络软路由" />
      <meta property="og:image" content="//i0.hdslb.com/bfs/archive/cover.jpg" />
    `;
    document.title = "OpenWrt 旁路由完整指南_哔哩哔哩_bilibili";

    const meta = extractPageMetadata(document, "https://www.bilibili.com/video/BV17x411w7KC");
    expect(meta.title).toBe("OpenWrt 旁路由完整指南");
    expect(meta.description).toBe("详细配置家庭网络软路由");
    expect(meta.thumbnailUrl).toBe("https://i0.hdslb.com/bfs/archive/cover.jpg");

    document.title = "(2) Rust Async Deep Dive - YouTube";
    const ytMeta = extractPageMetadata(document, "https://www.youtube.com/watch?v=dQw4w9WgXcQ");
    expect(ytMeta.title).toBe("Rust Async Deep Dive");

    // Lookalike domains must NOT match bilibili.com or youtube.com suffix stripping
    document.title = "Title_哔哩哔哩_bilibili";
    const spoofMeta = extractPageMetadata(document, "https://notbilibili.com/video/1");
    expect(spoofMeta.title).toBe("Title_哔哩哔哩_bilibili");
  });

  it("renders Shadow DOM saved indicator with folder path on saved platform pages", async () => {
    const sendMessage = vi.fn(async (msg: ExtMessage): Promise<unknown> => {
      if (msg.type === "CHECK_LOCAL_URL") {
        return {
          supported: true,
          configured: true,
          saved: true,
          platform: "github",
          kind: "repo",
          itemId: "itm_gh",
          folderPath: "技术 / 开源项目",
          isPlatformEntity: true,
          indicatorMode: "always",
        } satisfies LocalLookupResult;
      }
      return { ok: true };
    });

    const controller = new PlatformIndicatorController({ sendMessage });
    await controller.refresh(true);

    const host = document.getElementById(INDICATOR_HOST_ID);
    expect(host).not.toBeNull();
    const shadow = host!.shadowRoot!;
    expect(shadow.textContent).toContain("MarkHub · 已收藏");
    expect(shadow.textContent).toContain("技术 / 开源项目");

    const openBtn = shadow.querySelector<HTMLButtonElement>(".mh-btn");
    openBtn?.click();
    expect(sendMessage).toHaveBeenCalledWith({ type: "OPEN_MARKHUB", itemId: "itm_gh" });

    // Dismissing hides the pill for the current URL
    const closeBtn = shadow.querySelector<HTMLButtonElement>(".mh-close");
    closeBtn?.click();
    expect(document.getElementById(INDICATOR_HOST_ID)).toBeNull();
  });

  it("supports quick-save on unsaved platform entities and respects saved_only / off modes", async () => {
    let saved = false;
    const sendMessage = vi.fn(async (msg: ExtMessage): Promise<unknown> => {
      if (msg.type === "CHECK_LOCAL_URL") {
        return {
          supported: true,
          configured: true,
          saved,
          platform: "bilibili",
          kind: "video",
          folderPath: saved ? "Inbox" : undefined,
          itemId: saved ? "itm_new" : undefined,
          isPlatformEntity: true,
          indicatorMode: "always",
        } satisfies LocalLookupResult;
      }
      if (msg.type === "SAVE_ITEM") {
        saved = true;
        return { ok: true, result: { duplicate: false, item: { id: "itm_new" } } };
      }
      return { ok: true };
    });

    const controller = new PlatformIndicatorController({ sendMessage });
    await controller.refresh(true);

    const host = document.getElementById(INDICATOR_HOST_ID);
    expect(host?.shadowRoot?.textContent).toContain("MarkHub · 未收藏");

    const saveBtn = host?.shadowRoot?.querySelector<HTMLButtonElement>(".mh-btn");
    saveBtn?.click();

    await vi.waitFor(() => {
      expect(document.getElementById(INDICATOR_HOST_ID)?.shadowRoot?.textContent).toContain(
        "MarkHub · 已收藏",
      );
    });
    expect(sendMessage).toHaveBeenCalledWith(expect.objectContaining({ type: "SAVE_ITEM" }));

    // saved_only hides unsaved pages
    const savedOnlyCtrl = new PlatformIndicatorController({
      sendMessage: async () =>
        ({
          supported: true,
          configured: true,
          saved: false,
          isPlatformEntity: true,
          indicatorMode: "saved_only",
        }) satisfies LocalLookupResult,
    });
    await savedOnlyCtrl.refresh(true);
    expect(document.getElementById(INDICATOR_HOST_ID)).toBeNull();
  });
});
