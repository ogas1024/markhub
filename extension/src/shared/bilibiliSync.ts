import type { FetchLike, MarkHubApiClient } from "./apiClient";
import {
  IDLE_BILIBILI_SYNC_STATE,
  type BilibiliFolderPayload,
  type BilibiliFollowingPayload,
  type BilibiliMediaPayload,
  type BilibiliSyncOptions,
  type BilibiliSyncState,
} from "./types";
import { extractWbiKeyFromUrl, signWbiParams, type WbiKeys } from "./wbi";

const BILI_API_BASE = "https://api.bilibili.com";

export class BilibiliSyncAbortError extends Error {
  constructor() {
    super("已取消 B 站同步");
    this.name = "BilibiliSyncAbortError";
  }
}

export class BilibiliApiError extends Error {
  readonly code: number;
  readonly retryable: boolean;

  constructor(code: number, message: string, retryable = false) {
    super(message);
    this.name = "BilibiliApiError";
    this.code = code;
    this.retryable = retryable;
  }
}

export interface BilibiliSyncTiming {
  minJitterMs?: number;
  maxJitterMs?: number;
  batchCooldownEvery?: number;
  batchCooldownMs?: number;
  retryBackoffMs?: number[];
  pollIntervalMs?: number;
  maxPollAttempts?: number;
}

export interface RunBilibiliSyncParams {
  options: BilibiliSyncOptions;
  apiClient: MarkHubApiClient;
  fetchImpl?: FetchLike;
  signal?: AbortSignal;
  sleep?: (ms: number, signal?: AbortSignal) => Promise<void>;
  random?: () => number;
  now?: () => Date;
  timing?: BilibiliSyncTiming;
  onProgress?: (state: BilibiliSyncState) => void | Promise<void>;
}

interface RawNavData {
  isLogin?: boolean;
  mid?: number;
  uname?: string;
  wbi_img?: {
    img_url?: string;
    sub_url?: string;
  };
}

interface RawFavFolder {
  id?: number;
  title?: string;
  media_count?: number;
  type?: number;
}

interface RawMedia {
  id?: number;
  bvid?: string;
  title?: string;
  intro?: string;
  cover?: string;
  duration?: number;
  attr?: number;
  pubtime?: number;
  fav_time?: number;
  link?: string;
  upper?: {
    mid?: number;
    name?: string;
    face?: string;
  };
}

interface RawSeasonMedia {
  id?: number;
  bvid?: string;
  title?: string;
  cover?: string;
  duration?: number;
  pubtime?: number;
  upper?: {
    mid?: number;
    name?: string;
  };
}

interface RawRelationTag {
  tagid?: number;
  name?: string;
}

interface RawFollowing {
  mid?: number;
  uname?: string;
  sign?: string;
  face?: string;
  mtime?: number;
  tag?: number[] | null;
}

export function defaultSleep(ms: number, signal?: AbortSignal): Promise<void> {
  if (ms <= 0) return Promise.resolve();
  return new Promise((resolve, reject) => {
    if (signal?.aborted) {
      reject(new BilibiliSyncAbortError());
      return;
    }
    const timer = setTimeout(() => {
      signal?.removeEventListener("abort", onAbort);
      resolve();
    }, ms);
    const onAbort = () => {
      clearTimeout(timer);
      reject(new BilibiliSyncAbortError());
    };
    signal?.addEventListener("abort", onAbort, { once: true });
  });
}

function checkAborted(signal?: AbortSignal): void {
  if (signal?.aborted) {
    throw new BilibiliSyncAbortError();
  }
}

/**
 * Client-side Bilibili collector & MarkHub importer (F-EXT-4 & A11).
 *
 * Security & privacy invariants:
 * - Calls Bilibili Web API strictly inside the user's browser with `credentials: "include"`.
 * - Never reads `document.cookie` or `browser.cookies`.
 * - Pushes ONLY structured metadata `{ folders, followings }` to MarkHub via Bearer Token
 *   with `credentials: "omit"` — cookies NEVER leave the browser.
 * - Uses BiliShelf-style jittered delays + batch cooldown + `-352`/`-412` exponential backoff.
 */
export async function runBilibiliOneClickSync(
  params: RunBilibiliSyncParams,
): Promise<BilibiliSyncState> {
  const fetchImpl = params.fetchImpl ?? globalThis.fetch.bind(globalThis);
  const sleep = params.sleep ?? defaultSleep;
  const random = params.random ?? Math.random;
  const now = params.now ?? (() => new Date());
  const signal = params.signal;

  const timing = {
    minJitterMs: params.timing?.minJitterMs ?? 650,
    maxJitterMs: params.timing?.maxJitterMs ?? 1250,
    batchCooldownEvery: params.timing?.batchCooldownEvery ?? 20,
    batchCooldownMs: params.timing?.batchCooldownMs ?? 2500,
    retryBackoffMs: params.timing?.retryBackoffMs ?? [3000, 8000, 18000],
    pollIntervalMs: params.timing?.pollIntervalMs ?? 1000,
    maxPollAttempts: params.timing?.maxPollAttempts ?? 180,
  };

  let state: BilibiliSyncState = {
    ...IDLE_BILIBILI_SYNC_STATE,
    status: "running",
    phase: "nav",
    detail: "正在检测当前浏览器的 B 站登录态…",
    startedAt: now().toISOString(),
  };

  const emit = async (patch: Partial<BilibiliSyncState>) => {
    state = { ...state, ...patch };
    await params.onProgress?.({ ...state });
  };

  let requestCount = 0;

  async function paceRequest(): Promise<void> {
    checkAborted(signal);
    requestCount += 1;
    if (requestCount === 1) return;
    const span = Math.max(0, timing.maxJitterMs - timing.minJitterMs);
    const delay = timing.minJitterMs + Math.floor(random() * (span + 1));
    await sleep(delay, signal);
    if (timing.batchCooldownEvery > 0 && requestCount % timing.batchCooldownEvery === 0) {
      await sleep(timing.batchCooldownMs, signal);
    }
  }

  async function biliGet<T>(
    path: string,
    queryParams?: Record<string, string | number>,
    wbiKeys?: WbiKeys | null,
  ): Promise<T> {
    const buildUrl = () => {
      if (!queryParams || Object.keys(queryParams).length === 0) {
        return `${BILI_API_BASE}${path}`;
      }
      if (wbiKeys && wbiKeys.imgKey && wbiKeys.subKey) {
        const signed = signWbiParams(queryParams, wbiKeys, Math.floor(now().getTime() / 1000));
        return `${BILI_API_BASE}${path}?${signed}`;
      }
      const qs = new URLSearchParams();
      for (const [k, v] of Object.entries(queryParams)) {
        qs.set(k, String(v));
      }
      return `${BILI_API_BASE}${path}?${qs.toString()}`;
    };

    for (let attempt = 0; attempt <= timing.retryBackoffMs.length; attempt++) {
      await paceRequest();
      checkAborted(signal);

      let resp: Response;
      try {
        resp = await fetchImpl(buildUrl(), {
          method: "GET",
          credentials: "include",
          headers: {
            Accept: "application/json",
          },
          signal,
        });
      } catch (err) {
        if (signal?.aborted) throw new BilibiliSyncAbortError();
        if (attempt < timing.retryBackoffMs.length) {
          const waitMs = timing.retryBackoffMs[attempt] ?? 3000;
          await emit({
            detail: `B 站网络波动，${Math.round(waitMs / 1000)} 秒后自动重试…`,
          });
          await sleep(waitMs, signal);
          continue;
        }
        throw new Error(
          `请求 B 站接口失败：${err instanceof Error ? err.message : String(err)}`,
        );
      }

      if (resp.status === 412 || resp.status === 429) {
        if (attempt < timing.retryBackoffMs.length) {
          const waitMs = timing.retryBackoffMs[attempt] ?? 3000;
          await emit({
            detail: `触发 B 站限流（HTTP ${resp.status}），退避 ${Math.round(waitMs / 1000)} 秒后重试…`,
          });
          await sleep(waitMs, signal);
          continue;
        }
        throw new BilibiliApiError(
          resp.status,
          `B 站返回限流错误（HTTP ${resp.status}），请稍后再试`,
          true,
        );
      }

      if (!resp.ok) {
        throw new BilibiliApiError(resp.status, `B 站接口返回 HTTP ${resp.status}`);
      }

      const envelope = (await resp.json()) as {
        code?: number;
        message?: string;
        data?: T;
      };
      const code = envelope.code ?? -1;
      if (code === 0) {
        return envelope.data as T;
      }

      if (code === -101) {
        throw new BilibiliApiError(
          code,
          "未检测到 B 站登录态，请先在当前浏览器登录 bilibili.com 后重试",
        );
      }

      const isRiskControl = code === -352 || code === -412 || code === -509 || code === -799;
      if (isRiskControl && attempt < timing.retryBackoffMs.length) {
        const waitMs = timing.retryBackoffMs[attempt] ?? 3000;
        await emit({
          detail: `触发 B 站风控（code=${code}），退避 ${Math.round(waitMs / 1000)} 秒后重试…`,
        });
        await sleep(waitMs, signal);
        continue;
      }

      throw new BilibiliApiError(
        code,
        `B 站接口错误 (${code}): ${envelope.message || "unknown"}`,
        isRiskControl,
      );
    }

    throw new Error("B 站采集重试次数已耗尽");
  }

  try {
    await emit({});

    const nav = await biliGet<RawNavData>("/x/web-interface/nav");
    if (!nav || !nav.isLogin || !nav.mid) {
      throw new Error(
        "未检测到 B 站登录态，请先在当前浏览器登录 bilibili.com 后再同步（Cookie 绝不离开浏览器）",
      );
    }

    const mid = nav.mid;
    const wbiImg = extractWbiKeyFromUrl(nav.wbi_img?.img_url);
    const wbiSub = extractWbiKeyFromUrl(nav.wbi_img?.sub_url);
    const wbiKeys: WbiKeys | null = wbiImg && wbiSub ? { imgKey: wbiImg, subKey: wbiSub } : null;

    await emit({
      accountName: nav.uname || `UID ${mid}`,
      phase: "folders",
      detail: `已识别账号 ${nav.uname || mid}，正在读取收藏夹列表…`,
    });

    const folders: BilibiliFolderPayload[] = [];
    const seenFolderIds = new Set<number>();

    // Collect folder metadata (created + optional collected)
    const folderTasks: Array<{ id: number; title: string; source: "created" | "collected_fav" | "collected_season" }> = [];

    if (params.options.includeCreatedFolders) {
      const createdData = await biliGet<{ list?: RawFavFolder[] }>(
        "/x/v3/fav/folder/created/list-all",
        { up_mid: mid },
        wbiKeys,
      );
      for (const f of createdData?.list ?? []) {
        if (!f.id || seenFolderIds.has(f.id)) continue;
        seenFolderIds.add(f.id);
        folderTasks.push({
          id: f.id,
          title: (f.title || `收藏夹 ${f.id}`).trim(),
          source: "created",
        });
      }
    }

    if (params.options.includeCollectedFolders) {
      let pn = 1;
      let hasMore = true;
      while (hasMore) {
        checkAborted(signal);
        let collectedData: { list?: RawFavFolder[]; has_more?: boolean } | null = null;
        try {
          collectedData = await biliGet<{ list?: RawFavFolder[]; has_more?: boolean }>(
            "/x/v3/fav/folder/collected/list",
            { up_mid: mid, pn, ps: 20, platform: "web" },
            wbiKeys,
          );
        } catch (err) {
          if (err instanceof BilibiliSyncAbortError) throw err;
          // Collected folders may be restricted or empty on some accounts; continue gracefully.
          break;
        }
        const list = collectedData?.list ?? [];
        for (const f of list) {
          if (!f.id || seenFolderIds.has(f.id)) continue;
          seenFolderIds.add(f.id);
          folderTasks.push({
            id: f.id,
            title: (f.title || `合集 ${f.id}`).trim(),
            source: f.type === 21 ? "collected_season" : "collected_fav",
          });
        }
        hasMore = Boolean(collectedData?.has_more && list.length > 0);
        pn += 1;
      }
    }

    await emit({
      foldersFound: folderTasks.length,
      detail: `发现 ${folderTasks.length} 个收藏夹/合集，开始节流采集…`,
    });

    let videosCollected = 0;

    for (let idx = 0; idx < folderTasks.length; idx++) {
      const folder = folderTasks[idx];
      checkAborted(signal);
      await emit({
        phase: "folders",
        foldersDone: idx,
        detail: `正在采集收藏夹「${folder.title}」（${idx + 1}/${folderTasks.length}）…`,
      });

      const items: BilibiliMediaPayload[] = [];
      let pn = 1;
      let hasMore = true;

      while (hasMore) {
        checkAborted(signal);
        if (folder.source === "collected_season") {
          let seasonPage: { medias?: RawSeasonMedia[]; info?: { media_count?: number } } | null = null;
          try {
            seasonPage = await biliGet<{
              medias?: RawSeasonMedia[];
              info?: { media_count?: number };
            }>("/x/space/fav/season/list", { season_id: folder.id, pn, ps: 20 }, wbiKeys);
          } catch (err) {
            if (err instanceof BilibiliSyncAbortError) throw err;
            break;
          }
          const medias = seasonPage?.medias ?? [];
          for (const m of medias) {
            items.push({
              bvid: m.bvid || undefined,
              aid: m.id || undefined,
              title: m.title || undefined,
              cover: m.cover || undefined,
              duration: m.duration || undefined,
              pubtime: m.pubtime || undefined,
              upper: m.upper
                ? {
                    mid: m.upper.mid || undefined,
                    name: m.upper.name || undefined,
                  }
                : undefined,
            });
          }
          videosCollected += medias.length;
          const totalInSeason = seasonPage?.info?.media_count ?? 0;
          hasMore = medias.length >= 20 && (totalInSeason === 0 || items.length < totalInSeason);
        } else {
          const page = await biliGet<{ medias?: RawMedia[]; has_more?: boolean }>(
            "/x/v3/fav/resource/list",
            { media_id: folder.id, pn, ps: 20, platform: "web" },
            wbiKeys,
          );
          const medias = page?.medias ?? [];
          for (const m of medias) {
            items.push({
              bvid: m.bvid || undefined,
              aid: m.id || undefined,
              title: m.title || undefined,
              intro: m.intro || undefined,
              cover: m.cover || undefined,
              duration: m.duration || undefined,
              attr: m.attr || undefined,
              pubtime: m.pubtime || undefined,
              fav_time: m.fav_time || undefined,
              link: m.link || undefined,
              upper: m.upper
                ? {
                    mid: m.upper.mid || undefined,
                    name: m.upper.name || undefined,
                    face: m.upper.face || undefined,
                  }
                : undefined,
            });
          }
          videosCollected += medias.length;
          hasMore = Boolean(page?.has_more && medias.length > 0);
        }

        await emit({ videosCollected });
        pn += 1;
      }

      folders.push({
        id: folder.id,
        title: folder.title,
        items,
      });

      await emit({
        foldersDone: idx + 1,
        videosCollected,
      });
    }

    // Collect followed UP accounts (kind=account) + optional following group names
    const followings: BilibiliFollowingPayload[] = [];
    if (params.options.includeFollowings) {
      await emit({
        phase: "followings",
        detail: "正在采集关注的 UP 主与分组…",
      });

      const groupNameById = new Map<number, string>();
      try {
        const relTags = await biliGet<RawRelationTag[]>("/x/relation/tags", {}, wbiKeys);
        for (const rt of relTags ?? []) {
          if (typeof rt.tagid === "number" && rt.tagid > 0 && rt.name?.trim()) {
            groupNameById.set(rt.tagid, rt.name.trim());
          }
        }
      } catch (err) {
        if (err instanceof BilibiliSyncAbortError) throw err;
        // Group names are optional enrichment; continue collecting followings.
      }

      let pn = 1;
      while (true) {
        checkAborted(signal);
        const data = await biliGet<{ list?: RawFollowing[]; total?: number }>(
          "/x/relation/followings",
          { vmid: mid, pn, ps: 50, order: "desc" },
          wbiKeys,
        );
        const list = data?.list ?? [];
        if (list.length === 0) break;

        for (const u of list) {
          if (!u.mid) continue;
          const groupTags: string[] = [];
          if (Array.isArray(u.tag)) {
            for (const tid of u.tag) {
              const name = groupNameById.get(tid);
              if (name && !groupTags.includes(name)) {
                groupTags.push(name);
              }
            }
          }
          followings.push({
            mid: u.mid,
            uname: (u.uname || `UP ${u.mid}`).trim(),
            sign: u.sign || undefined,
            face: u.face || undefined,
            mtime: u.mtime || undefined,
            ...(groupTags.length > 0 ? { tags: groupTags } : {}),
          });
        }

        await emit({
          followingsCollected: followings.length,
          detail: `已采集 ${followings.length} 位关注的 UP 主…`,
        });

        if (list.length < 50) break;
        pn += 1;
      }
    }

    if (folders.length === 0 && followings.length === 0) {
      await emit({
        status: "done",
        phase: "done",
        detail: "未发现可同步的 B 站收藏或关注条目",
        finishedAt: now().toISOString(),
      });
      return state;
    }

    checkAborted(signal);
    await emit({
      status: "uploading",
      phase: "uploading",
      detail: `采集完成（${videosCollected} 个视频、${followings.length} 位 UP 主），正在推送到 MarkHub…`,
    });

    const job = await params.apiClient.importBilibili(
      {
        folders,
        followings,
        preserve_folders: params.options.preserveFolders,
        group_as_draft_tag: params.options.groupAsDraftTag,
        ...(!params.options.preserveFolders && params.options.targetFolderId
          ? { target_folder_id: params.options.targetFolderId }
          : {}),
      },
      signal,
    );

    await emit({
      status: "polling",
      phase: "importing",
      jobId: job.id,
      importReport: job.report,
      detail: `已推送至 MarkHub（任务 ${job.id}），正在等待幂等入库完成…`,
    });

    let currentJob = job;
    for (let attempt = 0; attempt < timing.maxPollAttempts; attempt++) {
      if (currentJob.status === "done" || currentJob.status === "failed") {
        break;
      }
      await sleep(timing.pollIntervalMs, signal);
      checkAborted(signal);
      currentJob = await params.apiClient.getImportJob(job.id, signal);
      await emit({
        importReport: currentJob.report,
        detail: `MarkHub 入库中：已处理 ${currentJob.report.processed}/${currentJob.report.total}（新增 ${currentJob.report.created}，跳过 ${currentJob.report.skipped}）`,
      });
    }

    if (currentJob.status === "failed") {
      throw new Error(currentJob.last_error || "MarkHub 服务端导入任务失败");
    }

    await emit({
      status: "done",
      phase: "done",
      jobId: currentJob.id,
      importReport: currentJob.report,
      detail: `同步完成：新增 ${currentJob.report.created}、补全 ${currentJob.report.updated}、跳过 ${currentJob.report.skipped}、墓碑拦截 ${currentJob.report.tombstoned}`,
      finishedAt: now().toISOString(),
    });
    return state;
  } catch (err) {
    if (err instanceof BilibiliSyncAbortError || signal?.aborted) {
      await emit({
        status: "cancelled",
        phase: "cancelled",
        detail: "已取消 B 站同步",
        error: undefined,
        finishedAt: now().toISOString(),
      });
      return state;
    }
    const message = err instanceof Error ? err.message : String(err);
    await emit({
      status: "error",
      phase: "error",
      detail: message,
      error: message,
      finishedAt: now().toISOString(),
    });
    return state;
  }
}
