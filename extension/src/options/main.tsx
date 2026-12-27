import { StrictMode, useCallback, useEffect, useState } from "react";
import { createRoot } from "react-dom/client";
import { Bookmark } from "lucide-react";
import "../popup/styles.css";
import { BilibiliSyncPanel } from "../popup/BilibiliSyncPanel";
import { SettingsPanel } from "../popup/SettingsPanel";
import { getWebExt } from "../shared/browser";
import type { ExtMessage, PopupBootstrapResponse } from "../shared/messages";
import {
  DEFAULT_BILIBILI_SYNC_OPTIONS,
  DEFAULT_SETTINGS,
  IDLE_BILIBILI_SYNC_STATE,
} from "../shared/types";

function OptionsPage() {
  const ext = getWebExt();
  const [bootstrap, setBootstrap] = useState<PopupBootstrapResponse | null>(null);

  const sendMessage = useCallback(
    async (msg: ExtMessage): Promise<unknown> => {
      if (!ext.runtime?.sendMessage) return null;
      return ext.runtime.sendMessage(msg);
    },
    [ext],
  );

  const reload = useCallback(async () => {
    const boot = (await sendMessage({
      type: "GET_POPUP_BOOTSTRAP",
    })) as PopupBootstrapResponse | undefined;
    if (boot) setBootstrap(boot);
  }, [sendMessage]);

  useEffect(() => {
    let active = true;
    void sendMessage({ type: "GET_POPUP_BOOTSTRAP" }).then((raw) => {
      const boot = raw as PopupBootstrapResponse | undefined;
      if (active && boot) setBootstrap(boot);
    });
    return () => {
      active = false;
    };
  }, [sendMessage]);

  return (
    <div className="mh-options-container mh-stack" style={{ gap: 20 }}>
      <header className="mh-between">
        <div className="mh-brand" style={{ fontSize: 16 }}>
          <span className="mh-brand-mark">
            <Bookmark size={13} />
          </span>
          <span>MarkHub 浏览器扩展设置</span>
        </div>
        <span className="mh-pill mh-mono">Zen / Firefox MV3</span>
      </header>

      {!bootstrap ? (
        <div className="mh-muted">加载配置中…</div>
      ) : (
        <div className="mh-stack" style={{ gap: 18 }}>
          <SettingsPanel
            ext={ext}
            isOptionsPage
            initialSettings={bootstrap.settings ?? DEFAULT_SETTINGS}
            cacheMeta={{
              syncedAt: bootstrap.cacheMeta.syncedAt,
              total: bootstrap.cacheMeta.total,
              folderCount: bootstrap.folders.length,
              tagCount: bootstrap.tags.length,
            }}
            sendMessage={sendMessage}
            onSettingsSaved={() => void reload()}
          />

          <section className="mh-stack" style={{ gap: 8 }}>
            <h2 style={{ margin: 0, fontSize: 13, fontWeight: 600 }}>B 站一键采集同步</h2>
            <BilibiliSyncPanel
              ext={ext}
              isOptionsPage
              settings={bootstrap.settings}
              folders={bootstrap.folders}
              initialState={bootstrap.biliSyncState ?? IDLE_BILIBILI_SYNC_STATE}
              initialOptions={bootstrap.biliSyncOptions ?? DEFAULT_BILIBILI_SYNC_OPTIONS}
              sendMessage={sendMessage}
              onSyncCompleted={() => void reload()}
            />
          </section>
        </div>
      )}
    </div>
  );
}

const root = document.getElementById("root");
if (root) {
  createRoot(root).render(
    <StrictMode>
      <OptionsPage />
    </StrictMode>,
  );
}
