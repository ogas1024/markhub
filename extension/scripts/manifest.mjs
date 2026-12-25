export const CONTENT_SCRIPT_MATCHES = [
  "https://www.bilibili.com/video/*",
  "https://m.bilibili.com/video/*",
  "https://space.bilibili.com/*",
  "https://www.youtube.com/*",
  "https://m.youtube.com/*",
  "https://github.com/*",
  "https://x.com/*",
  "https://twitter.com/*",
  "https://linux.do/*",
  "https://www.nodeseek.com/*",
  "https://nodeseek.com/*",
  "https://bbs.nga.cn/*",
  "https://ngabbs.com/*",
  "https://www.reddit.com/*",
  "https://old.reddit.com/*",
];

export function buildManifest(target, version) {
  const base = {
    manifest_version: 3,
    name: "MarkHub",
    version,
    description:
      "Zen / Firefox bookmark companion for MarkHub: local zero-telemetry saved status, AI-assisted quick save, and client-side Bilibili sync.",
    icons: {
      16: "icons/default-16.png",
      32: "icons/default-32.png",
      48: "icons/default-48.png",
      96: "icons/default-96.png",
      128: "icons/default-128.png",
    },
    action: {
      default_title: "MarkHub · 点击收藏当前页面",
      default_popup: "popup.html",
      default_icon: {
        16: "icons/default-16.png",
        32: "icons/default-32.png",
        48: "icons/default-48.png",
      },
    },
    options_ui: {
      page: "options.html",
      open_in_tab: true,
    },
    // Security invariant (A11): NEVER request the "cookies" permission so Bilibili cookies
    // cannot even be read by extension code and never leave the browser.
    // "activeTab" enables user-initiated viewport thumbnail capture (tabs.captureVisibleTab)
    // in the popup without requiring static broad host_permissions.
    permissions: ["storage", "tabs", "alarms", "activeTab"],
    host_permissions: ["https://api.bilibili.com/*"],
    optional_host_permissions: ["https://*/*", "http://*/*"],
    content_scripts: [
      {
        matches: CONTENT_SCRIPT_MATCHES,
        js: ["content.js"],
        run_at: "document_idle",
      },
    ],
  };

  if (target === "firefox") {
    return {
      ...base,
      background: {
        scripts: ["background.js"],
      },
      browser_specific_settings: {
        gecko: {
          id: "markhub@ogas1024.github.io",
          strict_min_version: "121.0",
        },
      },
    };
  }

  return {
    ...base,
    background: {
      service_worker: "background.js",
    },
  };
}
