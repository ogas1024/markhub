import { useCallback, useEffect, useState } from "react";
import { Bookmark, BookmarkCheck, Layers, Settings, Tv } from "lucide-react";
import { getWebExt, type WebExtAPI } from "../shared/browser";
import type { ExtMessage, PageMetadata, PopupBootstrapResponse } from "../shared/messages";
import {
  DEFAULT_BILIBILI_SYNC_OPTIONS,
  DEFAULT_SETTINGS,
  IDLE_BILIBILI_SYNC_STATE,
  type ItemDTO,
} from "../shared/types";
import { BilibiliSyncPanel } from "./BilibiliSyncPanel";
import { PageCollectPanel } from "./PageCollectPanel";
import { SavePanel } from "./SavePanel";
import { SettingsPanel } from "./SettingsPanel";

type PopupTab = "save" | "bilibili" | "collect" | "settings";

export interface PopupAppProps {
  ext?: WebExtAPI;
  initialTabMeta?: { tabId?: number; pageMeta: PageMetadata };
  sendMessageOverride?: (msg: ExtMessage) => Promise<unknown>;
}

export function PopupApp({ ext = getWebExt(), initialTabMeta, sendMessageOverride }: PopupAppProps) {
  const [activeTab, setActiveTab] = useState<PopupTab>("save");
  const [loading, setLoading] = useState(true);
  const [tabId, setTabId] = useState<number | undefined>(initialTabMeta?.tabId);
  const [pageMeta, setPageMeta] = useState<PageMetadata>(
    initialTabMeta?.pageMeta ?? { url: "", title: "", description: "", thumbnailUrl: "" },
  );
  const [bootstrap, setBootstrap] = useState<PopupBootstrapResponse | null>(null);

  const sendMessage = useCallback(
    async (msg: ExtMessage): Promise<unknown> => {
      if (sendMessageOverride) return sendMessageOverride(msg);
      if (!ext.runtime?.sendMessage) return null;
      return ext.runtime.sendMessage(msg);
    },
    [ext, sendMessageOverride],
  );

  const fetchBootstrapData = useCallback(
    async (knownUrl?: string) => {
      let currentUrl = knownUrl ?? initialTabMeta?.pageMeta.url ?? "";
      let currentTitle = initialTabMeta?.pageMeta.title ?? "";
      let currentTabId = initialTabMeta?.tabId;
      let extractedMeta: PageMetadata | null = initialTabMeta?.pageMeta ?? null;

      if (!initialTabMeta && ext.tabs?.query) {
        try {
          const tabs = await ext.tabs.query({ active: true, currentWindow: true });
          const active = tabs[0];
          if (active) {
            currentTabId = active.id;
            currentUrl = active.url ?? "";
            currentTitle = active.title ?? "";
            if (typeof active.id === "number" && ext.tabs.sendMessage) {
              try {
                const domMeta = (await ext.tabs.sendMessage(active.id, {
                  type: "GET_PAGE_META",
                })) as PageMetadata | undefined;
                if (domMeta && domMeta.url) {
                  extractedMeta = domMeta;
                }
              } catch {
                // Content script is only injected on supported platform hosts; fallback to tab title/url.
              }
            }
          }
        } catch {
          // ignore tabs query errors
        }
      }

      const resolvedMeta: PageMetadata = extractedMeta ?? {
        url: currentUrl,
        title: currentTitle || currentUrl,
        description: "",
        thumbnailUrl: "",
      };

      const boot = (await sendMessage({
        type: "GET_POPUP_BOOTSTRAP",
        url: currentUrl,
      })) as PopupBootstrapResponse | undefined;

      return { currentTabId, resolvedMeta, boot };
    },
    [ext, initialTabMeta, sendMessage],
  );

  const loadBootstrap = useCallback(
    async (knownUrl?: string) => {
      const { currentTabId, resolvedMeta, boot } = await fetchBootstrapData(knownUrl);
      setTabId(currentTabId);
      setPageMeta(resolvedMeta);
      if (boot) {
        setBootstrap(boot);
      }
      setLoading(false);
    },
    [fetchBootstrapData],
  );

  useEffect(() => {
    let active = true;
    void fetchBootstrapData().then(({ currentTabId, resolvedMeta, boot }) => {
      if (!active) return;
      setTabId(currentTabId);
      setPageMeta(resolvedMeta);
      if (boot) {
        setBootstrap(boot);
        if (!boot.lookup.configured) {
          setActiveTab("settings");
        }
      }
      setLoading(false);
    });
    return () => {
      active = false;
    };
  }, [fetchBootstrapData]);

  const handleItemMutated = (item: ItemDTO) => {
    setBootstrap((prev) => {
      if (!prev) return prev;
      const folder = item.folder_id
        ? prev.folders.find((f) => f.id === item.folder_id)
        : undefined;
      return {
        ...prev,
        lookup: {
          ...prev.lookup,
          saved: true,
          itemId: item.id,
          folderId: item.folder_id ?? null,
          folderName: folder?.name ?? item.folder_name ?? "Inbox",
          folderPath: folder?.path ?? item.folder_name ?? "Inbox",
          hasThumbnail: Boolean(item.thumbnail_path),
        },
      };
    });
  };

  const isSaved = Boolean(bootstrap?.lookup.saved);

  return (
    <div>
      <header className="mh-header">
        <div className="mh-brand">
          <span className={`mh-brand-mark ${isSaved ? "is-saved" : ""}`}>
            {isSaved ? <BookmarkCheck size={12} /> : <Bookmark size={12} />}
          </span>
          <span>MarkHub</span>
        </div>

        <nav className="mh-tabs" aria-label="扩展功能切换">
          <button
            type="button"
            className={`mh-tab ${activeTab === "save" ? "is-active" : ""}`}
            onClick={() => setActiveTab("save")}
          >
            <Bookmark size={11} />
            当前页
          </button>
          <button
            type="button"
            className={`mh-tab ${activeTab === "bilibili" ? "is-active" : ""}`}
            onClick={() => setActiveTab("bilibili")}
          >
            <Tv size={11} />
            B 站同步
          </button>
          <button
            type="button"
            className={`mh-tab ${activeTab === "collect" ? "is-active" : ""}`}
            onClick={() => setActiveTab("collect")}
          >
            <Layers size={11} />
            页内采集
          </button>
          <button
            type="button"
            className={`mh-tab ${activeTab === "settings" ? "is-active" : ""}`}
            onClick={() => setActiveTab("settings")}
          >
            <Settings size={11} />
            设置
          </button>
        </nav>
      </header>

      <main className="mh-main">
        {loading || !bootstrap ? (
          <div className="mh-muted" style={{ padding: "24px 0", textAlign: "center" }}>
            加载中…
          </div>
        ) : activeTab === "save" ? (
          <SavePanel
            tabId={tabId}
            pageMeta={pageMeta}
            lookup={bootstrap.lookup}
            settings={bootstrap.settings}
            folders={bootstrap.folders}
            tags={bootstrap.tags}
            aiStatus={bootstrap.aiStatus}
            sendMessage={sendMessage}
            onOpenSettings={() => setActiveTab("settings")}
            onItemMutated={handleItemMutated}
          />
        ) : activeTab === "bilibili" ? (
          <BilibiliSyncPanel
            ext={ext}
            settings={bootstrap.settings}
            folders={bootstrap.folders}
            initialState={bootstrap.biliSyncState ?? IDLE_BILIBILI_SYNC_STATE}
            initialOptions={bootstrap.biliSyncOptions ?? DEFAULT_BILIBILI_SYNC_OPTIONS}
            sendMessage={sendMessage}
            onOpenSettings={() => setActiveTab("settings")}
            onSyncCompleted={() => void loadBootstrap(pageMeta.url)}
          />
        ) : activeTab === "collect" ? (
          <PageCollectPanel
            ext={ext}
            tabId={tabId}
            settings={bootstrap.settings}
            folders={bootstrap.folders}
            sendMessage={sendMessage}
            onOpenSettings={() => setActiveTab("settings")}
            onSyncCompleted={() => void loadBootstrap(pageMeta.url)}
          />
        ) : (
          <SettingsPanel
            ext={ext}
            initialSettings={bootstrap.settings ?? DEFAULT_SETTINGS}
            cacheMeta={{
              syncedAt: bootstrap.cacheMeta.syncedAt,
              total: bootstrap.cacheMeta.total,
              folderCount: bootstrap.folders.length,
              tagCount: bootstrap.tags.length,
            }}
            sendMessage={sendMessage}
            onSettingsSaved={() => void loadBootstrap(pageMeta.url)}
          />
        )}
      </main>
    </div>
  );
}
