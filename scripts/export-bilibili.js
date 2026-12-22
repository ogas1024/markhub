/**
 * MarkHub Local Bilibili Exporter (Client-Side Only)
 *
 * Security rule: Your Bilibili cookies NEVER leave your browser and are NEVER
 * sent to your MarkHub VPS. Run this script in the browser DevTools Console
 * while logged into https://www.bilibili.com (or https://space.bilibili.com).
 *
 * It politely fetches your favorite folders, saved videos, and followed UP
 * accounts using your existing browser session with jittered delays (avoiding
 * Bilibili -352 risk control) and downloads a local `markhub-bilibili-export.json`
 * file ready for `POST /api/v1/imports/bilibili`.
 */
(async () => {
  const sleep = (ms) => new Promise((resolve) => setTimeout(resolve, ms));
  const jitter = (min = 600, max = 1200) =>
    sleep(min + Math.floor(Math.random() * (max - min)));

  async function apiGet(url) {
    const resp = await fetch(url, { credentials: "include" });
    if (!resp.ok) {
      throw new Error(`HTTP ${resp.status} for ${url}`);
    }
    const body = await resp.json();
    if (body.code !== 0) {
      throw new Error(`Bilibili API error ${body.code}: ${body.message || "unknown"}`);
    }
    return body.data;
  }

  console.log("[MarkHub] Detecting logged-in Bilibili account...");
  const nav = await apiGet("https://api.bilibili.com/x/web-interface/nav");
  if (!nav || !nav.isLogin || !nav.mid) {
    throw new Error("Please log in to bilibili.com before running this script.");
  }
  const mid = nav.mid;
  console.log(`[MarkHub] Logged in as ${nav.uname} (mid=${mid})`);

  // 1. Fetch created favorite folders
  const folderListData = await apiGet(
    `https://api.bilibili.com/x/v3/fav/folder/created/list-all?up_mid=${mid}`
  );
  const rawFolders = (folderListData && folderListData.list) || [];
  const folders = [];

  for (const folder of rawFolders) {
    console.log(`[MarkHub] Exporting favorite folder: ${folder.title} (${folder.media_count} items)`);
    const items = [];
    let pn = 1;
    let hasMore = true;

    while (hasMore) {
      await jitter();
      const page = await apiGet(
        `https://api.bilibili.com/x/v3/fav/resource/list?media_id=${folder.id}&pn=${pn}&ps=20&platform=web`
      );
      const medias = (page && page.medias) || [];
      for (const m of medias) {
        items.push({
          bvid: m.bvid || "",
          aid: m.id || 0,
          title: m.title || "",
          intro: m.intro || "",
          cover: m.cover || "",
          duration: m.duration || 0,
          attr: m.attr || 0,
          pubtime: m.pubtime || 0,
          fav_time: m.fav_time || 0,
          upper: m.upper
            ? {
                mid: m.upper.mid || 0,
                name: m.upper.name || "",
                face: m.upper.face || "",
              }
            : undefined,
        });
      }
      hasMore = Boolean(page && page.has_more && medias.length > 0);
      pn += 1;
    }

    folders.push({
      id: folder.id,
      title: folder.title,
      items,
    });
  }

  // 2. Fetch followed UP accounts (kind=account)
  console.log("[MarkHub] Exporting followed UP accounts...");
  const followings = [];
  let followPage = 1;
  while (true) {
    await jitter();
    const data = await apiGet(
      `https://api.bilibili.com/x/relation/followings?vmid=${mid}&pn=${followPage}&ps=50&order=desc`
    );
    const list = (data && data.list) || [];
    if (list.length === 0) break;
    for (const u of list) {
      followings.push({
        mid: u.mid,
        uname: u.uname || "",
        sign: u.sign || "",
        face: u.face || "",
        mtime: u.mtime || 0,
        official_verify: u.official_verify
          ? { title: u.official_verify.desc || "" }
          : undefined,
      });
    }
    if (list.length < 50) break;
    followPage += 1;
  }

  const payload = {
    schema_version: 1,
    exported_at: new Date().toISOString(),
    folders,
    followings,
  };

  const blob = new Blob([JSON.stringify(payload, null, 2)], {
    type: "application/json",
  });
  const dlUrl = URL.createObjectURL(blob);
  const a = document.createElement("a");
  a.href = dlUrl;
  a.download = `markhub-bilibili-export-${new Date().toISOString().slice(0, 10)}.json`;
  document.body.appendChild(a);
  a.click();
  a.remove();
  URL.revokeObjectURL(dlUrl);

  console.log(
    `[MarkHub] Export complete! Folders=${folders.length}, Followings=${followings.length}. Upload the JSON file to MarkHub.`
  );
})();
