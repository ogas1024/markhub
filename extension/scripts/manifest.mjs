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

export const GECKO_ADDON_ID = "markhub@ogas1024.github.io";
export const GECKO_STRICT_MIN_VERSION = "121.0";
export const GECKO_UPDATE_URL =
  "https://github.com/ogas1024/markhub/releases/latest/download/updates.json";

const EXTENSION_VERSION_RE = /^\d+(?:\.\d+){1,3}$/;

export function normalizeExtensionVersion(rawVersion) {
  const normalized = String(rawVersion ?? "")
    .trim()
    .replace(/^[vV]/, "");
  if (!EXTENSION_VERSION_RE.test(normalized)) {
    throw new Error(
      `Invalid extension version "${rawVersion}" (expected numeric dot-separated version like 0.5.0 or v0.5.0)`,
    );
  }
  return normalized;
}

export function buildUpdateManifest({
  version,
  updateLink,
  updateHash,
  addonId = GECKO_ADDON_ID,
  strictMinVersion = GECKO_STRICT_MIN_VERSION,
}) {
  const normalizedVersion = normalizeExtensionVersion(version);
  if (typeof updateLink !== "string" || !updateLink.startsWith("https://")) {
    throw new Error(`Invalid updateLink "${updateLink}" (must be an https:// URL)`);
  }

  const entry = {
    version: normalizedVersion,
    update_link: updateLink,
    applications: {
      gecko: {
        strict_min_version: strictMinVersion,
      },
    },
  };
  if (updateHash) {
    entry.update_hash = updateHash;
  }

  return {
    addons: {
      [addonId]: {
        updates: [entry],
      },
    },
  };
}

export function buildManifest(target, rawVersion) {
  const version = normalizeExtensionVersion(rawVersion);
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
          id: GECKO_ADDON_ID,
          strict_min_version: GECKO_STRICT_MIN_VERSION,
          update_url: GECKO_UPDATE_URL,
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
