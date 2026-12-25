import { describe, expect, it, vi } from "vitest";
import { BackgroundController } from "../src/background/controller";
import { collectPageItems } from "../src/content/collectors";
import { ExtensionStorage, MemoryStorageArea } from "../src/shared/storage";
import type { PushCollectedBatchResponse } from "../src/shared/messages";

function makeDoc(html: string): Document {
  return new DOMParser().parseFromString(html, "text/html");
}

describe("Client-side DOM page collectors (YouTube Watch Later / X / Forums, zero cookies)", () => {
  it("extracts YouTube Watch Later playlist videos from DOM", () => {
    const doc = makeDoc(`
      <html>
        <head><title>Watch Later - YouTube</title></head>
        <body>
          <ytd-playlist-video-renderer>
            <a id="video-title" href="/watch?v=dQw4w9WgXcQ&list=WL" title="Go Concurrency">Go Concurrency</a>
            <ytd-channel-name><a href="/@google">Google</a></ytd-channel-name>
            <ytd-thumbnail-overlay-time-status-renderer><span>12:34</span></ytd-thumbnail-overlay-time-status-renderer>
            <img src="https://i.ytimg.com/vi/dQw4w9WgXcQ/hqdefault.jpg" />
          </ytd-playlist-video-renderer>
          <ytd-playlist-video-renderer>
            <a id="video-title" href="/watch?v=dQw4w9WgXcQ&list=WL">Duplicate</a>
          </ytd-playlist-video-renderer>
        </body>
      </html>
    `);

    const batch = collectPageItems(doc, "https://www.youtube.com/playlist?list=WL");
    expect(batch.supported).toBe(true);
    expect(batch.source).toBe("youtube");
    expect(batch.count).toBe(1);
    expect(batch.label).toContain("Watch Later");
    const playlists = batch.payload.playlists as Array<{ title: string; items: Array<Record<string, unknown>> }>;
    expect(playlists[0]?.title).toBe("Watch Later");
    expect(playlists[0]?.items[0]).toMatchObject({
      video_id: "dQw4w9WgXcQ",
      title: "Go Concurrency",
      channel: "Google",
      duration: "12:34",
    });
  });

  it("extracts X / Twitter bookmark cards from DOM", () => {
    const doc = makeDoc(`
      <html><body>
        <article data-testid="tweet">
          <a href="/karpathy/status/1899999999999999999"><time datetime="2026-01-05T10:00:00Z">Jan 5</time></a>
          <div data-testid="tweetText">Great LLM inference notes</div>
          <img src="https://pbs.twimg.com/media/sample.jpg" />
        </article>
      </body></html>
    `);

    const batch = collectPageItems(doc, "https://x.com/i/bookmarks");
    expect(batch.supported).toBe(true);
    expect(batch.source).toBe("x");
    expect(batch.count).toBe(1);
    const bookmarks = batch.payload.bookmarks as Array<Record<string, unknown>>;
    expect(bookmarks[0]).toMatchObject({
      id: "1899999999999999999",
      screen_name: "karpathy",
      full_text: "Great LLM inference notes",
      bookmark_folder: "X Bookmarks",
    });
  });

  it("extracts Linux.DO, Reddit, NodeSeek, and NGA forum topics from DOM", () => {
    const linuxdo = collectPageItems(
      makeDoc(`
        <table><tbody class="topic-list-body">
          <tr class="bookmark-list-item">
            <td><a class="title" href="/t/topic/123456/5">家庭软路由配置指南</a></td>
            <td><span class="category-name">开发调优</span></td>
          </tr>
        </tbody></table>
      `),
      "https://linux.do/u/ogas/activity/bookmarks",
    );
    expect(linuxdo.supported).toBe(true);
    expect(linuxdo.source).toBe("forum");
    expect(linuxdo.count).toBe(1);

    const nodeseek = collectPageItems(
      makeDoc(`<a href="/post-298765-1">VPS 测评合集</a>`),
      "https://www.nodeseek.com/",
    );
    expect(nodeseek.supported).toBe(true);
    expect(nodeseek.count).toBe(1);

    const reddit = collectPageItems(
      makeDoc(
        `<shreddit-post permalink="/r/golang/comments/1abcdef/markhub/" post-title="MarkHub" subreddit-prefixed-name="r/golang" author="ogas"></shreddit-post>`,
      ),
      "https://www.reddit.com/user/ogas/saved/",
    );
    expect(reddit.supported).toBe(true);
    expect(reddit.count).toBe(1);
  });

  it("pushes collected batch via BackgroundController with credentials omitted and refreshes local cache", async () => {
    const calls: Array<{ url: string; init?: RequestInit }> = [];
    const fetchImpl = vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
      const url = String(input);
      calls.push({ url, init });
      if (url.endsWith("/api/v1/imports/youtube")) {
        return new Response(
          JSON.stringify({
            id: "job_yt_1",
            kind: "import_youtube",
            source: "youtube",
            status: "done",
            attempts: 1,
            max_attempts: 3,
            created_at: "2026-12-24T00:00:00Z",
            updated_at: "2026-12-24T00:00:00Z",
            report: {
              source: "youtube",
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
          }),
          { status: 202, headers: { "Content-Type": "application/json" } },
        );
      }
      if (url.endsWith("/api/v1/items/canonical-keys")) {
        return new Response(JSON.stringify({ keys: [], total: 0 }), { status: 200 });
      }
      if (url.endsWith("/api/v1/folders")) {
        return new Response(JSON.stringify({ tree: [], folders: [] }), { status: 200 });
      }
      if (url.endsWith("/api/v1/tags")) {
        return new Response(JSON.stringify({ tags: [] }), { status: 200 });
      }
      if (url.endsWith("/api/v1/ai/status")) {
        return new Response(JSON.stringify({ enabled: false }), { status: 200 });
      }
      return new Response("{}", { status: 200 });
    });

    const storage = new ExtensionStorage(new MemoryStorageArea());
    await storage.setSettings({
      serverUrl: "https://markhub.example.com",
      apiToken: "mh_rw_test",
      aiRecommendEnabled: true,
      autoCaptureThumbnail: true,
      platformIndicatorMode: "always",
      syncIntervalMinutes: 30,
    });

    const controller = new BackgroundController({
      storage,
      fetchImpl,
      sleep: async () => {},
    });

    const resp = (await controller.handleMessage({
      type: "PUSH_COLLECTED_BATCH",
      batch: {
        supported: true,
        source: "youtube",
        label: "YouTube · Watch Later",
        count: 1,
        hint: "",
        payload: { playlists: [{ title: "Watch Later", items: [{ video_id: "dQw4w9WgXcQ" }] }] },
      },
      options: { preserveFolders: false, groupAsDraftTag: true },
    })) as PushCollectedBatchResponse;

    expect(resp.ok).toBe(true);
    expect(resp.job?.report.created).toBe(1);
    const pushCall = calls.find((c) => c.url.endsWith("/api/v1/imports/youtube"));
    expect(pushCall?.init?.credentials).toBe("omit");
  });
});
