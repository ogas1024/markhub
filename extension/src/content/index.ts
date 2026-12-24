import { getWebExt } from "../shared/browser";
import type { ExtMessage } from "../shared/messages";
import { collectPageItems } from "./collectors";
import { PlatformIndicatorController } from "./indicator";
import { extractPageMetadata } from "./pageMeta";

const ext = getWebExt();

const indicator = new PlatformIndicatorController({
  sendMessage: async (msg) => {
    if (!ext.runtime?.sendMessage) return null;
    return ext.runtime.sendMessage(msg);
  },
});

indicator.start();

// Respond to active-tab metadata and batch DOM collection requests from the MarkHub popup (pure DOM read, zero network).
ext.runtime?.onMessage?.addListener((message, _sender, sendResponse) => {
  const msg = message as ExtMessage | undefined;
  if (msg?.type === "GET_PAGE_META") {
    sendResponse(extractPageMetadata(document, window.location.href));
    return false;
  }
  if (msg?.type === "COLLECT_PAGE_ITEMS") {
    sendResponse(collectPageItems(document, window.location.href));
    return false;
  }
  return false;
});
