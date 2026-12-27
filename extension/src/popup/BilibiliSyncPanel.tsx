import { useEffect, useState } from "react";
import { CheckCircle2, Download, ExternalLink, ShieldCheck, Square, Tv } from "lucide-react";
import {
  getWebExt,
  openExtensionOptionsPage,
  originMatchPattern,
  requestOriginPermissions,
  type WebExtAPI,
} from "../shared/browser";
import type { BilibiliSyncActionResponse, ExtMessage } from "../shared/messages";
import type {
  BilibiliSyncOptions,
  BilibiliSyncState,
  CachedFolder,
  ExtensionSettings,
} from "../shared/types";

export interface BilibiliSyncPanelProps {
  ext?: WebExtAPI;
  isOptionsPage?: boolean;
  settings: ExtensionSettings;
  folders: CachedFolder[];
  initialState: BilibiliSyncState;
  initialOptions: BilibiliSyncOptions;
  sendMessage: (msg: ExtMessage) => Promise<unknown>;
  onOpenSettings?: () => void;
  onSyncCompleted?: () => void;
}

export function BilibiliSyncPanel({
  ext = getWebExt(),
  isOptionsPage = false,
  settings,
  folders,
  initialState,
  initialOptions,
  sendMessage,
  onOpenSettings,
  onSyncCompleted,
}: BilibiliSyncPanelProps) {
  const [options, setOptions] = useState<BilibiliSyncOptions>(initialOptions);
  const [syncState, setSyncState] = useState<BilibiliSyncState>(initialState);
  const [errorMsg, setErrorMsg] = useState("");
  const [permissionFailed, setPermissionFailed] = useState(false);

  const isConfigured = Boolean(settings.serverUrl.trim() && settings.apiToken.trim());
  const isActive =
    syncState.status === "running" ||
    syncState.status === "uploading" ||
    syncState.status === "polling";

  useEffect(() => {
    if (!isActive) return;
    const timer = setInterval(() => {
      void sendMessage({ type: "GET_BILIBILI_SYNC_STATE" }).then((raw) => {
        const next = raw as BilibiliSyncState | undefined;
        if (!next) return;
        setSyncState(next);
        if (next.status === "done") {
          onSyncCompleted?.();
        }
      });
    }, 600);
    return () => clearInterval(timer);
  }, [isActive, sendMessage, onSyncCompleted]);

  const handleStart = async () => {
    setErrorMsg("");
    setPermissionFailed(false);
    if (!options.includeCreatedFolders && !options.includeCollectedFolders && !options.includeFollowings) {
      setErrorMsg("请至少勾选一项要采集的 B 站内容");
      return;
    }

    // Request all required Firefox/Zen MV3 host permissions in a single batched call
    // synchronously from this explicit user gesture (no preceding await).
    const requiredOrigins = ["https://api.bilibili.com/*"];
    const serverOrigin = originMatchPattern(settings.serverUrl);
    if (serverOrigin) {
      requiredOrigins.push(serverOrigin);
    }
    const granted = await requestOriginPermissions(requiredOrigins, ext);
    if (!granted) {
      setPermissionFailed(true);
      setErrorMsg(
        isOptionsPage
          ? `未授予访问 ${requiredOrigins.join("、")} 的主机权限，请允许权限弹窗后重试`
          : `未授予访问 ${requiredOrigins.join("、")} 的主机权限。Firefox / Zen 弹窗内授权可能被拦截，可点击右侧按钮在独立设置页中重新授权。`,
      );
      return;
    }

    const res = (await sendMessage({
      type: "START_BILIBILI_SYNC",
      options,
    })) as BilibiliSyncActionResponse | undefined;
    if (!res?.ok) {
      setErrorMsg(res?.error || "启动 B 站同步失败");
      return;
    }
    setSyncState(res.state);
  };

  const handleCancel = async () => {
    const res = (await sendMessage({ type: "CANCEL_BILIBILI_SYNC" })) as
      | BilibiliSyncActionResponse
      | undefined;
    if (res?.state) {
      setSyncState(res.state);
    }
  };

  const progressPct = (() => {
    if (syncState.status === "done") return 100;
    if (syncState.status === "polling" && syncState.importReport?.total) {
      return Math.min(
        99,
        Math.round((syncState.importReport.processed / syncState.importReport.total) * 100),
      );
    }
    if (syncState.status === "uploading") return 88;
    if (syncState.foldersFound > 0) {
      return Math.min(82, Math.round((syncState.foldersDone / syncState.foldersFound) * 80) + 5);
    }
    return isActive ? 12 : 0;
  })();

  return (
    <div className="mh-stack">
      <div className="mh-banner">
        <ShieldCheck size={15} style={{ flexShrink: 0, marginTop: 1 }} />
        <div>
          <div style={{ fontWeight: 600 }}>浏览器登录态采集 · Cookie 永不离开本机</div>
          <div className="mh-muted" style={{ marginTop: 2 }}>
            在扩展后台复用当前 Zen / Firefox 登录态与家用 IP，按 BiliShelf 节奏抖动节流（含 WBI 签名与{" "}
            <code className="mh-mono">-352</code> 退避重试），仅把视频与 UP 主元数据推送至 MarkHub。
          </div>
        </div>
      </div>

      {!isConfigured && (
        <div className="mh-banner is-warn">
          <div style={{ flex: 1 }}>请先配置 MarkHub 服务器与读写 API Token</div>
          {onOpenSettings && (
            <button type="button" className="mh-btn mh-btn-sm" onClick={onOpenSettings}>
              去配置
            </button>
          )}
        </div>
      )}

      {errorMsg && (
        <div role="alert" className="mh-banner is-error">
          <div style={{ flex: 1, minWidth: 0 }}>{errorMsg}</div>
          {permissionFailed && !isOptionsPage && (
            <button
              type="button"
              className="mh-btn mh-btn-sm"
              onClick={() => void openExtensionOptionsPage(ext)}
            >
              <ExternalLink size={11} />
              打开独立设置页
            </button>
          )}
        </div>
      )}

      <div className="mh-card mh-stack" style={{ gap: 8 }}>
        <div className="mh-row" style={{ gap: 6, fontWeight: 600 }}>
          <Tv size={13} />
          <span>采集范围</span>
        </div>

        <label className="mh-checkbox">
          <input
            type="checkbox"
            disabled={isActive}
            checked={options.includeCreatedFolders}
            onChange={(e) =>
              setOptions((prev) => ({ ...prev, includeCreatedFolders: e.target.checked }))
            }
          />
          <span>自建收藏夹与视频（自动保留失效视频标记与封面）</span>
        </label>

        <label className="mh-checkbox">
          <input
            type="checkbox"
            disabled={isActive}
            checked={options.includeCollectedFolders}
            onChange={(e) =>
              setOptions((prev) => ({ ...prev, includeCollectedFolders: e.target.checked }))
            }
          />
          <span>收藏的他人合集 / 收藏夹</span>
        </label>

        <label className="mh-checkbox">
          <input
            type="checkbox"
            disabled={isActive}
            checked={options.includeFollowings}
            onChange={(e) =>
              setOptions((prev) => ({ ...prev, includeFollowings: e.target.checked }))
            }
          />
          <span>
            关注的 UP 主与关注分组（入库为 <code className="mh-mono">kind=account</code>）
          </span>
        </label>
      </div>

      <div className="mh-card mh-stack" style={{ gap: 8 }}>
        <div style={{ fontWeight: 600 }}>入库选项（幂等查漏补缺，不覆盖个人笔记）</div>

        <label className="mh-checkbox">
          <input
            type="checkbox"
            disabled={isActive}
            checked={options.groupAsDraftTag}
            onChange={(e) =>
              setOptions((prev) => ({ ...prev, groupAsDraftTag: e.target.checked }))
            }
          />
          <span>将收藏夹名 / 关注分组名一次性转为草稿标签（整理后零残留）</span>
        </label>

        <label className="mh-checkbox">
          <input
            type="checkbox"
            disabled={isActive}
            checked={options.preserveFolders}
            onChange={(e) =>
              setOptions((prev) => ({ ...prev, preserveFolders: e.target.checked }))
            }
          />
          <span>按原收藏夹名自动创建 MarkHub 文件夹</span>
        </label>

        {!options.preserveFolders && (
          <div className="mh-field">
            <label htmlFor="mh-bili-target-folder" className="mh-label">
              目标文件夹（可选）
            </label>
            <select
              id="mh-bili-target-folder"
              className="mh-select"
              disabled={isActive}
              value={options.targetFolderId}
              onChange={(e) =>
                setOptions((prev) => ({ ...prev, targetFolderId: e.target.value }))
              }
            >
              <option value="">收件箱 (Inbox)</option>
              {folders.map((f) => (
                <option key={f.id} value={f.id}>
                  {f.path}
                </option>
              ))}
            </select>
          </div>
        )}
      </div>

      {syncState.status !== "idle" && (
        <div className="mh-card-subtle mh-stack" style={{ gap: 7 }} data-testid="bili-sync-progress">
          <div className="mh-between">
            <span className="mh-row" style={{ gap: 5, fontWeight: 600 }}>
              {syncState.status === "done" && <CheckCircle2 size={13} />}
              <span>
                {syncState.status === "done"
                  ? "同步完成"
                  : syncState.status === "error"
                    ? "同步失败"
                    : syncState.status === "cancelled"
                      ? "已取消"
                      : "正在后台同步（关闭弹窗不中断）"}
              </span>
            </span>
            {syncState.accountName && <span className="mh-pill">{syncState.accountName}</span>}
          </div>

          <div className="mh-progress-track">
            <div
              className={`mh-progress-fill ${
                syncState.status === "done"
                  ? "is-done"
                  : syncState.status === "error"
                    ? "is-error"
                    : ""
              }`}
              style={{ width: `${progressPct}%` }}
            />
          </div>

          <div style={{ fontSize: 11.5 }}>{syncState.detail}</div>

          <div className="mh-stats-grid mh-mono mh-nums">
            <span>
              收藏夹 {syncState.foldersDone}/{syncState.foldersFound}
            </span>
            <span>视频 {syncState.videosCollected}</span>
            <span>UP 主 {syncState.followingsCollected}</span>
          </div>

          {syncState.importReport && (
            <div className="mh-stats-grid mh-mono mh-nums" style={{ borderTop: "1px solid var(--border)", paddingTop: 6 }}>
              <span>新增 {syncState.importReport.created}</span>
              <span>补全 {syncState.importReport.updated}</span>
              <span>跳过 {syncState.importReport.skipped}</span>
              <span>墓碑拦截 {syncState.importReport.tombstoned}</span>
              <span>草稿标签 +{syncState.importReport.draft_tags_created}</span>
              <span>封面队列 {syncState.importReport.thumbnails_queued}</span>
            </div>
          )}
        </div>
      )}

      <div className="mh-between">
        {isActive ? (
          <button type="button" className="mh-btn" onClick={() => void handleCancel()}>
            <Square size={12} />
            取消同步
          </button>
        ) : (
          <span className="mh-muted">先在浏览器登录 bilibili.com 即可一键启动</span>
        )}

        <button
          type="button"
          className="mh-btn mh-btn-primary"
          disabled={!isConfigured || isActive}
          onClick={() => void handleStart()}
        >
          <Download size={13} />
          {isActive ? "同步进行中…" : "一键同步 B 站到 MarkHub"}
        </button>
      </div>
    </div>
  );
}
