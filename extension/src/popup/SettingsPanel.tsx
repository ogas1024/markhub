import { useEffect, useState, type FormEvent } from "react";
import { CheckCircle2, Database, ExternalLink, RefreshCw, ShieldAlert } from "lucide-react";
import {
  getWebExt,
  hasOriginPermissions,
  openExtensionOptionsPage,
  originMatchPattern,
  requestOriginPermissions,
  type WebExtAPI,
} from "../shared/browser";
import { formatSyncTimestamp } from "../shared/format";
import type {
  ExtMessage,
  SimpleOkResponse,
  SyncCacheResponse,
  TestConnectionResponse,
} from "../shared/messages";
import type { ExtensionSettings, PlatformIndicatorMode } from "../shared/types";

export interface SettingsPanelProps {
  ext?: WebExtAPI;
  isOptionsPage?: boolean;
  initialSettings: ExtensionSettings;
  cacheMeta: {
    syncedAt: string | null;
    total: number;
    folderCount: number;
    tagCount: number;
  };
  sendMessage: (msg: ExtMessage) => Promise<unknown>;
  onSettingsSaved: () => void;
}

export function SettingsPanel({
  ext = getWebExt(),
  isOptionsPage = false,
  initialSettings,
  cacheMeta,
  sendMessage,
  onSettingsSaved,
}: SettingsPanelProps) {
  const [serverUrl, setServerUrl] = useState(initialSettings.serverUrl);
  const [apiToken, setApiToken] = useState(initialSettings.apiToken);
  const [aiRecommendEnabled, setAiRecommendEnabled] = useState(initialSettings.aiRecommendEnabled);
  const [autoCaptureThumbnail, setAutoCaptureThumbnail] = useState(
    initialSettings.autoCaptureThumbnail,
  );
  const [hasAutoCaptureHostPerm, setHasAutoCaptureHostPerm] = useState(true);
  const [platformIndicatorMode, setPlatformIndicatorMode] = useState<PlatformIndicatorMode>(
    initialSettings.platformIndicatorMode,
  );
  const [syncIntervalMinutes, setSyncIntervalMinutes] = useState(
    initialSettings.syncIntervalMinutes,
  );

  const [saving, setSaving] = useState(false);
  const [syncing, setSyncing] = useState(false);
  const [feedback, setFeedback] = useState("");
  const [warning, setWarning] = useState("");
  const [errorMsg, setErrorMsg] = useState("");
  const [permissionFailed, setPermissionFailed] = useState(false);

  useEffect(() => {
    let active = true;
    void hasOriginPermissions(["https://*/*", "http://*/*"], ext).then((granted) => {
      if (active) setHasAutoCaptureHostPerm(granted);
    });
    return () => {
      active = false;
    };
  }, [ext]);

  const handleSave = async (e: FormEvent) => {
    e.preventDefault();
    setSaving(true);
    setFeedback("");
    setWarning("");
    setErrorMsg("");
    setPermissionFailed(false);

    try {
      const trimmedUrl = serverUrl.trim();
      const trimmedToken = apiToken.trim();

      if (trimmedUrl) {
        const originPattern = originMatchPattern(trimmedUrl);
        if (!originPattern) {
          setErrorMsg("请输入有效的 http:// 或 https:// 服务器地址");
          return;
        }
        const granted = await requestOriginPermissions([originPattern], ext);
        if (!granted) {
          setPermissionFailed(true);
          setErrorMsg(
            isOptionsPage
              ? `未授予访问 ${originPattern} 的主机权限，请允许权限弹窗或在浏览器扩展管理页开启站点权限后重试`
              : `未授予访问 ${originPattern} 的主机权限。Firefox / Zen 弹窗内授权可能被拦截，可点击右侧按钮在独立设置页中重新授权。`,
          );
          return;
        }
      }

      if (trimmedUrl && trimmedToken) {
        const testRes = (await sendMessage({
          type: "TEST_CONNECTION",
          serverUrl: trimmedUrl,
          apiToken: trimmedToken,
        })) as TestConnectionResponse | undefined;
        if (!testRes?.ok || !testRes.me) {
          setErrorMsg(testRes?.error || "连接 MarkHub 失败，请检查地址和 Token");
          return;
        }
        if (testRes.me.scope === "read_only") {
          setWarning(
            `已连接（${testRes.me.actor}），但当前 Token 为 read_only，仅支持本地已收藏检测，无法保存条目或同步 B 站。`,
          );
        } else {
          setFeedback(`连接成功（${testRes.me.actor} · ${testRes.me.scope}），已刷新本地规范化键缓存`);
        }
      } else {
        setFeedback("设置已保存");
      }

      const saveRes = (await sendMessage({
        type: "SAVE_SETTINGS",
        settings: {
          serverUrl: trimmedUrl,
          apiToken: trimmedToken,
          aiRecommendEnabled,
          autoCaptureThumbnail,
          platformIndicatorMode,
          syncIntervalMinutes,
        },
        triggerSync: Boolean(trimmedUrl && trimmedToken),
      })) as SimpleOkResponse | undefined;

      if (!saveRes?.ok) {
        setErrorMsg(saveRes?.error || "保存设置失败");
        return;
      }
      if (saveRes.error) {
        setWarning(`连接已保存，但本地缓存同步失败：${saveRes.error}`);
      }
      onSettingsSaved();
    } finally {
      setSaving(false);
    }
  };

  const handleSyncCache = async () => {
    setSyncing(true);
    setErrorMsg("");
    setFeedback("");
    setPermissionFailed(false);
    try {
      const originPattern = originMatchPattern(serverUrl || initialSettings.serverUrl);
      if (originPattern) {
        const granted = await requestOriginPermissions([originPattern], ext);
        if (!granted) {
          setPermissionFailed(true);
          setErrorMsg(
            isOptionsPage
              ? `未授予访问 ${originPattern} 的主机权限，请允许权限弹窗后重试`
              : `未授予访问 ${originPattern} 的主机权限。可点击右侧按钮在独立设置页中重新授权。`,
          );
          return;
        }
      }
      const res = (await sendMessage({ type: "SYNC_CACHE" })) as SyncCacheResponse | undefined;
      if (!res?.ok) {
        setErrorMsg(res?.error || "同步本地缓存失败");
        return;
      }
      setFeedback(
        `本地缓存已同步：${res.total} 条规范化键哈希、${res.folderCount} 个文件夹、${res.tagCount} 个标签`,
      );
      onSettingsSaved();
    } finally {
      setSyncing(false);
    }
  };

  return (
    <form className="mh-stack" onSubmit={handleSave}>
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
      {warning && (
        <div role="status" className="mh-banner is-warn">
          <ShieldAlert size={14} style={{ flexShrink: 0, marginTop: 1 }} />
          <span>{warning}</span>
        </div>
      )}
      {feedback && (
        <div role="status" className="mh-banner is-saved">
          <CheckCircle2 size={14} style={{ flexShrink: 0, marginTop: 1 }} />
          <span>{feedback}</span>
        </div>
      )}

      <div className="mh-card mh-stack" style={{ gap: 9 }}>
        <div style={{ fontWeight: 600 }}>MarkHub 服务器连接</div>

        <div className="mh-field">
          <label htmlFor="mh-server-url" className="mh-label">
            服务器地址
          </label>
          <input
            id="mh-server-url"
            type="url"
            className="mh-input mh-mono"
            value={serverUrl}
            onChange={(e) => setServerUrl(e.target.value)}
            placeholder="https://markhub.example.com"
          />
        </div>

        <div className="mh-field">
          <label htmlFor="mh-api-token" className="mh-label">
            <span>API Token（推荐 read_write）</span>
          </label>
          <input
            id="mh-api-token"
            type="password"
            className="mh-input mh-mono"
            value={apiToken}
            onChange={(e) => setApiToken(e.target.value)}
            placeholder="mh_..."
          />
        </div>

        <div className="mh-between">
          <span className="mh-muted">在 MarkHub 设置页签发独立 Bearer Token</span>
          <button type="submit" className="mh-btn mh-btn-primary" disabled={saving}>
            {saving ? "验证并保存…" : "保存并测试连接"}
          </button>
        </div>
      </div>

      <div className="mh-card-subtle mh-stack" style={{ gap: 8 }}>
        <div className="mh-between">
          <span className="mh-row" style={{ gap: 5, fontWeight: 600 }}>
            <Database size={13} />
            本地规范化键哈希缓存（零浏览上报）
          </span>
          <button
            type="button"
            className="mh-btn mh-btn-sm"
            disabled={syncing || !serverUrl.trim() || !apiToken.trim()}
            onClick={() => void handleSyncCache()}
          >
            <RefreshCw size={11} />
            {syncing ? "同步中…" : "立即同步"}
          </button>
        </div>
        <div className="mh-stats-grid mh-mono mh-nums">
          <span>条目哈希 {cacheMeta.total}</span>
          <span>文件夹 {cacheMeta.folderCount}</span>
          <span>标签 {cacheMeta.tagCount}</span>
        </div>
        <div className="mh-muted mh-nums">
          上次同步：{formatSyncTimestamp(cacheMeta.syncedAt)} · 浏览网页时仅在本地比对 SHA-256 哈希，不发任何请求。
        </div>
      </div>

      <div className="mh-card mh-stack" style={{ gap: 9 }}>
        <div style={{ fontWeight: 600 }}>体验偏好</div>

        <label className="mh-checkbox">
          <input
            type="checkbox"
            checked={aiRecommendEnabled}
            onChange={(e) => setAiRecommendEnabled(e.target.checked)}
          />
          <span>保存弹窗异步展示内置 AI 推荐（服务端关闭或断网时自动静默隐藏）</span>
        </label>

        <div className="mh-stack" style={{ gap: 6 }}>
          <label className="mh-checkbox">
            <input
              type="checkbox"
              checked={autoCaptureThumbnail}
              onChange={(e) => setAutoCaptureThumbnail(e.target.checked)}
            />
            <span>
              从 MarkHub 打开缺失缩略图的已收藏网页时，自动截取当前视口补齐缩略图（仅上传压缩图，不发送 Cookie 或页面源码）
            </span>
          </label>
          {autoCaptureThumbnail && !hasAutoCaptureHostPerm && (
            <div className="mh-between" style={{ paddingLeft: 20 }}>
              <span className="mh-muted">
                后台自动截屏需要页面访问权限（手动在弹窗点「截取当前页更新缩略图」无需此权限）
              </span>
              <button
                type="button"
                className="mh-btn mh-btn-sm"
                onClick={() =>
                  void requestOriginPermissions(["https://*/*", "http://*/*"], ext).then((granted) => {
                    setHasAutoCaptureHostPerm(granted);
                    if (!granted) {
                      setPermissionFailed(true);
                      setErrorMsg(
                        isOptionsPage
                          ? "未授予自动截屏所需的页面访问权限，请在权限弹窗中允许后重试"
                          : "未授予自动截屏所需的页面访问权限，可点击上方按钮在独立设置页中授权。",
                      );
                    }
                  })
                }
              >
                授权自动截屏
              </button>
            </div>
          )}
        </div>

        <div className="mh-field">
          <label htmlFor="mh-indicator-mode" className="mh-label">
            B 站 / YouTube / GitHub 页面轻量已收藏浮标
          </label>
          <select
            id="mh-indicator-mode"
            className="mh-select"
            value={platformIndicatorMode}
            onChange={(e) => setPlatformIndicatorMode(e.target.value as PlatformIndicatorMode)}
          >
            <option value="always">视频 / 仓库 / UP 主页面始终显示（已收藏绿标 + 未收藏快捷保存）</option>
            <option value="saved_only">仅当页面已收藏时显示所在文件夹</option>
            <option value="off">关闭页面浮标（仅保留工具栏图标高亮）</option>
          </select>
        </div>

        <div className="mh-field">
          <label htmlFor="mh-sync-interval" className="mh-label">
            自动同步周期（分钟）
          </label>
          <input
            id="mh-sync-interval"
            type="number"
            min={0}
            max={1440}
            className="mh-input mh-mono mh-nums"
            value={syncIntervalMinutes}
            onChange={(e) => setSyncIntervalMinutes(Number(e.target.value) || 0)}
          />
        </div>
      </div>
    </form>
  );
}
