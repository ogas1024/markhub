import type { CollectedPageBatch } from "../shared/types";

function isHost(hostname: string, domain: string): boolean {
  const h = hostname.toLowerCase();
  return h === domain || h.endsWith(`.${domain}`);
}

function absUrl(raw: string | null | undefined, base: string): string {
  const s = (raw ?? "").trim();
  if (!s) return "";
  try {
    const u = new URL(s, base);
    if (u.protocol === "http:" || u.protocol === "https:") {
      return u.toString();
    }
  } catch {
    // ignore malformed URLs
  }
  return "";
}

function collectYouTubePage(doc: Document, href: string): CollectedPageBatch {
  const u = new URL(href);
  const listId = u.searchParams.get("list") ?? "";
  let playlistTitle =
    doc
      .querySelector(
        "ytd-playlist-header-renderer h1, ytd-playlist-header-renderer yt-formatted-string.title, yt-dynamic-sizing-formatted-string#text, h1.style-scope.ytd-playlist-sidebar-primary-info-renderer",
      )
      ?.textContent?.trim() ?? "";
  if (!playlistTitle) {
    if (listId === "WL") {
      playlistTitle = "Watch Later";
    } else if (listId === "LL") {
      playlistTitle = "Liked Videos";
    } else {
      playlistTitle = doc.title.replace(/\s*-\s*YouTube$/i, "").trim() || "YouTube Playlist";
    }
  }

  const seen = new Set<string>();
  const items: Array<Record<string, unknown>> = [];

  const containers = doc.querySelectorAll(
    "ytd-playlist-video-renderer, ytd-video-renderer, ytd-rich-item-renderer, ytm-playlist-video-renderer",
  );
  const extractFromNode = (node: Element) => {
    const link = node.querySelector<HTMLAnchorElement>('a#video-title, a[href*="/watch?v="], a[href*="/shorts/"]');
    const urlStr = absUrl(link?.getAttribute("href"), href);
    if (!urlStr) return;
    let videoId = "";
    try {
      const parsed = new URL(urlStr);
      videoId = parsed.searchParams.get("v") ?? "";
      if (!videoId) {
        const m = parsed.pathname.match(/^\/shorts\/([A-Za-z0-9_-]{11})/);
        if (m?.[1]) videoId = m[1];
      }
    } catch {
      return;
    }
    if (!videoId || seen.has(videoId)) return;
    seen.add(videoId);

    const title =
      link?.getAttribute("title")?.trim() ||
      link?.textContent?.trim() ||
      `YouTube Video (${videoId})`;
    const channel =
      node
        .querySelector("ytd-channel-name a, #channel-name a, .ytd-channel-name, #text.ytd-channel-name")
        ?.textContent?.trim() ?? "";
    const duration =
      node
        .querySelector("ytd-thumbnail-overlay-time-status-renderer span, badge-shape .badge-shape-wiz__text")
        ?.textContent?.trim() ?? "";
    const thumb = absUrl(
      node.querySelector<HTMLImageElement>("img")?.getAttribute("src"),
      href,
    );

    items.push({
      video_id: videoId,
      url: `https://www.youtube.com/watch?v=${videoId}`,
      title,
      ...(channel ? { channel } : {}),
      ...(duration ? { duration } : {}),
      ...(thumb ? { thumbnail: thumb } : {}),
    });
  };

  if (containers.length > 0) {
    containers.forEach(extractFromNode);
  } else {
    doc.querySelectorAll<HTMLAnchorElement>('a[href*="/watch?v="]').forEach((a) => {
      const urlStr = absUrl(a.getAttribute("href"), href);
      if (!urlStr) return;
      try {
        const vid = new URL(urlStr).searchParams.get("v") ?? "";
        if (!vid || seen.has(vid)) return;
        seen.add(vid);
        items.push({
          video_id: vid,
          url: `https://www.youtube.com/watch?v=${vid}`,
          title: a.getAttribute("title")?.trim() || a.textContent?.trim() || vid,
        });
      } catch {
        // ignore
      }
    });
  }

  return {
    supported: true,
    source: "youtube",
    label: `YouTube · ${playlistTitle}`,
    count: items.length,
    hint:
      items.length === 0
        ? "当前页未检测到视频列表；请打开「稍后再看」或播放列表页后向下滚动加载再采集。"
        : `已从当前 DOM 读取 ${items.length} 条视频（Cookie 不离浏览器）。`,
    payload: {
      schema_version: 1,
      playlists: [{ title: playlistTitle, items }],
    },
  };
}

function collectXPage(doc: Document, href: string): CollectedPageBatch {
  const u = new URL(href);
  const isBookmarks = u.pathname.startsWith("/i/bookmarks");
  const folderName = isBookmarks ? "X Bookmarks" : "";

  const seen = new Set<string>();
  const bookmarks: Array<Record<string, unknown>> = [];

  const articles = doc.querySelectorAll('article[data-testid="tweet"]');
  articles.forEach((article) => {
    const statusLink = article.querySelector<HTMLAnchorElement>('a[href*="/status/"]');
    const statusUrl = absUrl(statusLink?.getAttribute("href"), href);
    if (!statusUrl) return;
    const match = statusUrl.match(/https?:\/\/(?:www\.|mobile\.)?(?:x|twitter)\.com\/([^/]+)\/status\/(\d+)/i);
    if (!match?.[1] || !match[2]) return;
    const screenName = match[1];
    const id = match[2];
    if (seen.has(id)) return;
    seen.add(id);

    const text = article.querySelector('[data-testid="tweetText"]')?.textContent?.trim() ?? "";
    const timeEl = article.querySelector<HTMLTimeElement>("time[datetime]");
    const createdAt = timeEl?.getAttribute("datetime") ?? "";
    const mediaImg = article.querySelector<HTMLImageElement>('img[src*="pbs.twimg.com/media"]');
    const thumbnail = absUrl(mediaImg?.getAttribute("src"), href);

    bookmarks.push({
      id,
      url: `https://x.com/${screenName}/status/${id}`,
      screen_name: screenName,
      full_text: text,
      ...(createdAt ? { created_at: createdAt } : {}),
      ...(thumbnail ? { thumbnail } : {}),
      ...(folderName ? { bookmark_folder: folderName } : {}),
    });
  });

  return {
    supported: true,
    source: "x",
    label: isBookmarks ? "X · 书签页" : "X / Twitter 当前页",
    count: bookmarks.length,
    hint:
      bookmarks.length === 0
        ? "当前页未检测到推文卡片；请打开 x.com/i/bookmarks 或时间线后重试（长列表可配合 twitter-web-exporter）。"
        : `已从当前页面 DOM 读取 ${bookmarks.length} 条推文（Cookie 不离浏览器）。`,
    payload: {
      schema_version: 1,
      bookmarks,
    },
  };
}

function collectForumPage(doc: Document, href: string, hostname: string): CollectedPageBatch {
  const seen = new Set<string>();
  const items: Array<Record<string, unknown>> = [];
  let label = "论坛当前页";
  let forumName = hostname;

  if (isHost(hostname, "linux.do")) {
    label = "Linux.DO 当前页";
    forumName = "Linux.DO";
    const rows = doc.querySelectorAll("tr.bookmark-list-item, tr.topic-list-item, .topic-list-body tr");
    const extractLink = (a: HTMLAnchorElement, container?: Element) => {
      const fullUrl = absUrl(a.getAttribute("href"), href);
      const m = fullUrl.match(/https?:\/\/linux\.do\/t\/(?:[^/]+\/)?(\d+)/i);
      if (!m?.[1] || seen.has(m[1])) return;
      seen.add(m[1]);
      const title = a.textContent?.trim() ?? "";
      if (!title) return;
      const category = container?.querySelector(".category-name, .badge-category__name")?.textContent?.trim() ?? "";
      const excerpt = container?.querySelector(".post-excerpt, .topic-excerpt")?.textContent?.trim() ?? "";
      items.push({
        url: fullUrl,
        title,
        ...(category ? { category } : {}),
        ...(excerpt ? { excerpt } : {}),
      });
    };
    if (rows.length > 0) {
      rows.forEach((row) => {
        const a = row.querySelector<HTMLAnchorElement>('a.title, a[href*="/t/"]');
        if (a) extractLink(a, row);
      });
    } else {
      doc.querySelectorAll<HTMLAnchorElement>('a[href*="/t/"]').forEach((a) => extractLink(a));
    }
  } else if (isHost(hostname, "reddit.com")) {
    label = "Reddit 当前页";
    forumName = "Reddit";
    doc.querySelectorAll("shreddit-post, div.thing[data-permalink]").forEach((el) => {
      const perm = el.getAttribute("permalink") || el.getAttribute("data-permalink") || "";
      const fullUrl = absUrl(perm, "https://www.reddit.com");
      const m = fullUrl.match(/\/comments\/([0-9a-zA-Z]+)/);
      if (!m?.[1]) return;
      const key = m[1].toLowerCase();
      if (seen.has(key)) return;
      seen.add(key);
      const title =
        el.getAttribute("post-title")?.trim() ||
        el.querySelector("a.title, [slot='title']")?.textContent?.trim() ||
        `Reddit ${key}`;
      const subreddit =
        el.getAttribute("subreddit-prefixed-name")?.trim() ||
        el.getAttribute("data-subreddit-prefixed")?.trim() ||
        "";
      const author = el.getAttribute("author")?.trim() || el.getAttribute("data-author")?.trim() || "";
      items.push({
        url: fullUrl,
        title,
        ...(subreddit ? { subreddit } : {}),
        ...(author ? { author } : {}),
      });
    });
    if (items.length === 0) {
      doc.querySelectorAll<HTMLAnchorElement>('a[href*="/comments/"]').forEach((a) => {
        const fullUrl = absUrl(a.getAttribute("href"), href);
        const m = fullUrl.match(/\/r\/([^/]+)\/comments\/([0-9a-zA-Z]+)/);
        if (!m?.[2]) return;
        const key = m[2].toLowerCase();
        if (seen.has(key)) return;
        const title = a.textContent?.trim() ?? "";
        if (!title) return;
        seen.add(key);
        items.push({
          url: fullUrl,
          title,
          subreddit: `r/${m[1]}`,
        });
      });
    }
  } else if (isHost(hostname, "nodeseek.com")) {
    label = "NodeSeek 当前页";
    forumName = "NodeSeek";
    doc.querySelectorAll<HTMLAnchorElement>('a[href*="/post-"]').forEach((a) => {
      const fullUrl = absUrl(a.getAttribute("href"), href);
      const m = fullUrl.match(/\/post-(\d+)-/);
      if (!m?.[1] || seen.has(m[1])) return;
      const title = a.textContent?.trim() ?? "";
      if (!title) return;
      seen.add(m[1]);
      items.push({ url: fullUrl, title, forum: "NodeSeek" });
    });
  } else if (isHost(hostname, "nga.cn") || isHost(hostname, "ngabbs.com") || isHost(hostname, "nga.178.com")) {
    label = "NGA 当前页";
    forumName = "NGA";
    doc.querySelectorAll<HTMLAnchorElement>('a[href*="read.php?tid="]').forEach((a) => {
      const fullUrl = absUrl(a.getAttribute("href"), href);
      try {
        const tid = new URL(fullUrl).searchParams.get("tid") ?? "";
        if (!tid || seen.has(tid)) return;
        const title = a.textContent?.trim() ?? "";
        if (!title) return;
        seen.add(tid);
        items.push({ url: fullUrl, title, forum: "NGA" });
      } catch {
        // ignore
      }
    });
  }

  return {
    supported: true,
    source: "forum",
    forumType: "json",
    baseUrl: `https://${hostname}`,
    label,
    count: items.length,
    hint:
      items.length === 0
        ? `当前 ${forumName} 页面未检测到帖子列表。`
        : `已从当前页面 DOM 读取 ${items.length} 条 ${forumName} 帖子（Cookie 不离浏览器）。`,
    payload: {
      forum: forumName,
      items,
    },
  };
}

/**
 * Pure DOM batch collector for client-side cookie-gated lists (YouTube Watch Later / playlists,
 * X bookmarks, Linux.DO / Reddit / NodeSeek / NGA pages). Never makes network requests or touches cookies.
 */
export function collectPageItems(doc: Document, href: string): CollectedPageBatch {
  let hostname = "";
  try {
    hostname = new URL(href).hostname.toLowerCase();
  } catch {
    return {
      supported: false,
      source: "youtube",
      label: "不支持的页面",
      count: 0,
      hint: "请打开 YouTube 稍后再看/播放列表、X 书签页，或 Linux.DO / Reddit / NodeSeek / NGA 页面后使用页内批量采集。",
      payload: {},
    };
  }

  if (isHost(hostname, "youtube.com")) {
    return collectYouTubePage(doc, href);
  }
  if (isHost(hostname, "x.com") || isHost(hostname, "twitter.com")) {
    return collectXPage(doc, href);
  }
  if (
    isHost(hostname, "linux.do") ||
    isHost(hostname, "reddit.com") ||
    isHost(hostname, "nodeseek.com") ||
    isHost(hostname, "nga.cn") ||
    isHost(hostname, "ngabbs.com") ||
    isHost(hostname, "nga.178.com")
  ) {
    return collectForumPage(doc, href, hostname);
  }

  return {
    supported: false,
    source: "youtube",
    label: "当前页非支持的批量采集站点",
    count: 0,
    hint: "支持在 YouTube 稍后再看 / 播放列表、X 书签页，以及 Linux.DO / Reddit / NodeSeek / NGA 列表页一键采集推送。",
    payload: {},
  };
}
