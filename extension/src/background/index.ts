import { getWebExt } from "../shared/browser";
import type { ExtMessage } from "../shared/messages";
import { BackgroundController, SYNC_ALARM_NAME } from "./controller";

const ext = getWebExt();
const controller = new BackgroundController({ ext });

ext.runtime?.onInstalled?.addListener(() => {
  void controller.schedulePeriodicSync();
  void controller.refreshActiveTabBadge();
});

ext.runtime?.onStartup?.addListener(() => {
  void controller.schedulePeriodicSync();
  void controller.refreshActiveTabBadge();
});

ext.alarms?.onAlarm?.addListener((alarm) => {
  if (alarm.name === SYNC_ALARM_NAME) {
    void controller.syncLocalCache();
  }
});

// Pure local cache evaluation on tab switch & URL navigation — ZERO network telemetry (A11).
// Tabs opened from the configured MarkHub origin may backfill missing thumbnails when enabled.
ext.tabs?.onCreated?.addListener((tab) => {
  void controller.handleTabCreated(tab);
});

ext.tabs?.onRemoved?.addListener((tabId) => {
  controller.handleTabRemoved(tabId);
});

ext.tabs?.onActivated?.addListener((info) => {
  void controller.handleTabActivated(info.tabId);
});

ext.tabs?.onUpdated?.addListener((tabId, changeInfo, tab) => {
  if (changeInfo.url || changeInfo.status === "complete") {
    void controller.handleTabUpdated(tabId, changeInfo, tab);
  }
});

ext.runtime?.onMessage?.addListener((message, sender, sendResponse) => {
  const msg = message as ExtMessage | undefined;
  if (!msg || typeof msg !== "object" || typeof msg.type !== "string") {
    return false;
  }
  if (msg.type === "GET_PAGE_META") {
    return false;
  }
  controller
    .handleMessage(msg, sender)
    .then((res) => sendResponse(res))
    .catch((err) =>
      sendResponse({
        ok: false,
        error: err instanceof Error ? err.message : String(err),
      }),
    );
  return true; // keep message channel open for async sendResponse (Chrome & Firefox compatible)
});
