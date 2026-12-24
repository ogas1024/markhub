import type { ExtMessage, LocalLookupResult, SaveItemResponse } from "../shared/messages";
import { extractPageMetadata } from "./pageMeta";

export const INDICATOR_HOST_ID = "markhub-platform-indicator";

export interface PlatformIndicatorDeps {
  doc?: Document;
  win?: Window;
  sendMessage: (msg: ExtMessage) => Promise<unknown>;
}

const SHADOW_STYLES = `
:host {
  all: initial;
  position: fixed;
  right: 16px;
  bottom: 16px;
  z-index: 2147483640;
  font-family: -apple-system, BlinkMacSystemFont, "Inter", "PingFang SC", "Hiragino Sans GB", "Microsoft YaHei", sans-serif;
}

.mh-pill {
  display: inline-flex;
  align-items: center;
  gap: 8px;
  max-width: 340px;
  padding: 6px 10px;
  border-radius: 999px;
  border: 1px solid rgba(24, 24, 27, 0.14);
  background: rgba(255, 255, 255, 0.94);
  color: #18181b;
  font-size: 12px;
  line-height: 1.3;
  box-shadow: 0 4px 16px rgba(0, 0, 0, 0.10);
  backdrop-filter: blur(10px);
  transition: opacity 0.15s ease, transform 0.15s ease;
}

.mh-pill[data-saved="true"] {
  border-color: rgba(5, 150, 105, 0.35);
}

.mh-pill[data-saved="false"] {
  opacity: 0.78;
}

.mh-pill[data-saved="false"]:hover {
  opacity: 1;
}

.mh-dot {
  width: 7px;
  height: 7px;
  border-radius: 999px;
  flex-shrink: 0;
  background: #a1a1aa;
}

.mh-pill[data-saved="true"] .mh-dot {
  background: #059669;
}

.mh-label {
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  font-weight: 500;
}

.mh-folder {
  color: #52525b;
  font-weight: 400;
}

.mh-btn {
  all: unset;
  cursor: pointer;
  padding: 2px 7px;
  border-radius: 999px;
  font-size: 11px;
  font-weight: 500;
  color: #18181b;
  background: #f4f4f5;
  flex-shrink: 0;
}

.mh-btn:hover {
  background: #e4e4e7;
}

.mh-btn:disabled {
  opacity: 0.6;
  cursor: default;
}

.mh-close {
  all: unset;
  cursor: pointer;
  width: 18px;
  height: 18px;
  display: inline-flex;
  align-items: center;
  justify-content: center;
  border-radius: 999px;
  color: #71717a;
  font-size: 13px;
  line-height: 1;
  flex-shrink: 0;
}

.mh-close:hover {
  background: rgba(0, 0, 0, 0.06);
  color: #18181b;
}

@media (prefers-color-scheme: dark) {
  .mh-pill {
    border-color: rgba(255, 255, 255, 0.14);
    background: rgba(24, 24, 27, 0.92);
    color: #f4f4f5;
    box-shadow: 0 4px 18px rgba(0, 0, 0, 0.45);
  }
  .mh-pill[data-saved="true"] {
    border-color: rgba(16, 185, 129, 0.45);
  }
  .mh-folder {
    color: #a1a1aa;
  }
  .mh-btn {
    color: #f4f4f5;
    background: #27272a;
  }
  .mh-btn:hover {
    background: #3f3f46;
  }
  .mh-close {
    color: #a1a1aa;
  }
  .mh-close:hover {
    background: rgba(255, 255, 255, 0.1);
    color: #f4f4f5;
  }
}
`;

/**
 * Unobtrusive Shadow DOM saved-status indicator for Bilibili, YouTube, and GitHub pages (F-EXT-3).
 * Queries ONLY the extension's local canonical-key hash cache (ZERO network telemetry while browsing).
 */
export class PlatformIndicatorController {
  private readonly doc: Document;
  private readonly win: Window;
  private readonly sendMessage: (msg: ExtMessage) => Promise<unknown>;

  private dismissedUrl = "";
  private lastCheckedUrl = "";
  private saving = false;
  private hostEl: HTMLElement | null = null;
  private checkTimer: ReturnType<typeof setTimeout> | null = null;
  private observer: MutationObserver | null = null;

  constructor(deps: PlatformIndicatorDeps) {
    this.doc = deps.doc ?? document;
    this.win = deps.win ?? window;
    this.sendMessage = deps.sendMessage;
  }

  start(): void {
    void this.refresh(true);

    const scheduleCheck = () => {
      if (this.checkTimer) clearTimeout(this.checkTimer);
      this.checkTimer = setTimeout(() => {
        void this.refresh(false);
      }, 150);
    };

    this.win.addEventListener("popstate", scheduleCheck);
    this.win.addEventListener("hashchange", scheduleCheck);
    this.win.addEventListener("yt-navigate-finish", scheduleCheck);
    this.win.addEventListener("turbo:load", scheduleCheck);
    this.doc.addEventListener("fullscreenchange", this.handleFullscreenChange);

    if (typeof MutationObserver !== "undefined" && this.doc.documentElement) {
      this.observer = new MutationObserver(() => {
        if (this.win.location.href !== this.lastCheckedUrl) {
          scheduleCheck();
        }
      });
      this.observer.observe(this.doc.documentElement, {
        childList: true,
        subtree: true,
      });
    }
  }

  destroy(): void {
    if (this.checkTimer) clearTimeout(this.checkTimer);
    this.observer?.disconnect();
    this.doc.removeEventListener("fullscreenchange", this.handleFullscreenChange);
    this.removeHost();
  }

  private readonly handleFullscreenChange = (): void => {
    if (!this.hostEl) return;
    this.hostEl.style.display = this.doc.fullscreenElement ? "none" : "";
  };

  async refresh(force = false): Promise<void> {
    const href = this.win.location.href;
    if (!force && href === this.lastCheckedUrl) {
      return;
    }
    this.lastCheckedUrl = href;

    if (this.dismissedUrl === href) {
      this.removeHost();
      return;
    }

    let lookup: LocalLookupResult | null = null;
    try {
      lookup = (await this.sendMessage({
        type: "CHECK_LOCAL_URL",
        url: href,
      })) as LocalLookupResult;
    } catch {
      this.removeHost();
      return;
    }

    if (
      !lookup ||
      !lookup.configured ||
      !lookup.supported ||
      !lookup.isPlatformEntity ||
      lookup.indicatorMode === "off"
    ) {
      this.removeHost();
      return;
    }

    if (lookup.indicatorMode === "saved_only" && !lookup.saved) {
      this.removeHost();
      return;
    }

    this.render(lookup, href);
  }

  private removeHost(): void {
    if (this.hostEl) {
      this.hostEl.remove();
      this.hostEl = null;
      return;
    }
    const existing = this.doc.getElementById(INDICATOR_HOST_ID);
    existing?.remove();
  }

  private render(lookup: LocalLookupResult, href: string): void {
    if (!this.doc.body) return;

    let host = this.doc.getElementById(INDICATOR_HOST_ID);
    if (!host) {
      host = this.doc.createElement("div");
      host.id = INDICATOR_HOST_ID;
      host.attachShadow({ mode: "open" });
      this.doc.body.appendChild(host);
    }
    this.hostEl = host;
    host.style.display = this.doc.fullscreenElement ? "none" : "";

    const shadow = host.shadowRoot;
    if (!shadow) return;
    shadow.replaceChildren();

    const style = this.doc.createElement("style");
    style.textContent = SHADOW_STYLES;
    shadow.appendChild(style);

    const pill = this.doc.createElement("div");
    pill.className = "mh-pill";
    pill.setAttribute("role", "status");
    pill.setAttribute("data-saved", lookup.saved ? "true" : "false");

    const dot = this.doc.createElement("span");
    dot.className = "mh-dot";
    pill.appendChild(dot);

    const label = this.doc.createElement("span");
    label.className = "mh-label";
    if (lookup.saved) {
      label.append("MarkHub · 已收藏");
      const folderSpan = this.doc.createElement("span");
      folderSpan.className = "mh-folder";
      folderSpan.textContent = ` · ${lookup.folderPath || "Inbox"}`;
      label.appendChild(folderSpan);
    } else {
      label.textContent = "MarkHub · 未收藏";
    }
    pill.appendChild(label);

    const actionBtn = this.doc.createElement("button");
    actionBtn.type = "button";
    actionBtn.className = "mh-btn";
    if (lookup.saved) {
      actionBtn.textContent = "打开";
      actionBtn.addEventListener("click", () => {
        void this.sendMessage({ type: "OPEN_MARKHUB", itemId: lookup.itemId });
      });
    } else {
      actionBtn.textContent = this.saving ? "保存中…" : "+ 收藏";
      actionBtn.disabled = this.saving;
      actionBtn.addEventListener("click", () => {
        if (this.saving) return;
        this.saving = true;
        actionBtn.disabled = true;
        actionBtn.textContent = "保存中…";
        const meta = extractPageMetadata(this.doc, href);
        void this.sendMessage({
          type: "SAVE_ITEM",
          payload: {
            url: href,
            title: meta.title,
            ...(meta.thumbnailUrl ? { thumbnail_source_url: meta.thumbnailUrl } : {}),
            capture_channel: "extension",
          },
        })
          .then((resp) => {
            const res = resp as SaveItemResponse | undefined;
            this.saving = false;
            if (res?.ok) {
              void this.refresh(true);
            } else {
              actionBtn.disabled = false;
              actionBtn.textContent = "重试";
            }
          })
          .catch(() => {
            this.saving = false;
            actionBtn.disabled = false;
            actionBtn.textContent = "重试";
          });
      });
    }
    pill.appendChild(actionBtn);

    const closeBtn = this.doc.createElement("button");
    closeBtn.type = "button";
    closeBtn.className = "mh-close";
    closeBtn.setAttribute("aria-label", "关闭提示");
    closeBtn.textContent = "×";
    closeBtn.addEventListener("click", () => {
      this.dismissedUrl = href;
      this.removeHost();
    });
    pill.appendChild(closeBtn);

    shadow.appendChild(pill);
  }
}
