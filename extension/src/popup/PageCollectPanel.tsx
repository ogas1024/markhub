import { useCallback, useEffect, useState } from "react";
import { CheckCircle2, Download, ExternalLink, Layers, RefreshCw, ShieldCheck } from "lucide-react";
import {
  getWebExt,
  openExtensionOptionsPage,
  originMatchPattern,
  requestOriginPermissions,
  type WebExtAPI,
} from "../shared/browser";
import type { ExtMessage, PushCollectedBatchResponse } from "../shared/messages";
import type {
  CachedFolder,
  CollectedPageBatch,
  ExtensionSettings,
  ImportJobDTO,
} from "../shared/types";

export interface PageCollectPanelProps {
  ext?: WebExtAPI;
  tabId?: number;
  settings: ExtensionSettings;
  folders: CachedFolder[];
  sendMessage: (msg: ExtMessage) => Promise<unknown>;
  onOpenSettings?: () => void;
  onSyncCompleted?: () => void;
}

export function PageCollectPanel({
  ext = getWebExt(),
  tabId,
  settings,
  folders,
  sendMessage,
  onOpenSettings,
  onSyncCompleted,
}: PageCollectPanelProps) {
  const [batch, setBatch] = useState<CollectedPageBatch | null>(null);
  const [scanning, setScanning] = useState(true);
  const [pushing, setPushing] = useState(false);
  const [preserveFolders, setPreserveFolders] = useState(false);
  const [groupAsDraftTag, setGroupAsDraftTag] = useState(true);
  const [targetFolderId, setTargetFolderId] = useState("");
  const [job, setJob] = useState<ImportJobDTO | null>(null);
  const [errorMsg, setErrorMsg] = useState("");
  const [permissionFailed, setPermissionFailed] = useState(false);

  const isConfigured = Boolean(settings.serverUrl.trim() && settings.apiToken.trim());

  const queryActiveTabBatch = useCallback(async (): Promise<CollectedPageBatch> => {
    try {
      if (typeof tabId === "number" && ext.tabs?.sendMessage) {
        const res = (await ext.tabs.sendMessage(tabId, {
          type: "COLLECT_PAGE_ITEMS",
        })) as CollectedPageBatch | undefined;
        if (res) {
          return res;
        }
      }
      return {
        supported: false,
        source: "youtube",
        label: "当前页无法扫描",
        count: 0,
        hint: "请打开 YouTube 稍后再看 / 播放列表、X 书签页或 Linux.DO / Reddit / NodeSeek / NGA 页面后点击重新扫描。",
        payload: {},
      };
    } catch {
      return {
        supported: false,
        source: "youtube",
        label: "当前页未注入采集脚本",
        count: 0,
        hint: "仅支持 YouTube、X / Twitter、Linux.DO、Reddit、NodeSeek、NGA 页面；若刚安装扩展请先刷新该标签页。",
        payload: {},
      };
    }
  }, [ext, tabId]);

  const scanActiveTab = useCallback(async () => {
    setScanning(true);
    setErrorMsg("");
    const result = await queryActiveTabBatch();
    setBatch(result);
    setScanning(false);
  }, [queryActiveTabBatch]);

  useEffect(() => {
    let active = true;
    void queryActiveTabBatch().then((result) => {
      if (!active) return;
      setBatch(result);
      setScanning(false);
    });
    return () => {
      active = false;
    };
  }, [queryActiveTabBatch]);

  const handlePush = async () => {
    if (!batch || !batch.supported || batch.count === 0) return;
    setErrorMsg("");
    setPermissionFailed(false);
    setPushing(true);
    try {
      const serverOrigin = originMatchPattern(settings.serverUrl);
      if (serverOrigin) {
        const granted = await requestOriginPermissions([serverOrigin], ext);
        if (!granted) {
          setPermissionFailed(true);
          setErrorMsg(
            `未授予访问 ${serverOrigin} 的主机权限。Firefox / Zen 弹窗内授权可能被拦截，可点击右侧按钮在独立设置页中重新授权。`,
          );
          return;
        }
      }
      const res = (await sendMessage({
        type: "PUSH_COLLECTED_BATCH",
        batch,
        options: {
          preserveFolders,
          groupAsDraftTag,
          ...(!preserveFolders && targetFolderId ? { targetFolderId } : {}),
        },
      })) as PushCollectedBatchResponse | undefined;
      if (!res?.ok || !res.job) {
        setErrorMsg(res?.error || "推送到 MarkHub 失败");
        return;
      }
      setJob(res.job);
      if (res.job.status === "done") {
        onSyncCompleted?.();
      }
    } finally {
      setPushing(false);
    }
  };

  return (
    <div className="mh-stack">
      <div className="mh-banner">
        <ShieldCheck size={15} style={{ flexShrink: 0, marginTop: 1 }} />
        <div>
          <div style={{ fontWeight: 600 }}>纯 DOM 页内采集 · Cookie 永不离开浏览器</div>
          <div className="mh-muted" style={{ marginTop: 2 }}>
            直接读取当前打开的 YouTube「稍后再看」/ 播放列表、X 书签页或 Linux.DO / Reddit / NodeSeek / NGA
            页面内容并幂等推送至 MarkHub（绝不访问 Cookie）。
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
          {permissionFailed && (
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
        <div className="mh-between">
          <span className="mh-row" style={{ gap: 5, fontWeight: 600 }}>
            <Layers size={13} />
            <span>{batch?.label || "扫描当前标签页…"}</span>
          </span>
          <button
            type="button"
            className="mh-btn mh-btn-sm"
            disabled={scanning}
            onClick={() => void scanActiveTab()}
          >
            <RefreshCw size={11} />
            {scanning ? "扫描中…" : "重新扫描"}
          </button>
        </div>

        <div className="mh-muted">{batch?.hint}</div>

        {batch?.supported && (
          <div className="mh-stats-grid mh-mono mh-nums">
            <span>来源：{batch.source}</span>
            <span>已识别条目：{batch.count}</span>
          </div>
        )}
      </div>

      {batch?.supported && batch.count > 0 && (
        <div className="mh-card mh-stack" style={{ gap: 8 }}>
          <div style={{ fontWeight: 600 }}>入库选项（幂等去重 + 墓碑保护）</div>
          <label className="mh-checkbox">
            <input
              type="checkbox"
              disabled={pushing}
              checked={groupAsDraftTag}
              onChange={(e) => setGroupAsDraftTag(e.target.checked)}
            />
            <span>将播放列表 / 书签分组 / 板块名一次性转为草稿标签</span>
          </label>
          <label className="mh-checkbox">
            <input
              type="checkbox"
              disabled={pushing}
              checked={preserveFolders}
              onChange={(e) => setPreserveFolders(e.target.checked)}
            />
            <span>按来源分组自动创建 MarkHub 文件夹</span>
          </label>
          {!preserveFolders && (
            <div className="mh-field">
              <label htmlFor="mh-collect-target-folder" className="mh-label">
                目标文件夹（可选）
              </label>
              <select
                id="mh-collect-target-folder"
                className="mh-select"
                disabled={pushing}
                value={targetFolderId}
                onChange={(e) => setTargetFolderId(e.target.value)}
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
      )}

      {job && (
        <div className="mh-card-subtle mh-stack" style={{ gap: 6 }} data-testid="page-collect-result">
          <div className="mh-row" style={{ gap: 5, fontWeight: 600 }}>
            <CheckCircle2 size={13} />
            <span>
              {job.status === "done"
                ? "推送导入完成"
                : job.status === "failed"
                  ? "导入失败"
                  : `已提交后台任务（${job.id}）`}
            </span>
          </div>
          <div className="mh-stats-grid mh-mono mh-nums">
            <span>新增 {job.report.created}</span>
            <span>补全 {job.report.updated}</span>
            <span>跳过 {job.report.skipped}</span>
            <span>墓碑拦截 {job.report.tombstoned}</span>
          </div>
        </div>
      )}

      <div className="mh-between">
        <span className="mh-muted">先在页面向下滚动加载所需条目</span>
        <button
          type="button"
          className="mh-btn mh-btn-primary"
          disabled={!isConfigured || pushing || !batch?.supported || batch.count === 0}
          onClick={() => void handlePush()}
        >
          <Download size={13} />
          {pushing ? "推送中…" : `推送 ${batch?.count ?? 0} 条到 MarkHub`}
        </button>
      </div>
    </div>
  );
}
