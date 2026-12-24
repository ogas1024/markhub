import { describe, expect, it } from "vitest";
import { MarkHubApiClient, type FetchLike } from "../src/shared/apiClient";
import { runBilibiliOneClickSync } from "../src/shared/bilibiliSync";
import { DEFAULT_BILIBILI_SYNC_OPTIONS, type BilibiliSyncState } from "../src/shared/types";

function jsonResponse(body: unknown, status = 200): Response {
  return new Response(JSON.stringify(body), {
    status,
    headers: { "Content-Type": "application/json" },
  });
}

describe("Bilibili one-click client-side sync (F-EXT-4 & A11)", () => {
  it("collects created folders, collected seasons, followings with groups, signs WBI, and never leaks cookies to MarkHub", async () => {
    const biliRequests: Array<{ url: string; init?: RequestInit }> = [];
    const markhubRequests: Array<{ url: string; init?: RequestInit }> = [];
    let jobPollCount = 0;

    const mockFetch: FetchLike = async (input, init) => {
      const url = typeof input === "string" ? input : input instanceof URL ? input.toString() : input.url;

      if (url.startsWith("https://api.bilibili.com/")) {
        biliRequests.push({ url, init });
        if (url.includes("/x/web-interface/nav")) {
          return jsonResponse({
            code: 0,
            data: {
              isLogin: true,
              mid: 10086,
              uname: "ogas",
              wbi_img: {
                img_url: "https://i0.hdslb.com/bfs/wbi/7cd084941338484aae1ad9425b84077c.png",
                sub_url: "https://i0.hdslb.com/bfs/wbi/4932caff0ff746eab6f01bf08b70ac45.png",
              },
            },
          });
        }
        if (url.includes("/x/v3/fav/folder/created/list-all")) {
          return jsonResponse({
            code: 0,
            data: { list: [{ id: 101, title: "软路由与NAS", media_count: 2 }] },
          });
        }
        if (url.includes("/x/v3/fav/folder/collected/list")) {
          return jsonResponse({
            code: 0,
            data: {
              list: [{ id: 202, title: "Go 并发合集", type: 21 }],
              has_more: false,
            },
          });
        }
        if (url.includes("/x/v3/fav/resource/list")) {
          return jsonResponse({
            code: 0,
            data: {
              has_more: false,
              medias: [
                {
                  id: 170001,
                  bvid: "BV17x411w7KC",
                  title: "OpenWrt 旁路由完整教程",
                  intro: "家庭网络配置",
                  cover: "http://i0.hdslb.com/bfs/archive/test.jpg",
                  duration: 620,
                  attr: 0,
                  pubtime: 1700000000,
                  fav_time: 1700100000,
                  upper: { mid: 539418077, name: "网络工程师", face: "https://i0.hdslb.com/face.jpg" },
                },
                {
                  id: 999999,
                  bvid: "BV1invalid0001",
                  title: "已失效视频",
                  attr: 9,
                  fav_time: 1700200000,
                },
              ],
            },
          });
        }
        if (url.includes("/x/space/fav/season/list")) {
          return jsonResponse({
            code: 0,
            data: {
              info: { media_count: 1 },
              medias: [
                {
                  id: 333,
                  bvid: "BV1go00000001",
                  title: "Go Context 原理精讲",
                  cover: "https://i0.hdslb.com/bfs/archive/go.jpg",
                  duration: 900,
                  pubtime: 1700300000,
                  upper: { mid: 777, name: "GoGopher" },
                },
              ],
            },
          });
        }
        if (url.includes("/x/relation/tags")) {
          return jsonResponse({
            code: 0,
            data: [
              { tagid: 10, name: "技术区" },
              { tagid: 0, name: "默认分组" },
            ],
          });
        }
        if (url.includes("/x/relation/followings")) {
          return jsonResponse({
            code: 0,
            data: {
              list: [
                {
                  mid: 539418077,
                  uname: "网络工程师",
                  sign: "专注家庭网络与软路由",
                  face: "https://i0.hdslb.com/face.jpg",
                  mtime: 1700400000,
                  tag: [10],
                },
              ],
            },
          });
        }
        return jsonResponse({ code: -404, message: "unexpected bili path" }, 404);
      }

      if (url.startsWith("https://markhub.example.com/")) {
        markhubRequests.push({ url, init });
        if (url.endsWith("/api/v1/imports/bilibili")) {
          return jsonResponse(
            {
              id: "job_bili_01",
              kind: "import_bilibili",
              source: "bilibili",
              status: "running",
              attempts: 1,
              max_attempts: 3,
              report: {
                source: "bilibili",
                phase: "importing",
                total: 4,
                processed: 0,
                created: 0,
                updated: 0,
                skipped: 0,
                tombstoned: 0,
                failed: 0,
                thumbnails_queued: 0,
                folders_created: 0,
                draft_tags_created: 0,
              },
              created_at: "2026-12-24T04:00:00Z",
              updated_at: "2026-12-24T04:00:00Z",
            },
            202,
          );
        }
        if (url.endsWith("/api/v1/imports/jobs/job_bili_01")) {
          jobPollCount += 1;
          return jsonResponse({
            id: "job_bili_01",
            kind: "import_bilibili",
            source: "bilibili",
            status: "done",
            attempts: 1,
            max_attempts: 3,
            report: {
              source: "bilibili",
              phase: "done",
              total: 4,
              processed: 4,
              created: 3,
              updated: 0,
              skipped: 0,
              tombstoned: 1,
              failed: 0,
              thumbnails_queued: 3,
              folders_created: 0,
              draft_tags_created: 3,
            },
            created_at: "2026-12-24T04:00:00Z",
            updated_at: "2026-12-24T04:00:02Z",
          });
        }
      }

      return jsonResponse({ error: `unexpected url ${url}` }, 500);
    };

    const apiClient = new MarkHubApiClient({
      serverUrl: "https://markhub.example.com",
      apiToken: "mh_rw_token",
      fetchImpl: mockFetch,
    });

    const sleepCalls: number[] = [];
    const progressSnapshots: BilibiliSyncState[] = [];

    const finalState = await runBilibiliOneClickSync({
      options: {
        ...DEFAULT_BILIBILI_SYNC_OPTIONS,
        groupAsDraftTag: true,
        preserveFolders: false,
      },
      apiClient,
      fetchImpl: mockFetch,
      sleep: async (ms) => {
        sleepCalls.push(ms);
      },
      random: () => 0.5,
      timing: {
        minJitterMs: 100,
        maxJitterMs: 200,
        batchCooldownEvery: 20,
        pollIntervalMs: 10,
      },
      onProgress: (st) => {
        progressSnapshots.push(st);
      },
    });

    expect(finalState.status).toBe("done");
    expect(finalState.accountName).toBe("ogas");
    expect(finalState.foldersFound).toBe(2);
    expect(finalState.foldersDone).toBe(2);
    expect(finalState.videosCollected).toBe(3);
    expect(finalState.followingsCollected).toBe(1);
    expect(finalState.importReport?.created).toBe(3);
    expect(finalState.importReport?.tombstoned).toBe(1);
    expect(jobPollCount).toBe(1);
    expect(progressSnapshots.length).toBeGreaterThan(4);

    // Throttling: every request after the first waits a jittered delay
    expect(sleepCalls.length).toBeGreaterThanOrEqual(biliRequests.length - 1);

    // Every Bilibili call stays client-side with credentials: "include"
    expect(biliRequests.length).toBeGreaterThanOrEqual(6);
    for (const req of biliRequests) {
      expect(req.init?.credentials).toBe("include");
    }
    // WBI signature is applied to parameterized Bilibili endpoints
    const followReq = biliRequests.find((r) => r.url.includes("/x/relation/followings"));
    expect(followReq?.url).toContain("w_rid=");
    expect(followReq?.url).toContain("wts=");

    // A11 Cookie Isolation Invariant: MarkHub NEVER receives cookies or credentials: "include"
    expect(markhubRequests.length).toBe(2);
    for (const req of markhubRequests) {
      expect(req.init?.credentials).toBe("omit");
      const headers = (req.init?.headers ?? {}) as Record<string, string>;
      expect(headers.Authorization).toBe("Bearer mh_rw_token");
      expect(Object.keys(headers).map((k) => k.toLowerCase())).not.toContain("cookie");
    }

    const pushBodyStr = String(markhubRequests[0]?.init?.body ?? "");
    expect(pushBodyStr).not.toMatch(/SESSDATA|bili_jct|DedeUserID|cookie/i);
    const pushBody = JSON.parse(pushBodyStr) as {
      folders: Array<{ title: string; items: Array<{ bvid?: string; attr?: number }> }>;
      followings: Array<{ mid: number; uname: string; tags?: string[] }>;
      group_as_draft_tag: boolean;
    };
    expect(pushBody.group_as_draft_tag).toBe(true);
    expect(pushBody.folders).toHaveLength(2);
    expect(pushBody.folders[0]?.items).toHaveLength(2);
    expect(pushBody.folders[0]?.items[1]?.attr).toBe(9);
    expect(pushBody.folders[1]?.title).toBe("Go 并发合集");
    expect(pushBody.followings).toEqual([
      {
        mid: 539418077,
        uname: "网络工程师",
        sign: "专注家庭网络与软路由",
        face: "https://i0.hdslb.com/face.jpg",
        mtime: 1700400000,
        tags: ["技术区"],
      },
    ]);
  });

  it("backs off and recovers automatically from Bilibili -352 risk control", async () => {
    let resourceAttempts = 0;
    const sleeps: number[] = [];

    const mockFetch: FetchLike = async (input) => {
      const url = String(input);
      if (url.includes("/x/web-interface/nav")) {
        return jsonResponse({ code: 0, data: { isLogin: true, mid: 1, uname: "u" } });
      }
      if (url.includes("/x/v3/fav/folder/created/list-all")) {
        return jsonResponse({ code: 0, data: { list: [{ id: 10, title: "默认收藏夹" }] } });
      }
      if (url.includes("/x/v3/fav/resource/list")) {
        resourceAttempts += 1;
        if (resourceAttempts === 1) {
          return jsonResponse({ code: -352, message: "风控校验失败" });
        }
        return jsonResponse({
          code: 0,
          data: {
            has_more: false,
            medias: [{ id: 1, bvid: "BV17x411w7KC", title: "Recovered Video" }],
          },
        });
      }
      if (url.endsWith("/api/v1/imports/bilibili")) {
        return jsonResponse({
          id: "job_2",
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
      return jsonResponse({ code: 0, data: {} });
    };

    const apiClient = new MarkHubApiClient({
      serverUrl: "https://markhub.example.com",
      apiToken: "mh_rw_token",
      fetchImpl: mockFetch,
    });

    const finalState = await runBilibiliOneClickSync({
      options: {
        ...DEFAULT_BILIBILI_SYNC_OPTIONS,
        includeCollectedFolders: false,
        includeFollowings: false,
      },
      apiClient,
      fetchImpl: mockFetch,
      sleep: async (ms) => {
        sleeps.push(ms);
      },
      timing: {
        minJitterMs: 50,
        maxJitterMs: 50,
        retryBackoffMs: [3000, 8000],
      },
    });

    expect(resourceAttempts).toBe(2);
    expect(sleeps).toContain(3000);
    expect(finalState.status).toBe("done");
    expect(finalState.videosCollected).toBe(1);
  });

  it("reports clear prompt when user is not logged into Bilibili in the browser", async () => {
    const mockFetch: FetchLike = async () =>
      jsonResponse({ code: 0, data: { isLogin: false } });

    const apiClient = new MarkHubApiClient({
      serverUrl: "https://markhub.example.com",
      apiToken: "mh_rw_token",
      fetchImpl: mockFetch,
    });

    const finalState = await runBilibiliOneClickSync({
      options: DEFAULT_BILIBILI_SYNC_OPTIONS,
      apiClient,
      fetchImpl: mockFetch,
      sleep: async () => {},
    });

    expect(finalState.status).toBe("error");
    expect(finalState.error).toContain("bilibili.com");
  });

  it("cancels cleanly via AbortSignal without pushing partial data", async () => {
    const ac = new AbortController();
    let pushed = false;

    const mockFetch: FetchLike = async (input) => {
      const url = String(input);
      if (url.includes("/x/web-interface/nav")) {
        ac.abort();
        return jsonResponse({ code: 0, data: { isLogin: true, mid: 1, uname: "u" } });
      }
      if (url.includes("/api/v1/imports/bilibili")) {
        pushed = true;
      }
      return jsonResponse({ code: 0, data: {} });
    };

    const apiClient = new MarkHubApiClient({
      serverUrl: "https://markhub.example.com",
      apiToken: "mh_rw_token",
      fetchImpl: mockFetch,
    });

    const finalState = await runBilibiliOneClickSync({
      options: DEFAULT_BILIBILI_SYNC_OPTIONS,
      apiClient,
      fetchImpl: mockFetch,
      signal: ac.signal,
      sleep: async () => {},
    });

    expect(finalState.status).toBe("cancelled");
    expect(pushed).toBe(false);
  });
});
