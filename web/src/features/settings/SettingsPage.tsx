import { useState, type ChangeEvent, type FormEvent } from "react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import {
  BookOpen,
  Check,
  CheckCircle2,
  Cloud,
  Copy,
  Download,
  Globe,
  HardDrive,
  KeyRound,
  Pause,
  Play,
  RefreshCw,
  Send,
  Settings,
  ShieldCheck,
  ShieldOff,
  Sparkles,
  Trash2,
  Upload,
  UserRound,
} from "lucide-react";
import { api, downloadAuthenticatedFile, extractErrorDetail } from "../../api/client";
import { MarkdownView } from "../../components/MarkdownView";
import { formatBytes, formatDateTime } from "../../lib/format";
import type {
  FullExportDTO,
  Me,
  RestoreReportDTO,
  SettingsDTO,
  ThemePref,
  TokenDTO,
} from "../../lib/types";

type SettingsTab = "security" | "proxy" | "webdav" | "ai" | "telegram" | "backup" | "preferences";

const PROXY_SCOPES = [
  { key: "github", label: "GitHub GraphQL" },
  { key: "raindrop", label: "Raindrop API" },
  { key: "youtube", label: "YouTube API" },
  { key: "forum", label: "论坛 API（Linux.DO / Reddit）" },
  { key: "thumbnail", label: "封面抓取" },
  { key: "webdav", label: "WebDAV 备份" },
  { key: "short_link", label: "短链解析（b23.tv）" },
  { key: "ai", label: "外部 AI API" },
  { key: "telegram", label: "Telegram Bot" },
] as const;

function TokenRow({ token, onRevoke }: { token: TokenDTO; onRevoke?: () => void }) {
  return (
    <div className="flex flex-wrap items-center justify-between gap-2 py-2.5 text-xs">
      <div className="flex min-w-0 flex-wrap items-center gap-2.5">
        <span
          className={
            token.revoked_at
              ? "break-all text-zinc-500 line-through dark:text-zinc-400"
              : "break-all font-medium text-zinc-900 dark:text-zinc-100"
          }
        >
          {token.name}
        </span>
        <code className="font-mono text-zinc-500 dark:text-zinc-400">{token.token_prefix}…</code>
        <span className="rounded bg-zinc-100 px-1.5 py-0.5 font-mono text-[11px] text-zinc-600 dark:bg-zinc-800 dark:text-zinc-300">
          {token.scope}
        </span>
        {token.last_used_at && (
          <span className="font-mono text-[10px] text-zinc-500 dark:text-zinc-400">
            最近使用：{formatDateTime(token.last_used_at)}
          </span>
        )}
      </div>
      {onRevoke && (
        <button
          type="button"
          onClick={onRevoke}
          className="inline-flex items-center gap-1 rounded-md px-2 py-1 text-zinc-500 transition hover:bg-zinc-100 hover:text-red-600 dark:hover:bg-zinc-800 dark:hover:text-red-400"
        >
          <Trash2 className="h-3.5 w-3.5" />
          吊销
        </button>
      )}
    </div>
  );
}

function SecuritySection({
  me,
  onPasswordChanged,
}: {
  me: Me;
  onPasswordChanged: () => void;
}) {
  const qc = useQueryClient();
  const [tokenName, setTokenName] = useState("");
  const [tokenScope, setTokenScope] = useState<"read_only" | "read_write">("read_write");
  const [mintedRaw, setMintedRaw] = useState<string | null>(null);
  const [copied, setCopied] = useState(false);

  const [totpSecret, setTotpSecret] = useState<string | null>(null);
  const [totpURL, setTotpURL] = useState<string | null>(null);
  const [totpCode, setTotpCode] = useState("");
  const [disablePass, setDisablePass] = useState("");
  const [disableCode, setDisableCode] = useState("");
  const [showDisableTOTP, setShowDisableTOTP] = useState(false);
  const [totpFeedback, setTotpFeedback] = useState("");

  const [newUsername, setNewUsername] = useState("");
  const [usernameCurPass, setUsernameCurPass] = useState("");
  const [usernameError, setUsernameError] = useState("");
  const [usernameSuccess, setUsernameSuccess] = useState("");

  const [curPass, setCurPass] = useState("");
  const [newPass, setNewPass] = useState("");
  const [confirmPass, setConfirmPass] = useState("");
  const [passError, setPassError] = useState("");

  const tokensQuery = useQuery({
    queryKey: ["tokens"],
    queryFn: async () => {
      const { data, error } = await api.GET("/api/v1/tokens");
      if (error || !data) throw error ?? new Error("加载 Token 失败");
      return data.tokens ?? [];
    },
  });
  const activeTokens = tokensQuery.data?.filter((token) => !token.revoked_at) ?? [];
  const revokedTokens = tokensQuery.data?.filter((token) => token.revoked_at) ?? [];

  const createToken = useMutation({
    mutationFn: async () => {
      const { data, error } = await api.POST("/api/v1/tokens", {
        body: { name: tokenName.trim(), scope: tokenScope },
      });
      if (error || !data) throw error ?? new Error("签发 Token 失败");
      return data;
    },
    onSuccess: (res) => {
      setTokenName("");
      setMintedRaw(res.raw_token);
      setCopied(false);
      void qc.invalidateQueries({ queryKey: ["tokens"] });
    },
  });

  const revokeToken = useMutation({
    mutationFn: async (id: string) => {
      const { error } = await api.DELETE("/api/v1/tokens/{id}", { params: { path: { id } } });
      if (error) throw error;
    },
    onSuccess: () => {
      void qc.invalidateQueries({ queryKey: ["tokens"] });
    },
  });

  const setupTOTP = useMutation({
    mutationFn: async () => {
      const { data, error } = await api.POST("/api/v1/auth/totp/setup");
      if (error || !data) throw error ?? new Error("生成 2FA 密钥失败");
      return data;
    },
    onSuccess: (data) => {
      setTotpSecret(data.secret);
      setTotpURL(data.otpauth_url);
      setTotpFeedback("请将密钥添加至验证器 App，并输入 6 位验证码确认开启。");
    },
    onError: (err) => setTotpFeedback(extractErrorDetail(err)),
  });

  const verifyTOTP = useMutation({
    mutationFn: async () => {
      const { error } = await api.POST("/api/v1/auth/totp/verify", {
        body: { code: totpCode.trim() },
      });
      if (error) throw error;
    },
    onSuccess: () => {
      setTotpSecret(null);
      setTotpURL(null);
      setTotpCode("");
      setTotpFeedback("TOTP 二步验证已开启。");
      void qc.invalidateQueries({ queryKey: ["me"] });
    },
    onError: () => setTotpFeedback("验证码无效，请重试。"),
  });

  const disableTOTP = useMutation({
    mutationFn: async () => {
      const { error } = await api.DELETE("/api/v1/auth/totp", {
        body: { current_password: disablePass, code: disableCode.trim() },
      });
      if (error) throw error;
    },
    onSuccess: () => {
      setShowDisableTOTP(false);
      setDisablePass("");
      setDisableCode("");
      setTotpFeedback("TOTP 二步验证已关闭。");
      void qc.invalidateQueries({ queryKey: ["me"] });
    },
    onError: (err) => setTotpFeedback(extractErrorDetail(err, "密码或验证码不正确")),
  });

  const changeUsername = useMutation({
    mutationFn: async (trimmedUsername: string) => {
      const { data, error } = await api.POST("/api/v1/auth/username", {
        body: { current_password: usernameCurPass, new_username: trimmedUsername },
      });
      if (error || !data) throw error ?? new Error("修改用户名失败");
      return data;
    },
    onSuccess: (updated) => {
      setNewUsername("");
      setUsernameCurPass("");
      setUsernameError("");
      setUsernameSuccess(`用户名已更新为 ${updated.actor}，下次登录请使用新用户名。`);
      qc.setQueryData(["me"], updated);
      void qc.invalidateQueries({ queryKey: ["me"] });
    },
    onError: (err) => {
      setUsernameSuccess("");
      const detail = extractErrorDetail(err, "修改用户名失败");
      setUsernameError(detail === "unauthorized" ? "当前密码不正确" : detail);
    },
  });

  const handleUsernameSubmit = (e: FormEvent) => {
    e.preventDefault();
    const trimmed = newUsername.trim();
    if (!trimmed) {
      setUsernameSuccess("");
      setUsernameError("请输入新用户名");
      return;
    }
    if (/\s/.test(trimmed)) {
      setUsernameSuccess("");
      setUsernameError("用户名不能包含空格或换行");
      return;
    }
    if (trimmed.length > 64) {
      setUsernameSuccess("");
      setUsernameError("用户名长度不能超过 64 个字符");
      return;
    }
    if (trimmed === me.actor) {
      setUsernameSuccess("");
      setUsernameError("新用户名与当前用户名相同");
      return;
    }
    if (!usernameCurPass) {
      setUsernameSuccess("");
      setUsernameError("请输入当前密码以确认修改");
      return;
    }
    setUsernameError("");
    setUsernameSuccess("");
    changeUsername.mutate(trimmed);
  };

  const changePassword = useMutation({
    mutationFn: async () => {
      const { error } = await api.POST("/api/v1/auth/password", {
        body: { current_password: curPass, new_password: newPass },
      });
      if (error) throw error;
    },
    onSuccess: () => {
      setCurPass("");
      setNewPass("");
      setConfirmPass("");
      setPassError("");
      onPasswordChanged();
    },
    onError: (err) => {
      const detail = extractErrorDetail(err, "修改密码失败");
      setPassError(detail === "unauthorized" ? "当前密码不正确" : detail);
    },
  });

  const handlePasswordSubmit = (e: FormEvent) => {
    e.preventDefault();
    if (newPass.length < 8) {
      setPassError("新密码至少需要 8 位字符");
      return;
    }
    if (newPass !== confirmPass) {
      setPassError("两次输入的新密码不一致");
      return;
    }
    setPassError("");
    changePassword.mutate();
  };

  const handleCopy = async () => {
    if (!mintedRaw) return;
    await navigator.clipboard.writeText(mintedRaw);
    setCopied(true);
    setTimeout(() => setCopied(false), 1800);
  };

  return (
    <div className="space-y-5">
      <section className="rounded-xl border border-zinc-200 bg-white p-5 dark:border-zinc-800 dark:bg-zinc-900">
        <div className="flex flex-wrap items-start justify-between gap-3 border-b border-zinc-100 pb-4 dark:border-zinc-800">
          <div className="flex items-start gap-2.5">
            <UserRound className="mt-0.5 h-4 w-4 shrink-0 text-zinc-500" />
            <div>
              <h2 className="text-sm font-medium">管理员账号</h2>
              <p className="mt-0.5 text-xs text-zinc-500 dark:text-zinc-400">
                环境变量 <code className="font-mono">MARKHUB_INIT_USER</code> /{" "}
                <code className="font-mono">MARKHUB_INIT_PASS</code>{" "}
                仅在首次空库启动时生效；后续请在此处或通过{" "}
                <code className="font-mono">markhub admin update-account</code> 修改。
              </p>
            </div>
          </div>
          <div className="inline-flex items-center gap-1.5 rounded-lg border border-zinc-200 bg-zinc-50 px-2.5 py-1 text-xs text-zinc-600 dark:border-zinc-800 dark:bg-zinc-950 dark:text-zinc-300">
            <span className="text-zinc-400 dark:text-zinc-500">当前用户名</span>
            <code
              data-testid="current-admin-username"
              className="font-mono font-medium text-zinc-900 dark:text-zinc-100"
            >
              {me.actor}
            </code>
          </div>
        </div>

        <div className="mt-4 grid gap-6 md:grid-cols-2">
          <form onSubmit={handleUsernameSubmit} className="space-y-3" noValidate>
            <h3 className="text-xs font-medium text-zinc-700 dark:text-zinc-300">修改用户名</h3>
            <div>
              <label htmlFor="admin-new-username" className="mb-1 block text-[11px] text-zinc-500">
                新用户名
              </label>
              <input
                id="admin-new-username"
                type="text"
                required
                maxLength={64}
                autoComplete="username"
                placeholder={me.actor}
                value={newUsername}
                onChange={(e) => setNewUsername(e.target.value)}
                className="w-full rounded-lg border border-zinc-200 bg-transparent px-3 py-1.5 text-xs outline-none focus:border-zinc-500 dark:border-zinc-800"
              />
            </div>
            <div>
              <label
                htmlFor="admin-username-password"
                className="mb-1 block text-[11px] text-zinc-500"
              >
                当前密码（修改用户名确认）
              </label>
              <input
                id="admin-username-password"
                type="password"
                required
                autoComplete="current-password"
                placeholder="输入当前密码以确认"
                value={usernameCurPass}
                onChange={(e) => setUsernameCurPass(e.target.value)}
                className="w-full rounded-lg border border-zinc-200 bg-transparent px-3 py-1.5 text-xs outline-none focus:border-zinc-500 dark:border-zinc-800"
              />
            </div>
            {usernameError && (
              <p role="alert" className="text-xs text-red-600 dark:text-red-400">
                {usernameError}
              </p>
            )}
            {usernameSuccess && (
              <p className="text-xs text-emerald-600 dark:text-emerald-400">{usernameSuccess}</p>
            )}
            <div>
              <button
                type="submit"
                disabled={changeUsername.isPending}
                className="rounded-lg bg-zinc-900 px-3.5 py-1.5 text-xs font-medium text-white transition hover:bg-zinc-800 disabled:opacity-50 dark:bg-zinc-100 dark:text-zinc-900"
              >
                {changeUsername.isPending ? "更新中…" : "更新用户名"}
              </button>
            </div>
          </form>

          <form
            onSubmit={handlePasswordSubmit}
            className="space-y-3 border-t border-zinc-100 pt-5 md:border-t-0 md:border-l md:pt-0 md:pl-6 dark:border-zinc-800"
          >
            <h3 className="text-xs font-medium text-zinc-700 dark:text-zinc-300">修改密码</h3>
            <div>
              <label
                htmlFor="admin-current-password"
                className="mb-1 block text-[11px] text-zinc-500"
              >
                当前密码
              </label>
              <input
                id="admin-current-password"
                type="password"
                required
                autoComplete="current-password"
                placeholder="当前密码"
                value={curPass}
                onChange={(e) => setCurPass(e.target.value)}
                className="w-full rounded-lg border border-zinc-200 bg-transparent px-3 py-1.5 text-xs outline-none focus:border-zinc-500 dark:border-zinc-800"
              />
            </div>
            <div>
              <label htmlFor="admin-new-password" className="mb-1 block text-[11px] text-zinc-500">
                新密码（至少 8 位）
              </label>
              <input
                id="admin-new-password"
                type="password"
                required
                minLength={8}
                autoComplete="new-password"
                placeholder="新密码（至少 8 位）"
                value={newPass}
                onChange={(e) => setNewPass(e.target.value)}
                className="w-full rounded-lg border border-zinc-200 bg-transparent px-3 py-1.5 text-xs outline-none focus:border-zinc-500 dark:border-zinc-800"
              />
            </div>
            <div>
              <label
                htmlFor="admin-confirm-password"
                className="mb-1 block text-[11px] text-zinc-500"
              >
                确认新密码
              </label>
              <input
                id="admin-confirm-password"
                type="password"
                required
                minLength={8}
                autoComplete="new-password"
                placeholder="确认新密码"
                value={confirmPass}
                onChange={(e) => setConfirmPass(e.target.value)}
                className="w-full rounded-lg border border-zinc-200 bg-transparent px-3 py-1.5 text-xs outline-none focus:border-zinc-500 dark:border-zinc-800"
              />
            </div>
            {passError && (
              <p role="alert" className="text-xs text-red-600 dark:text-red-400">
                {passError}
              </p>
            )}
            <div>
              <button
                type="submit"
                disabled={changePassword.isPending}
                className="rounded-lg bg-zinc-900 px-3.5 py-1.5 text-xs font-medium text-white transition hover:bg-zinc-800 disabled:opacity-50 dark:bg-zinc-100 dark:text-zinc-900"
              >
                {changePassword.isPending ? "更新中…" : "更新密码并重新登录"}
              </button>
            </div>
          </form>
        </div>
      </section>

      <section className="rounded-xl border border-zinc-200 bg-white p-5 dark:border-zinc-800 dark:bg-zinc-900">
        <div className="flex flex-wrap items-center justify-between gap-3">
          <div className="flex items-center gap-2.5">
            {me.totp_enabled ? (
              <ShieldCheck className="h-4 w-4 text-emerald-600 dark:text-emerald-400" />
            ) : (
              <ShieldOff className="h-4 w-4 text-zinc-500" />
            )}
            <div>
              <h2 className="text-sm font-medium">二步验证（TOTP 2FA）</h2>
              <p className="text-xs text-zinc-500 dark:text-zinc-400">
                {me.totp_enabled ? "已开启，登录需提供 6 位动态验证码。" : "未开启，建议在公网部署时启用。"}
              </p>
            </div>
          </div>
          {!me.totp_enabled && !totpSecret && (
            <button
              type="button"
              onClick={() => setupTOTP.mutate()}
              className="rounded-lg border border-zinc-200 px-3 py-1.5 text-xs font-medium transition hover:bg-zinc-50 dark:border-zinc-800 dark:hover:bg-zinc-800"
            >
              配置 2FA
            </button>
          )}
          {me.totp_enabled && (
            <button
              type="button"
              onClick={() => setShowDisableTOTP((v) => !v)}
              className="rounded-lg border border-zinc-200 px-3 py-1.5 text-xs text-zinc-600 transition hover:bg-zinc-50 dark:border-zinc-800 dark:text-zinc-300 dark:hover:bg-zinc-800"
            >
              {showDisableTOTP ? "取消关闭" : "关闭 2FA"}
            </button>
          )}
        </div>

        {totpSecret && (
          <div className="mt-4 space-y-3 rounded-lg border border-zinc-200 bg-zinc-50 p-4 dark:border-zinc-800 dark:bg-zinc-950">
            <div className="text-xs text-zinc-500">TOTP Secret（手动录入验证器）：</div>
            <code className="block break-all font-mono text-xs text-zinc-900 dark:text-zinc-100">
              {totpSecret}
            </code>
            {totpURL && (
              <div className="truncate font-mono text-[10px] text-zinc-400" title={totpURL}>
                {totpURL}
              </div>
            )}
            <div className="flex gap-2">
              <input
                type="text"
                inputMode="numeric"
                placeholder="输入 6 位验证码"
                value={totpCode}
                onChange={(e) => setTotpCode(e.target.value)}
                className="w-40 rounded-lg border border-zinc-200 bg-white px-3 py-1.5 font-mono text-xs outline-none dark:border-zinc-800 dark:bg-zinc-900"
              />
              <button
                type="button"
                disabled={verifyTOTP.isPending}
                onClick={() => verifyTOTP.mutate()}
                className="rounded-lg bg-zinc-900 px-3 py-1.5 text-xs font-medium text-white dark:bg-zinc-100 dark:text-zinc-900"
              >
                验证并开启
              </button>
            </div>
          </div>
        )}

        {showDisableTOTP && me.totp_enabled && (
          <form
            onSubmit={(e) => {
              e.preventDefault();
              disableTOTP.mutate();
            }}
            className="mt-4 flex flex-wrap gap-2 rounded-lg border border-zinc-200 bg-zinc-50 p-3.5 dark:border-zinc-800 dark:bg-zinc-950"
          >
            <input
              type="password"
              required
              placeholder="当前密码"
              value={disablePass}
              onChange={(e) => setDisablePass(e.target.value)}
              className="rounded-lg border border-zinc-200 bg-white px-3 py-1.5 text-xs outline-none dark:border-zinc-800 dark:bg-zinc-900"
            />
            <input
              type="text"
              inputMode="numeric"
              required
              placeholder="6 位验证码"
              value={disableCode}
              onChange={(e) => setDisableCode(e.target.value)}
              className="w-36 rounded-lg border border-zinc-200 bg-white px-3 py-1.5 font-mono text-xs outline-none dark:border-zinc-800 dark:bg-zinc-900"
            />
            <button
              type="submit"
              disabled={disableTOTP.isPending}
              className="rounded-lg bg-red-600 px-3 py-1.5 text-xs font-medium text-white hover:bg-red-700"
            >
              确认关闭 2FA
            </button>
          </form>
        )}

        {totpFeedback && <p className="mt-3 text-xs text-zinc-500">{totpFeedback}</p>}
      </section>

      <section className="rounded-xl border border-zinc-200 bg-white p-5 dark:border-zinc-800 dark:bg-zinc-900">
        <div className="mb-4 flex items-center gap-2">
          <KeyRound className="h-4 w-4 text-zinc-500" />
          <h2 className="text-sm font-medium">API Token（供外部 Agent / CLI / MCP / 扩展使用）</h2>
        </div>

        <form
          onSubmit={(e) => {
            e.preventDefault();
            if (tokenName.trim()) createToken.mutate();
          }}
          className="mb-4 flex flex-wrap gap-2"
        >
          <input
            type="text"
            placeholder="名称（如 claude-code、zen-ext）"
            value={tokenName}
            onChange={(e) => setTokenName(e.target.value)}
            className="min-w-52 flex-1 rounded-lg border border-zinc-200 bg-transparent px-3 py-1.5 text-xs outline-none focus:border-zinc-500 dark:border-zinc-800"
          />
          <select
            value={tokenScope}
            onChange={(e) => setTokenScope(e.target.value as "read_only" | "read_write")}
            className="rounded-lg border border-zinc-200 bg-white px-3 py-1.5 text-xs outline-none dark:border-zinc-800 dark:bg-zinc-950"
          >
            <option value="read_write">读写（read_write）</option>
            <option value="read_only">只读（read_only）</option>
          </select>
          <button
            type="submit"
            disabled={!tokenName.trim() || createToken.isPending}
            className="rounded-lg bg-zinc-900 px-3.5 py-1.5 text-xs font-medium text-white transition hover:bg-zinc-800 disabled:opacity-50 dark:bg-zinc-100 dark:text-zinc-900"
          >
            签发 Token
          </button>
        </form>

        {mintedRaw && (
          <div className="mb-4 flex items-center justify-between gap-3 rounded-lg border border-amber-300/70 bg-amber-50/70 px-3.5 py-2.5 text-xs dark:border-amber-800/60 dark:bg-amber-950/30">
            <div className="min-w-0">
              <p className="mb-0.5 font-medium text-amber-900 dark:text-amber-200">
                仅展示一次，请立即保存：
              </p>
              <code className="block truncate font-mono text-zinc-900 dark:text-zinc-100">
                {mintedRaw}
              </code>
            </div>
            <button
              type="button"
              onClick={() => void handleCopy()}
              className="inline-flex shrink-0 items-center gap-1 rounded-md border border-amber-300 bg-white px-2.5 py-1 text-xs font-medium text-zinc-800 dark:border-amber-800 dark:bg-zinc-900 dark:text-zinc-200"
            >
              {copied ? <Check className="h-3.5 w-3.5" /> : <Copy className="h-3.5 w-3.5" />}
              {copied ? "已复制" : "复制"}
            </button>
          </div>
        )}

        <div className="divide-y divide-zinc-100 border-t border-zinc-100 dark:divide-zinc-800 dark:border-zinc-800">
          {activeTokens.map((token) => (
            <TokenRow key={token.id} token={token} onRevoke={() => revokeToken.mutate(token.id)} />
          ))}
          {tokensQuery.isSuccess && activeTokens.length === 0 && (
            <p className="py-4 text-center text-xs text-zinc-500 dark:text-zinc-400">暂无有效 API Token</p>
          )}
          {revokedTokens.length > 0 && (
            <details>
              <summary className="cursor-pointer py-2.5 text-xs font-medium text-zinc-600 hover:text-zinc-900 dark:text-zinc-400 dark:hover:text-zinc-100">
                已吊销 ({revokedTokens.length})
              </summary>
              <div className="divide-y divide-zinc-100 dark:divide-zinc-800">
                {revokedTokens.map((token) => (
                  <TokenRow key={token.id} token={token} />
                ))}
              </div>
            </details>
          )}
        </div>
      </section>
    </div>
  );
}

function ProxySection({ settings }: { settings: SettingsDTO }) {
  const qc = useQueryClient();
  const [defaultURL, setDefaultURL] = useState(settings.proxy.default_url ?? "");
  const [noProxy, setNoProxy] = useState((settings.proxy.no_proxy ?? []).join(", "));
  const [scopes, setScopes] = useState<Record<string, string>>(settings.proxy.scopes ?? {});
  const [saved, setSaved] = useState(false);
  const [errorMsg, setErrorMsg] = useState("");

  const saveMutation = useMutation({
    mutationFn: async () => {
      const cleanedScopes: Record<string, string> = {};
      for (const [k, v] of Object.entries(scopes)) {
        if (v.trim()) cleanedScopes[k] = v.trim();
      }
      const noProxyList = noProxy
        .split(/[\n,]/)
        .map((s) => s.trim())
        .filter(Boolean);
      const { data, error } = await api.PUT("/api/v1/settings", {
        body: {
          proxy: {
            default_url: defaultURL.trim(),
            no_proxy: noProxyList,
            scopes: cleanedScopes,
          },
        },
      });
      if (error || !data) throw error ?? new Error("保存代理配置失败");
      return data;
    },
    onSuccess: (updated) => {
      qc.setQueryData(["settings"], updated);
      setErrorMsg("");
      setSaved(true);
      setTimeout(() => setSaved(false), 2000);
    },
    onError: (err) => setErrorMsg(extractErrorDetail(err)),
  });

  return (
    <form
      onSubmit={(e) => {
        e.preventDefault();
        saveMutation.mutate();
      }}
      className="space-y-4 rounded-xl border border-zinc-200 bg-white p-5 dark:border-zinc-800 dark:bg-zinc-900"
    >
      <div>
        <h2 className="text-sm font-medium">统一与分项出站代理</h2>
        <p className="mt-0.5 text-xs text-zinc-500 dark:text-zinc-400">
          支持 HTTP / HTTPS / SOCKS5 / SOCKS5H（例如 <code className="font-mono">socks5h://127.0.0.1:7890</code>）或填{" "}
          <code className="font-mono">direct</code> 强制直连；内置私网防 SSRF 拦截。
        </p>
      </div>

      <div>
        <label htmlFor="proxy-default" className="mb-1 block text-xs font-medium text-zinc-600 dark:text-zinc-400">
          默认出站代理 URL
        </label>
        <input
          id="proxy-default"
          type="text"
          value={defaultURL}
          onChange={(e) => setDefaultURL(e.target.value)}
          placeholder="留空直连，如 http://127.0.0.1:7890"
          className="w-full rounded-lg border border-zinc-200 bg-transparent px-3 py-1.5 font-mono text-xs outline-none focus:border-zinc-500 dark:border-zinc-800"
        />
      </div>

      <div>
        <label htmlFor="proxy-noproxy" className="mb-1 block text-xs font-medium text-zinc-600 dark:text-zinc-400">
          直连白名单（no_proxy，逗号分隔）
        </label>
        <input
          id="proxy-noproxy"
          type="text"
          value={noProxy}
          onChange={(e) => setNoProxy(e.target.value)}
          placeholder="dav.example.com, bilibili.com"
          className="w-full rounded-lg border border-zinc-200 bg-transparent px-3 py-1.5 font-mono text-xs outline-none focus:border-zinc-500 dark:border-zinc-800"
        />
      </div>

      <div>
        <div className="mb-2 text-xs font-medium text-zinc-600 dark:text-zinc-400">分项覆盖（留空则继承默认）</div>
        <div className="grid grid-cols-1 gap-2.5 sm:grid-cols-2">
          {PROXY_SCOPES.map(({ key, label }) => (
            <div key={key}>
              <label className="mb-1 block text-[11px] text-zinc-500">{label}</label>
              <input
                type="text"
                value={scopes[key] ?? ""}
                onChange={(e) => setScopes((prev) => ({ ...prev, [key]: e.target.value }))}
                placeholder="继承默认"
                className="w-full rounded-lg border border-zinc-200 bg-transparent px-2.5 py-1.5 font-mono text-xs outline-none focus:border-zinc-500 dark:border-zinc-800"
              />
            </div>
          ))}
        </div>
      </div>

      {errorMsg && <p role="alert" className="text-xs text-red-600 dark:text-red-400">{errorMsg}</p>}
      <div className="flex items-center justify-end gap-3">
        {saved && <span className="text-xs text-emerald-600 dark:text-emerald-400">代理设置已保存</span>}
        <button
          type="submit"
          disabled={saveMutation.isPending}
          className="rounded-lg bg-zinc-900 px-4 py-1.5 text-xs font-medium text-white disabled:opacity-50 dark:bg-zinc-100 dark:text-zinc-900"
        >
          {saveMutation.isPending ? "保存中…" : "保存代理设置"}
        </button>
      </div>
    </form>
  );
}

function WebDAVSection({ settings }: { settings: SettingsDTO }) {
  const qc = useQueryClient();
  const [enabled, setEnabled] = useState(settings.webdav.enabled);
  const [url, setUrl] = useState(settings.webdav.url);
  const [username, setUsername] = useState(settings.webdav.username);
  const [password, setPassword] = useState("");
  const [clearPassword, setClearPassword] = useState(false);
  const [remotePath, setRemotePath] = useState(settings.webdav.remote_path || "/markhub-backups");
  const [cron, setCron] = useState(settings.webdav.cron || "0 4 * * *");
  const [retentionCount, setRetentionCount] = useState(settings.webdav.retention_count || 30);
  const [savedMsg, setSavedMsg] = useState("");
  const [errorMsg, setErrorMsg] = useState("");

  const historyQuery = useQuery({
    queryKey: ["webdav-history"],
    queryFn: async () => {
      const { data, error } = await api.GET("/api/v1/backups/webdav/history", {
        params: { query: { limit: 20 } },
      });
      if (error || !data) throw error ?? new Error("加载备份历史失败");
      return data;
    },
    refetchInterval: (query) => {
      const runs = query.state.data?.runs ?? [];
      return runs.some((r) => r.status === "queued" || r.status === "running") ? 2000 : false;
    },
  });

  const saveMutation = useMutation({
    mutationFn: async () => {
      const { data, error } = await api.PUT("/api/v1/settings", {
        body: {
          webdav: {
            enabled,
            url: url.trim(),
            username: username.trim(),
            ...(password ? { password } : {}),
            clear_password: clearPassword,
            remote_path: remotePath.trim(),
            cron: cron.trim(),
            retention_count: Number(retentionCount) || 30,
          },
        },
      });
      if (error || !data) throw error ?? new Error("保存 WebDAV 设置失败");
      return data;
    },
    onSuccess: (updated) => {
      qc.setQueryData(["settings"], updated);
      setPassword("");
      setClearPassword(false);
      setErrorMsg("");
      setSavedMsg("WebDAV 备份配置已保存");
      setTimeout(() => setSavedMsg(""), 2500);
      void qc.invalidateQueries({ queryKey: ["webdav-history"] });
    },
    onError: (err) => setErrorMsg(extractErrorDetail(err)),
  });

  const runNowMutation = useMutation({
    mutationFn: async () => {
      const { data, error } = await api.POST("/api/v1/backups/webdav/run");
      if (error || !data) throw error ?? new Error("触发手动备份失败");
      return data;
    },
    onSuccess: () => {
      setErrorMsg("");
      setSavedMsg("已触发手动备份任务，正在打包上传…");
      void qc.invalidateQueries({ queryKey: ["webdav-history"] });
    },
    onError: (err) => setErrorMsg(extractErrorDetail(err)),
  });

  const runs = historyQuery.data?.runs ?? [];

  return (
    <div className="space-y-5">
      <form
        onSubmit={(e) => {
          e.preventDefault();
          saveMutation.mutate();
        }}
        className="space-y-4 rounded-xl border border-zinc-200 bg-white p-5 dark:border-zinc-800 dark:bg-zinc-900"
      >
        <div className="flex flex-wrap items-center justify-between gap-2">
          <div>
            <h2 className="text-sm font-medium">WebDAV 自动备份</h2>
            <p className="mt-0.5 text-xs text-zinc-500 dark:text-zinc-400">
              定时打包 SQLite 热备（VACUUM INTO）+ 全量 JSON 导出为轻量 <code className="font-mono">.tar.gz</code>（不含缩略图），自动按保留份数清理旧包。
            </p>
          </div>
          <label className="inline-flex items-center gap-2 text-xs font-medium text-zinc-700 dark:text-zinc-300">
            <input
              type="checkbox"
              checked={enabled}
              onChange={(e) => setEnabled(e.target.checked)}
            />
            启用定时备份
          </label>
        </div>

        <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
          <div className="sm:col-span-2">
            <label htmlFor="webdav-url" className="mb-1 block text-xs font-medium text-zinc-600 dark:text-zinc-400">
              WebDAV 服务地址
            </label>
            <input
              id="webdav-url"
              type="url"
              value={url}
              onChange={(e) => setUrl(e.target.value)}
              placeholder="https://dav.example.com/dav/"
              className="w-full rounded-lg border border-zinc-200 bg-transparent px-3 py-1.5 font-mono text-xs outline-none focus:border-zinc-500 dark:border-zinc-800"
            />
          </div>

          <div>
            <label htmlFor="webdav-user" className="mb-1 block text-xs font-medium text-zinc-600 dark:text-zinc-400">
              账号
            </label>
            <input
              id="webdav-user"
              type="text"
              value={username}
              onChange={(e) => setUsername(e.target.value)}
              placeholder="WebDAV 账号 / 邮箱"
              className="w-full rounded-lg border border-zinc-200 bg-transparent px-3 py-1.5 text-xs outline-none focus:border-zinc-500 dark:border-zinc-800"
            />
          </div>

          <div>
            <div className="mb-1 flex items-center justify-between">
              <label htmlFor="webdav-pass" className="text-xs font-medium text-zinc-600 dark:text-zinc-400">
                密码 / 应用专用密码（AES-256-GCM 加密存库）
              </label>
              {settings.webdav.password_set && (
                <span className="text-[10px] text-emerald-600 dark:text-emerald-400">已配置密码</span>
              )}
            </div>
            <input
              id="webdav-pass"
              type="password"
              value={password}
              onChange={(e) => setPassword(e.target.value)}
              placeholder={settings.webdav.password_set ? "留空保持现有密码不变" : "填入密码或应用专用密码"}
              className="w-full rounded-lg border border-zinc-200 bg-transparent px-3 py-1.5 font-mono text-xs outline-none focus:border-zinc-500 dark:border-zinc-800"
            />
            {settings.webdav.password_set && (
              <label className="mt-1 inline-flex items-center gap-1.5 text-[11px] text-zinc-400">
                <input
                  type="checkbox"
                  checked={clearPassword}
                  onChange={(e) => setClearPassword(e.target.checked)}
                />
                清除已存密码
              </label>
            )}
          </div>

          <div>
            <label htmlFor="webdav-path" className="mb-1 block text-xs font-medium text-zinc-600 dark:text-zinc-400">
              远端目录路径
            </label>
            <input
              id="webdav-path"
              type="text"
              value={remotePath}
              onChange={(e) => setRemotePath(e.target.value)}
              placeholder="/markhub-backups"
              className="w-full rounded-lg border border-zinc-200 bg-transparent px-3 py-1.5 font-mono text-xs outline-none focus:border-zinc-500 dark:border-zinc-800"
            />
          </div>

          <div className="grid grid-cols-2 gap-2">
            <div>
              <label htmlFor="webdav-cron" className="mb-1 block text-xs font-medium text-zinc-600 dark:text-zinc-400">
                Cron 周期
              </label>
              <input
                id="webdav-cron"
                type="text"
                value={cron}
                onChange={(e) => setCron(e.target.value)}
                placeholder="0 4 * * *"
                className="w-full rounded-lg border border-zinc-200 bg-transparent px-2.5 py-1.5 font-mono text-xs outline-none focus:border-zinc-500 dark:border-zinc-800"
              />
            </div>
            <div>
              <label htmlFor="webdav-keep" className="mb-1 block text-xs font-medium text-zinc-600 dark:text-zinc-400">
                保留份数
              </label>
              <input
                id="webdav-keep"
                type="number"
                min={1}
                max={365}
                value={retentionCount}
                onChange={(e) => setRetentionCount(Number(e.target.value))}
                className="w-full rounded-lg border border-zinc-200 bg-transparent px-2.5 py-1.5 font-mono text-xs tabular-nums outline-none focus:border-zinc-500 dark:border-zinc-800"
              />
            </div>
          </div>
        </div>

        {(settings.webdav.next_run_at || historyQuery.data?.next_run_at) && (
          <p className="font-mono text-[11px] text-zinc-400">
            下次定时执行：{formatDateTime(historyQuery.data?.next_run_at || settings.webdav.next_run_at)}
          </p>
        )}

        {errorMsg && <p role="alert" className="text-xs text-red-600 dark:text-red-400">{errorMsg}</p>}
        {savedMsg && <p className="text-xs text-emerald-600 dark:text-emerald-400">{savedMsg}</p>}

        <div className="flex flex-wrap items-center justify-between gap-2 pt-1">
          <button
            type="button"
            disabled={runNowMutation.isPending}
            onClick={() => runNowMutation.mutate()}
            className="inline-flex items-center gap-1.5 rounded-lg border border-zinc-200 px-3 py-1.5 text-xs font-medium text-zinc-700 transition hover:bg-zinc-50 disabled:opacity-50 dark:border-zinc-800 dark:text-zinc-200 dark:hover:bg-zinc-800"
          >
            <Play className="h-3.5 w-3.5" />
            {runNowMutation.isPending ? "触发中…" : "立即手动备份"}
          </button>

          <button
            type="submit"
            disabled={saveMutation.isPending}
            className="rounded-lg bg-zinc-900 px-4 py-1.5 text-xs font-medium text-white disabled:opacity-50 dark:bg-zinc-100 dark:text-zinc-900"
          >
            {saveMutation.isPending ? "保存中…" : "保存 WebDAV 设置"}
          </button>
        </div>
      </form>

      <section className="rounded-xl border border-zinc-200 bg-white dark:border-zinc-800 dark:bg-zinc-900">
        <div className="border-b border-zinc-100 px-5 py-3 dark:border-zinc-800">
          <h3 className="text-xs font-semibold text-zinc-700 dark:text-zinc-300">
            WebDAV 备份执行历史（<span className="font-mono tabular-nums">{runs.length}</span>）
          </h3>
        </div>
        {runs.length === 0 ? (
          <p className="px-5 py-8 text-center text-xs text-zinc-400">暂无备份记录</p>
        ) : (
          <div className="divide-y divide-zinc-100 dark:divide-zinc-800">
            {runs.map((run) => (
              <div key={run.id} className="flex flex-wrap items-center justify-between gap-3 px-5 py-3 text-xs">
                <div className="min-w-0 space-y-0.5">
                  <div className="flex flex-wrap items-center gap-2">
                    <span
                      className={`rounded border px-1.5 py-0 font-mono text-[10px] ${
                        run.status === "done"
                          ? "border-emerald-300 bg-emerald-50 text-emerald-700 dark:border-emerald-800 dark:bg-emerald-950/50 dark:text-emerald-300"
                          : run.status === "failed"
                            ? "border-red-300 bg-red-50 text-red-700 dark:border-red-900 dark:bg-red-950/50 dark:text-red-300"
                            : "border-amber-300 bg-amber-50 text-amber-800 dark:border-amber-800 dark:bg-amber-950/50 dark:text-amber-200"
                      }`}
                    >
                      {run.status}
                    </span>
                    <span className="text-zinc-500">
                      {run.trigger === "manual" ? "手动" : "定时"}
                    </span>
                    <code className="truncate font-mono text-[11px] text-zinc-800 dark:text-zinc-200">
                      {run.result.filename || run.id}
                    </code>
                  </div>
                  {run.last_error ? (
                    <p className="text-[11px] text-red-600 dark:text-red-400">{run.last_error}</p>
                  ) : (
                    <p className="font-mono text-[10px] tabular-nums text-zinc-400">
                      {formatBytes(run.result.size_bytes)} · {run.result.item_count ?? 0} 条目 ·{" "}
                      {run.result.snapshot_count ?? 0} 快照
                      {run.result.pruned_files && run.result.pruned_files.length > 0
                        ? ` · 已清理 ${run.result.pruned_files.length} 个旧包`
                        : ""}
                    </p>
                  )}
                </div>
                <span className="shrink-0 font-mono text-[11px] tabular-nums text-zinc-400">
                  {formatDateTime(run.created_at)}
                </span>
              </div>
            ))}
          </div>
        )}
      </section>
    </div>
  );
}

function AISection({ settings }: { settings: SettingsDTO }) {
  const qc = useQueryClient();
  const ai = settings.ai;
  const [enabled, setEnabled] = useState(ai.enabled);
  const [recommendEnabled, setRecommendEnabled] = useState(ai.recommend_enabled);
  const [enrichEnabled, setEnrichEnabled] = useState(ai.enrich_enabled);
  const [promptVersion, setPromptVersion] = useState(ai.prompt_version || "v1");

  const [primaryBaseURL, setPrimaryBaseURL] = useState(ai.primary.base_url);
  const [primaryModel, setPrimaryModel] = useState(ai.primary.model);
  const [primaryAPIKey, setPrimaryAPIKey] = useState("");
  const [clearPrimaryKey, setClearPrimaryKey] = useState(false);

  const [fallbackBaseURL, setFallbackBaseURL] = useState(ai.fallback.base_url);
  const [fallbackModel, setFallbackModel] = useState(ai.fallback.model);
  const [fallbackAPIKey, setFallbackAPIKey] = useState("");
  const [clearFallbackKey, setClearFallbackKey] = useState(false);

  const [savedMsg, setSavedMsg] = useState("");
  const [errorMsg, setErrorMsg] = useState("");
  const [testNotice, setTestNotice] = useState<{ ok: boolean; text: string } | null>(null);
  const [backfillNotice, setBackfillNotice] = useState("");

  const statusQuery = useQuery({
    queryKey: ["ai-status"],
    queryFn: async () => {
      const { data, error } = await api.GET("/api/v1/ai/status");
      if (error || !data) throw error ?? new Error("加载 AI 状态失败");
      return data;
    },
    refetchInterval: (query) => {
      const st = query.state.data;
      return st && (st.queued_jobs > 0 || st.running_jobs > 0) ? 2500 : false;
    },
  });

  const saveMutation = useMutation({
    mutationFn: async () => {
      const { data, error } = await api.PUT("/api/v1/settings", {
        body: {
          ai: {
            enabled,
            recommend_enabled: recommendEnabled,
            enrich_enabled: enrichEnabled,
            prompt_version: promptVersion.trim() || "v1",
            primary: {
              base_url: primaryBaseURL.trim(),
              model: primaryModel.trim(),
              ...(primaryAPIKey.trim() ? { api_key: primaryAPIKey.trim() } : {}),
              clear_api_key: clearPrimaryKey,
            },
            fallback: {
              base_url: fallbackBaseURL.trim(),
              model: fallbackModel.trim(),
              ...(fallbackAPIKey.trim() ? { api_key: fallbackAPIKey.trim() } : {}),
              clear_api_key: clearFallbackKey,
            },
          },
        },
      });
      if (error || !data) throw error ?? new Error("保存 AI 配置失败");
      return data;
    },
    onSuccess: (updated) => {
      qc.setQueryData(["settings"], updated);
      setPrimaryAPIKey("");
      setClearPrimaryKey(false);
      setFallbackAPIKey("");
      setClearFallbackKey(false);
      setErrorMsg("");
      setSavedMsg("AI 配置已加密保存");
      setTimeout(() => setSavedMsg(""), 2500);
      void qc.invalidateQueries({ queryKey: ["ai-status"] });
    },
    onError: (err) => setErrorMsg(extractErrorDetail(err)),
  });

  const testMutation = useMutation({
    mutationFn: async (slot: "primary" | "fallback" | "auto") => {
      const { data, error } = await api.POST("/api/v1/ai/test", {
        body: {
          slot,
          primary: {
            base_url: primaryBaseURL.trim(),
            model: primaryModel.trim(),
            ...(primaryAPIKey.trim() ? { api_key: primaryAPIKey.trim() } : {}),
            clear_api_key: clearPrimaryKey,
          },
          fallback: {
            base_url: fallbackBaseURL.trim(),
            model: fallbackModel.trim(),
            ...(fallbackAPIKey.trim() ? { api_key: fallbackAPIKey.trim() } : {}),
            clear_api_key: clearFallbackKey,
          },
        },
      });
      if (error || !data) throw error ?? new Error("测试连通失败");
      return data;
    },
    onSuccess: (res) => {
      if (res.ok) {
        setTestNotice({
          ok: true,
          text: `连通正常 · ${res.provider_used || res.slot} (${res.model_used || "—"}) · ${res.latency_ms} ms`,
        });
      } else {
        setTestNotice({
          ok: false,
          text: `连通失败（${res.slot}）：${res.error || "上游不可用"}`,
        });
      }
    },
    onError: (err) => setTestNotice({ ok: false, text: extractErrorDetail(err) }),
  });

  const pauseMutation = useMutation({
    mutationFn: async (paused: boolean) => {
      const { data, error } = await api.POST("/api/v1/ai/enrichment/pause", {
        body: { paused },
      });
      if (error || !data) throw error ?? new Error("切换暂停状态失败");
      return data;
    },
    onSuccess: (res, paused) => {
      setErrorMsg("");
      qc.setQueryData(["ai-status"], res.status);
      void qc.invalidateQueries({ queryKey: ["settings"] });
      if (paused) {
        setBackfillNotice("已暂停后台中文摘要富化；可随时点击继续以从断点续跑。");
      } else if (res.backfill) {
        setBackfillNotice(
          `已继续后台富化：新入队 ${res.backfill.queued} 条（已缓存 ${res.backfill.skipped_cached}，隐私跳过 ${res.backfill.skipped_private}）。`,
        );
      } else {
        setBackfillNotice("已继续后台中文摘要富化。");
      }
    },
    onError: (err) => setErrorMsg(extractErrorDetail(err)),
  });

  const backfillMutation = useMutation({
    mutationFn: async () => {
      const { data, error } = await api.POST("/api/v1/ai/enrichment/backfill");
      if (error || !data) throw error ?? new Error("入队存量补全失败");
      return data;
    },
    onSuccess: (res) => {
      setErrorMsg("");
      setBackfillNotice(
        `扫描 ${res.scanned} 条活跃条目：新入队 ${res.queued} 条，缓存命中 ${res.skipped_cached} 条，隐私跳过 ${res.skipped_private} 条，无需摘要 ${res.skipped_ineligible} 条。`,
      );
      void qc.invalidateQueries({ queryKey: ["ai-status"] });
    },
    onError: (err) => setErrorMsg(extractErrorDetail(err)),
  });

  const status = statusQuery.data;

  return (
    <div className="space-y-5">
      <form
        onSubmit={(e) => {
          e.preventDefault();
          saveMutation.mutate();
        }}
        className="space-y-4 rounded-xl border border-zinc-200 bg-white p-5 dark:border-zinc-800 dark:bg-zinc-900"
      >
        <div className="flex flex-wrap items-center justify-between gap-2">
          <div>
            <h2 className="text-sm font-medium">内置轻量外部 AI（主 API + 1 个备用回退）</h2>
            <p className="mt-0.5 text-xs text-zinc-500 dark:text-zinc-400">
              仅调用外部 OpenAI 兼容接口（零本地模型），严格限定「保存时推荐文件夹与已有正式标签」及「后台中文用途摘要」；隐私文件夹条目绝不外发。
            </p>
          </div>
          <label className="inline-flex items-center gap-2 text-xs font-medium text-zinc-700 dark:text-zinc-300">
            <input
              type="checkbox"
              checked={enabled}
              onChange={(e) => setEnabled(e.target.checked)}
            />
            启用内置 AI
          </label>
        </div>

        <div className="flex flex-wrap items-center gap-4 rounded-lg border border-zinc-200/80 bg-zinc-50/70 px-3.5 py-2.5 text-xs dark:border-zinc-800 dark:bg-zinc-950/60">
          <label className="inline-flex items-center gap-2 text-zinc-700 dark:text-zinc-300">
            <input
              type="checkbox"
              checked={recommendEnabled}
              onChange={(e) => setRecommendEnabled(e.target.checked)}
            />
            保存弹窗实时推荐（文件夹 + 正式标签）
          </label>
          <label className="inline-flex items-center gap-2 text-zinc-700 dark:text-zinc-300">
            <input
              type="checkbox"
              checked={enrichEnabled}
              onChange={(e) => setEnrichEnabled(e.target.checked)}
            />
            后台异步中文用途摘要（GitHub / 外文页）
          </label>
          <div className="ml-auto flex items-center gap-1.5">
            <label htmlFor="ai-prompt-version" className="text-[11px] text-zinc-500">
              缓存版本
            </label>
            <input
              id="ai-prompt-version"
              type="text"
              maxLength={32}
              value={promptVersion}
              onChange={(e) => setPromptVersion(e.target.value)}
              className="w-16 rounded-md border border-zinc-200 bg-white px-2 py-0.5 font-mono text-[11px] outline-none focus:border-zinc-500 dark:border-zinc-800 dark:bg-zinc-900"
            />
          </div>
        </div>

        <div className="space-y-3 rounded-lg border border-zinc-200 p-4 dark:border-zinc-800">
          <div className="text-xs font-medium text-zinc-800 dark:text-zinc-200">
            主 API（Primary · OpenAI 兼容）
          </div>
          <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
            <div className="sm:col-span-2">
              <label htmlFor="ai-primary-url" className="mb-1 block text-xs text-zinc-500">
                Base URL
              </label>
              <input
                id="ai-primary-url"
                type="url"
                value={primaryBaseURL}
                onChange={(e) => setPrimaryBaseURL(e.target.value)}
                placeholder="https://api.openai.com/v1 或 https://api.deepseek.com/v1"
                className="w-full rounded-lg border border-zinc-200 bg-transparent px-3 py-1.5 font-mono text-xs outline-none focus:border-zinc-500 dark:border-zinc-800"
              />
            </div>
            <div>
              <label htmlFor="ai-primary-model" className="mb-1 block text-xs text-zinc-500">
                模型名称（Model）
              </label>
              <input
                id="ai-primary-model"
                type="text"
                value={primaryModel}
                onChange={(e) => setPrimaryModel(e.target.value)}
                placeholder="gpt-4o-mini / deepseek-chat"
                className="w-full rounded-lg border border-zinc-200 bg-transparent px-3 py-1.5 font-mono text-xs outline-none focus:border-zinc-500 dark:border-zinc-800"
              />
            </div>
            <div>
              <div className="mb-1 flex items-center justify-between">
                <label htmlFor="ai-primary-key" className="text-xs text-zinc-500">
                  API Key（AES-256-GCM 加密）
                </label>
                {ai.primary.api_key_set && (
                  <span className="text-[10px] text-emerald-600 dark:text-emerald-400">已配置密钥</span>
                )}
              </div>
              <input
                id="ai-primary-key"
                type="password"
                value={primaryAPIKey}
                onChange={(e) => setPrimaryAPIKey(e.target.value)}
                placeholder={ai.primary.api_key_set ? "留空保持现有密钥不变" : "sk-..."}
                className="w-full rounded-lg border border-zinc-200 bg-transparent px-3 py-1.5 font-mono text-xs outline-none focus:border-zinc-500 dark:border-zinc-800"
              />
              {ai.primary.api_key_set && (
                <label className="mt-1 inline-flex items-center gap-1.5 text-[11px] text-zinc-400">
                  <input
                    type="checkbox"
                    checked={clearPrimaryKey}
                    onChange={(e) => setClearPrimaryKey(e.target.checked)}
                  />
                  清除已存主密钥
                </label>
              )}
            </div>
          </div>
        </div>

        <div className="space-y-3 rounded-lg border border-zinc-200 p-4 dark:border-zinc-800">
          <div>
            <div className="text-xs font-medium text-zinc-800 dark:text-zinc-200">
              备用回退 API（Fallback · 可选）
            </div>
            <p className="mt-0.5 text-[11px] text-zinc-400">
              主 API 遇 429 限流、超时或报错时自动回退至备用接口；留空则仅使用主 API。
            </p>
          </div>
          <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
            <div className="sm:col-span-2">
              <label htmlFor="ai-fallback-url" className="mb-1 block text-xs text-zinc-500">
                Base URL
              </label>
              <input
                id="ai-fallback-url"
                type="url"
                value={fallbackBaseURL}
                onChange={(e) => setFallbackBaseURL(e.target.value)}
                placeholder="https://openrouter.ai/api/v1"
                className="w-full rounded-lg border border-zinc-200 bg-transparent px-3 py-1.5 font-mono text-xs outline-none focus:border-zinc-500 dark:border-zinc-800"
              />
            </div>
            <div>
              <label htmlFor="ai-fallback-model" className="mb-1 block text-xs text-zinc-500">
                模型名称（Model）
              </label>
              <input
                id="ai-fallback-model"
                type="text"
                value={fallbackModel}
                onChange={(e) => setFallbackModel(e.target.value)}
                placeholder="google/gemini-2.5-flash"
                className="w-full rounded-lg border border-zinc-200 bg-transparent px-3 py-1.5 font-mono text-xs outline-none focus:border-zinc-500 dark:border-zinc-800"
              />
            </div>
            <div>
              <div className="mb-1 flex items-center justify-between">
                <label htmlFor="ai-fallback-key" className="text-xs text-zinc-500">
                  API Key（AES-256-GCM 加密）
                </label>
                {ai.fallback.api_key_set && (
                  <span className="text-[10px] text-emerald-600 dark:text-emerald-400">已配置密钥</span>
                )}
              </div>
              <input
                id="ai-fallback-key"
                type="password"
                value={fallbackAPIKey}
                onChange={(e) => setFallbackAPIKey(e.target.value)}
                placeholder={ai.fallback.api_key_set ? "留空保持现有密钥不变" : "sk-..."}
                className="w-full rounded-lg border border-zinc-200 bg-transparent px-3 py-1.5 font-mono text-xs outline-none focus:border-zinc-500 dark:border-zinc-800"
              />
              {ai.fallback.api_key_set && (
                <label className="mt-1 inline-flex items-center gap-1.5 text-[11px] text-zinc-400">
                  <input
                    type="checkbox"
                    checked={clearFallbackKey}
                    onChange={(e) => setClearFallbackKey(e.target.checked)}
                  />
                  清除已存备用密钥
                </label>
              )}
            </div>
          </div>
        </div>

        {testNotice && (
          <p
            className={`text-xs ${
              testNotice.ok
                ? "text-emerald-600 dark:text-emerald-400"
                : "text-red-600 dark:text-red-400"
            }`}
          >
            {testNotice.text}
          </p>
        )}
        {errorMsg && <p role="alert" className="text-xs text-red-600 dark:text-red-400">{errorMsg}</p>}
        {savedMsg && <p className="text-xs text-emerald-600 dark:text-emerald-400">{savedMsg}</p>}

        <div className="flex flex-wrap items-center justify-between gap-2 pt-1">
          <div className="flex flex-wrap gap-2">
            <button
              type="button"
              disabled={testMutation.isPending}
              onClick={() => testMutation.mutate("primary")}
              className="rounded-lg border border-zinc-200 px-3 py-1.5 text-xs font-medium text-zinc-700 transition hover:bg-zinc-50 disabled:opacity-50 dark:border-zinc-800 dark:text-zinc-200 dark:hover:bg-zinc-800"
            >
              测试主 API
            </button>
            <button
              type="button"
              disabled={testMutation.isPending}
              onClick={() => testMutation.mutate("fallback")}
              className="rounded-lg border border-zinc-200 px-3 py-1.5 text-xs font-medium text-zinc-700 transition hover:bg-zinc-50 disabled:opacity-50 dark:border-zinc-800 dark:text-zinc-200 dark:hover:bg-zinc-800"
            >
              测试备用 API
            </button>
            <button
              type="button"
              disabled={testMutation.isPending}
              onClick={() => testMutation.mutate("auto")}
              className="rounded-lg border border-zinc-200 px-3 py-1.5 text-xs font-medium text-zinc-700 transition hover:bg-zinc-50 disabled:opacity-50 dark:border-zinc-800 dark:text-zinc-200 dark:hover:bg-zinc-800"
            >
              {testMutation.isPending ? "测试中…" : "测试主备回退"}
            </button>
          </div>

          <button
            type="submit"
            disabled={saveMutation.isPending}
            className="rounded-lg bg-zinc-900 px-4 py-1.5 text-xs font-medium text-white disabled:opacity-50 dark:bg-zinc-100 dark:text-zinc-900"
          >
            {saveMutation.isPending ? "保存中…" : "保存 AI 设置"}
          </button>
        </div>
      </form>

      <section className="space-y-4 rounded-xl border border-zinc-200 bg-white p-5 dark:border-zinc-800 dark:bg-zinc-900">
        <div className="flex flex-wrap items-center justify-between gap-2">
          <div>
            <h3 className="text-sm font-medium">后台中文用途摘要富化队列</h3>
            <p className="mt-0.5 text-xs text-zinc-500 dark:text-zinc-400">
              按「内容哈希 + 提示词版本」缓存避免重复消耗，支持随时暂停与断点续跑；自动跳过隐私文件夹条目。
            </p>
          </div>
          {status && (
            <span
              className={`rounded-md border px-2 py-0.5 font-mono text-[11px] ${
                status.enrich_paused
                  ? "border-amber-300 bg-amber-50 text-amber-800 dark:border-amber-800 dark:bg-amber-950/40 dark:text-amber-200"
                  : status.enrich_enabled
                    ? "border-emerald-300 bg-emerald-50 text-emerald-700 dark:border-emerald-800 dark:bg-emerald-950/40 dark:text-emerald-300"
                    : "border-zinc-200 bg-zinc-50 text-zinc-500 dark:border-zinc-700 dark:bg-zinc-950 dark:text-zinc-400"
              }`}
            >
              {status.enrich_paused ? "已暂停" : status.enrich_enabled ? "运行中" : "未启用"}
            </span>
          )}
        </div>

        <div className="grid grid-cols-2 gap-2.5 sm:grid-cols-4">
          <div className="rounded-lg border border-zinc-200/80 bg-zinc-50/70 p-3 dark:border-zinc-800 dark:bg-zinc-950/60">
            <div className="text-[11px] text-zinc-500">已有中文摘要</div>
            <div className="mt-1 font-mono text-base font-semibold tabular-nums text-zinc-900 dark:text-zinc-100">
              {status?.enriched_items ?? 0}
            </div>
          </div>
          <div className="rounded-lg border border-zinc-200/80 bg-zinc-50/70 p-3 dark:border-zinc-800 dark:bg-zinc-950/60">
            <div className="text-[11px] text-zinc-500">待补全条目</div>
            <div className="mt-1 font-mono text-base font-semibold tabular-nums text-zinc-900 dark:text-zinc-100">
              {status?.eligible_unenriched_items ?? 0}
            </div>
          </div>
          <div className="rounded-lg border border-zinc-200/80 bg-zinc-50/70 p-3 dark:border-zinc-800 dark:bg-zinc-950/60">
            <div className="text-[11px] text-zinc-500">隐私文件夹跳过</div>
            <div className="mt-1 font-mono text-base font-semibold tabular-nums text-zinc-900 dark:text-zinc-100">
              {status?.private_skipped_items ?? 0}
            </div>
          </div>
          <div className="rounded-lg border border-zinc-200/80 bg-zinc-50/70 p-3 dark:border-zinc-800 dark:bg-zinc-950/60">
            <div className="text-[11px] text-zinc-500">队列中 / 运行 / 失败</div>
            <div className="mt-1 font-mono text-base font-semibold tabular-nums text-zinc-900 dark:text-zinc-100">
              {status?.queued_jobs ?? 0} / {status?.running_jobs ?? 0} / {status?.failed_jobs ?? 0}
            </div>
          </div>
        </div>

        {backfillNotice && (
          <p className="text-xs text-zinc-600 dark:text-zinc-300">{backfillNotice}</p>
        )}

        <div className="flex flex-wrap items-center gap-2">
          <button
            type="button"
            disabled={pauseMutation.isPending}
            onClick={() => pauseMutation.mutate(!(status?.enrich_paused ?? ai.enrich_paused))}
            className="inline-flex items-center gap-1.5 rounded-lg border border-zinc-200 px-3 py-1.5 text-xs font-medium text-zinc-700 transition hover:bg-zinc-50 disabled:opacity-50 dark:border-zinc-800 dark:text-zinc-200 dark:hover:bg-zinc-800"
          >
            {status?.enrich_paused ?? ai.enrich_paused ? (
              <>
                <Play className="h-3.5 w-3.5" />
                继续富化（自动续跑）
              </>
            ) : (
              <>
                <Pause className="h-3.5 w-3.5" />
                暂停富化
              </>
            )}
          </button>

          <button
            type="button"
            disabled={
              backfillMutation.isPending ||
              !(status?.enrich_enabled ?? (ai.enabled && ai.enrich_enabled && ai.configured)) ||
              Boolean(status?.enrich_paused ?? ai.enrich_paused)
            }
            onClick={() => backfillMutation.mutate()}
            className="inline-flex items-center gap-1.5 rounded-lg bg-zinc-900 px-3.5 py-1.5 text-xs font-medium text-white transition hover:bg-zinc-800 disabled:opacity-50 dark:bg-zinc-100 dark:text-zinc-900"
          >
            <RefreshCw className="h-3.5 w-3.5" />
            {backfillMutation.isPending ? "入队中…" : "补全存量未摘要条目"}
          </button>
        </div>
      </section>
    </div>
  );
}

function TelegramSection({ settings }: { settings: SettingsDTO }) {
  const qc = useQueryClient();
  const tg = settings.telegram;
  const [enabled, setEnabled] = useState(tg.enabled);
  const [botToken, setBotToken] = useState("");
  const [clearBotToken, setClearBotToken] = useState(false);
  const [allowedChatsText, setAllowedChatsText] = useState((tg.allowed_chat_ids ?? []).join(", "));
  const [pollTimeout, setPollTimeout] = useState(tg.poll_timeout_seconds || 25);
  const [aiRecommendEnabled, setAIRecommendEnabled] = useState(tg.ai_recommend_enabled);
  const [apiBaseURL, setAPIBaseURL] = useState(tg.api_base_url ?? "");

  const [savedMsg, setSavedMsg] = useState("");
  const [errorMsg, setErrorMsg] = useState("");
  const [testNotice, setTestNotice] = useState<{ ok: boolean; text: string } | null>(null);

  const statusQuery = useQuery({
    queryKey: ["telegram-status"],
    queryFn: async () => {
      const { data, error } = await api.GET("/api/v1/telegram/status");
      if (error || !data) throw error ?? new Error("加载 Telegram Bot 状态失败");
      return data;
    },
    refetchInterval: (query) => {
      const st = query.state.data;
      return st && st.enabled ? 5000 : false;
    },
  });

  const parseAllowedChatIDs = (): { ids?: number[]; error?: string } => {
    const raw = allowedChatsText.trim();
    if (!raw) return { ids: [] };
    const tokens = raw
      .split(/[\s,，;；]+/)
      .map((s) => s.trim())
      .filter(Boolean);
    const ids: number[] = [];
    for (const tok of tokens) {
      if (!/^-?\d+$/.test(tok)) {
        return { error: `无效的 Chat ID：${tok}（请输入纯数字 Telegram Chat / User ID）` };
      }
      const num = Number(tok);
      if (!Number.isSafeInteger(num) || num === 0) {
        return { error: `Chat ID 超出有效范围：${tok}` };
      }
      if (!ids.includes(num)) ids.push(num);
    }
    return { ids };
  };

  const saveMutation = useMutation({
    mutationFn: async () => {
      const parsed = parseAllowedChatIDs();
      if (parsed.error) throw new Error(parsed.error);
      const { data, error } = await api.PUT("/api/v1/settings", {
        body: {
          telegram: {
            enabled,
            ...(botToken.trim() ? { bot_token: botToken.trim() } : {}),
            clear_bot_token: clearBotToken,
            allowed_chat_ids: parsed.ids ?? [],
            poll_timeout_seconds: Number(pollTimeout) || 25,
            ai_recommend_enabled: aiRecommendEnabled,
            api_base_url: apiBaseURL.trim(),
          },
        },
      });
      if (error || !data) throw error ?? new Error("保存 Telegram Bot 设置失败");
      return data;
    },
    onSuccess: (updated) => {
      qc.setQueryData(["settings"], updated);
      setBotToken("");
      setClearBotToken(false);
      setErrorMsg("");
      setSavedMsg("Telegram Bot 设置已加密保存并立即热重载长轮询状态");
      setTimeout(() => setSavedMsg(""), 3000);
      void qc.invalidateQueries({ queryKey: ["telegram-status"] });
    },
    onError: (err) => setErrorMsg(extractErrorDetail(err)),
  });

  const testMutation = useMutation({
    mutationFn: async () => {
      const { data, error } = await api.POST("/api/v1/telegram/test", {
        body: {
          ...(botToken.trim() ? { bot_token: botToken.trim() } : {}),
          ...(apiBaseURL.trim() ? { api_base_url: apiBaseURL.trim() } : {}),
        },
      });
      if (error || !data) throw error ?? new Error("测试 Telegram Bot 连通失败");
      return data;
    },
    onSuccess: (res) => {
      if (res.ok) {
        setTestNotice({
          ok: true,
          text: `连通正常 · @${res.bot_username || res.first_name || res.bot_id} · ${res.latency_ms} ms`,
        });
      } else {
        setTestNotice({
          ok: false,
          text: `连通失败：${res.error || "无法访问 Telegram Bot API（请检查出站代理与 Bot Token）"}`,
        });
      }
    },
    onError: (err) => setTestNotice({ ok: false, text: extractErrorDetail(err) }),
  });

  const status = statusQuery.data;

  return (
    <div className="space-y-5">
      <form
        onSubmit={(e) => {
          e.preventDefault();
          saveMutation.mutate();
        }}
        className="space-y-4 rounded-xl border border-zinc-200 bg-white p-5 dark:border-zinc-800 dark:bg-zinc-900"
      >
        <div className="flex flex-wrap items-center justify-between gap-2">
          <div>
            <h2 className="text-sm font-medium">Telegram Bot 进程内出站代理长轮询</h2>
            <p className="mt-0.5 text-xs text-zinc-500 dark:text-zinc-400">
              通过出站代理（<code className="font-mono">telegram</code> 分项或默认代理）长轮询，无需公网 Webhook。
              转发带链接的消息自动入库到 Inbox（附带文字存为笔记）并附 AI 推荐一键归档按钮；纯文本不入库。
            </p>
          </div>
          <label className="inline-flex items-center gap-2 text-xs font-medium text-zinc-700 dark:text-zinc-300">
            <input
              type="checkbox"
              checked={enabled}
              onChange={(e) => setEnabled(e.target.checked)}
            />
            启用 Telegram Bot
          </label>
        </div>

        <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
          <div className="sm:col-span-2">
            <div className="mb-1 flex items-center justify-between">
              <label htmlFor="tg-bot-token" className="text-xs font-medium text-zinc-600 dark:text-zinc-400">
                Bot Token（来自 @BotFather · AES-256-GCM 加密存库）
              </label>
              {tg.bot_token_set && (
                <span className="text-[10px] text-emerald-600 dark:text-emerald-400">已配置 Token</span>
              )}
            </div>
            <input
              id="tg-bot-token"
              type="password"
              value={botToken}
              onChange={(e) => setBotToken(e.target.value)}
              placeholder={tg.bot_token_set ? "留空保持现有 Bot Token 不变" : "123456789:AAH..."}
              className="w-full rounded-lg border border-zinc-200 bg-transparent px-3 py-1.5 font-mono text-xs outline-none focus:border-zinc-500 dark:border-zinc-800"
            />
            {tg.bot_token_set && (
              <label className="mt-1 inline-flex items-center gap-1.5 text-[11px] text-zinc-400">
                <input
                  type="checkbox"
                  checked={clearBotToken}
                  onChange={(e) => setClearBotToken(e.target.checked)}
                />
                清除已存 Bot Token
              </label>
            )}
          </div>

          <div className="sm:col-span-2">
            <label htmlFor="tg-allowed-chats" className="mb-1 block text-xs font-medium text-zinc-600 dark:text-zinc-400">
              允许的 Chat ID 白名单（必填，逗号分隔；默认严格拒绝未授权会话）
            </label>
            <input
              id="tg-allowed-chats"
              type="text"
              value={allowedChatsText}
              onChange={(e) => setAllowedChatsText(e.target.value)}
              placeholder="例如 123456789（可通过 @userinfobot 获取自己的数字 ID）"
              className="w-full rounded-lg border border-zinc-200 bg-transparent px-3 py-1.5 font-mono text-xs outline-none focus:border-zinc-500 dark:border-zinc-800"
            />
          </div>

          <div>
            <label htmlFor="tg-poll-timeout" className="mb-1 block text-xs font-medium text-zinc-600 dark:text-zinc-400">
              长轮询超时（秒，5–50）
            </label>
            <input
              id="tg-poll-timeout"
              type="number"
              min={5}
              max={50}
              value={pollTimeout}
              onChange={(e) => setPollTimeout(Number(e.target.value))}
              className="w-full rounded-lg border border-zinc-200 bg-transparent px-3 py-1.5 font-mono text-xs tabular-nums outline-none focus:border-zinc-500 dark:border-zinc-800"
            />
          </div>

          <div>
            <label htmlFor="tg-api-base" className="mb-1 block text-xs font-medium text-zinc-600 dark:text-zinc-400">
              自定义 Bot API 地址（可选，留空走官方）
            </label>
            <input
              id="tg-api-base"
              type="url"
              value={apiBaseURL}
              onChange={(e) => setAPIBaseURL(e.target.value)}
              placeholder="https://api.telegram.org"
              className="w-full rounded-lg border border-zinc-200 bg-transparent px-3 py-1.5 font-mono text-xs outline-none focus:border-zinc-500 dark:border-zinc-800"
            />
          </div>
        </div>

        <label className="flex items-center gap-2 text-xs text-zinc-600 dark:text-zinc-400">
          <input
            type="checkbox"
            checked={aiRecommendEnabled}
            onChange={(e) => setAIRecommendEnabled(e.target.checked)}
          />
          入库回复附带 AI 推荐的非隐私文件夹与正式标签一键归档按钮（AI 不可用时自动降级为快捷文件夹按钮）
        </label>

        {testNotice && (
          <p
            className={`text-xs ${
              testNotice.ok
                ? "text-emerald-600 dark:text-emerald-400"
                : "text-red-600 dark:text-red-400"
            }`}
          >
            {testNotice.text}
          </p>
        )}
        {errorMsg && <p role="alert" className="text-xs text-red-600 dark:text-red-400">{errorMsg}</p>}
        {savedMsg && <p className="text-xs text-emerald-600 dark:text-emerald-400">{savedMsg}</p>}

        <div className="flex flex-wrap items-center justify-between gap-2 pt-1">
          <button
            type="button"
            disabled={testMutation.isPending}
            onClick={() => testMutation.mutate()}
            className="rounded-lg border border-zinc-200 px-3 py-1.5 text-xs font-medium text-zinc-700 transition hover:bg-zinc-50 disabled:opacity-50 dark:border-zinc-800 dark:text-zinc-200 dark:hover:bg-zinc-800"
          >
            {testMutation.isPending ? "测试中…" : "测试 Bot 连通"}
          </button>

          <button
            type="submit"
            disabled={saveMutation.isPending}
            className="rounded-lg bg-zinc-900 px-4 py-1.5 text-xs font-medium text-white disabled:opacity-50 dark:bg-zinc-100 dark:text-zinc-900"
          >
            {saveMutation.isPending ? "保存中…" : "保存 Telegram 设置"}
          </button>
        </div>
      </form>

      <section className="space-y-3 rounded-xl border border-zinc-200 bg-white p-5 dark:border-zinc-800 dark:bg-zinc-900">
        <div className="flex flex-wrap items-center justify-between gap-2">
          <h3 className="text-sm font-medium">实时长轮询运行状态</h3>
          <span
            className={`rounded-md border px-2 py-0.5 font-mono text-[11px] ${
              status?.running
                ? "border-emerald-300 bg-emerald-50 text-emerald-700 dark:border-emerald-800 dark:bg-emerald-950/40 dark:text-emerald-300"
                : status?.enabled
                  ? "border-amber-300 bg-amber-50 text-amber-800 dark:border-amber-800 dark:bg-amber-950/40 dark:text-amber-200"
                  : "border-zinc-200 bg-zinc-50 text-zinc-500 dark:border-zinc-700 dark:bg-zinc-950 dark:text-zinc-400"
            }`}
          >
            {status?.running
              ? `运行中${status.bot_username ? ` · @${status.bot_username}` : ""}`
              : status?.enabled
                ? "重试中 / 待连接"
                : "未启用"}
          </span>
        </div>

        <div className="grid grid-cols-2 gap-2.5 sm:grid-cols-4">
          <div className="rounded-lg border border-zinc-200/80 bg-zinc-50/70 p-3 dark:border-zinc-800 dark:bg-zinc-950/60">
            <div className="text-[11px] text-zinc-500">已处理消息</div>
            <div className="mt-1 font-mono text-base font-semibold tabular-nums text-zinc-900 dark:text-zinc-100">
              {status?.messages_processed ?? 0}
            </div>
          </div>
          <div className="rounded-lg border border-zinc-200/80 bg-zinc-50/70 p-3 dark:border-zinc-800 dark:bg-zinc-950/60">
            <div className="text-[11px] text-zinc-500">已入库链接</div>
            <div className="mt-1 font-mono text-base font-semibold tabular-nums text-zinc-900 dark:text-zinc-100">
              {status?.items_saved ?? 0}
            </div>
          </div>
          <div className="rounded-lg border border-zinc-200/80 bg-zinc-50/70 p-3 dark:border-zinc-800 dark:bg-zinc-950/60">
            <div className="text-[11px] text-zinc-500">内联按钮归档</div>
            <div className="mt-1 font-mono text-base font-semibold tabular-nums text-zinc-900 dark:text-zinc-100">
              {status?.items_archived ?? 0}
            </div>
          </div>
          <div className="rounded-lg border border-zinc-200/80 bg-zinc-50/70 p-3 dark:border-zinc-800 dark:bg-zinc-950/60">
            <div className="text-[11px] text-zinc-500">最近轮询</div>
            <div className="mt-1 font-mono text-xs tabular-nums text-zinc-700 dark:text-zinc-300">
              {status?.last_poll_at ? formatDateTime(status.last_poll_at) : "—"}
            </div>
          </div>
        </div>

        {status?.last_error && (
          <p className="rounded-lg border border-red-200 bg-red-50 px-3 py-2 font-mono text-[11px] text-red-700 dark:border-red-900 dark:bg-red-950/40 dark:text-red-300">
            最近错误：{status.last_error}
          </p>
        )}
      </section>
    </div>
  );
}

function ExportRestoreSection() {
  const qc = useQueryClient();
  const [restoreJson, setRestoreJson] = useState("");
  const [restoreFilename, setRestoreFilename] = useState("");
  const [report, setReport] = useState<RestoreReportDTO | null>(null);
  const [errorMsg, setErrorMsg] = useState("");
  const [downloading, setDownloading] = useState<string | null>(null);

  const handleDownload = async (id: string, url: string, filename: string) => {
    setErrorMsg("");
    setDownloading(id);
    try {
      await downloadAuthenticatedFile(url, filename);
    } catch (err) {
      setErrorMsg(extractErrorDetail(err));
    } finally {
      setDownloading(null);
    }
  };

  const restoreMutation = useMutation({
    mutationFn: async () => {
      const parsed = JSON.parse(restoreJson) as FullExportDTO;
      const { data, error } = await api.POST("/api/v1/import/restore", {
        body: parsed,
      });
      if (error || !data) throw error ?? new Error("恢复失败");
      return data;
    },
    onSuccess: (res) => {
      setReport(res);
      setErrorMsg("");
      void qc.invalidateQueries({ queryKey: ["items"] });
      void qc.invalidateQueries({ queryKey: ["folders"] });
      void qc.invalidateQueries({ queryKey: ["tags"] });
      void qc.invalidateQueries({ queryKey: ["smartlists"] });
      void qc.invalidateQueries({ queryKey: ["smartlist-items"] });
      void qc.invalidateQueries({ queryKey: ["snapshots"] });
      void qc.invalidateQueries({ queryKey: ["tombstones"] });
      void qc.invalidateQueries({ queryKey: ["guide"] });
    },
    onError: (err) => {
      if (err instanceof SyntaxError) {
        setErrorMsg("所选文件不是有效的 JSON 格式");
        return;
      }
      setErrorMsg(extractErrorDetail(err));
    },
  });

  const handleFileChange = (e: ChangeEvent<HTMLInputElement>) => {
    const file = e.target.files?.[0];
    if (!file) return;
    setRestoreFilename(file.name);
    const reader = new FileReader();
    reader.onload = () => setRestoreJson(typeof reader.result === "string" ? reader.result : "");
    reader.readAsText(file);
  };

  return (
    <div className="space-y-5">
      <section className="space-y-3 rounded-xl border border-zinc-200 bg-white p-5 dark:border-zinc-800 dark:bg-zinc-900">
        <div>
          <h2 className="text-sm font-medium">全量导出与便携数据</h2>
          <p className="mt-0.5 text-xs text-zinc-500 dark:text-zinc-400">
            全量 JSON 导出严格排除 Session、API Token 与第三方明文密钥，可在全新空库逐项完整恢复。
          </p>
        </div>

        <div className="flex flex-wrap gap-2">
          {(
            [
              { id: "json", label: "全量 JSON（可空库恢复）", url: "/api/v1/export/full?format=json", file: "markhub-export.json" },
              { id: "html", label: "Netscape HTML 书签", url: "/api/v1/export/full?format=html", file: "markhub-bookmarks.html" },
              { id: "csv", label: "CSV 表格", url: "/api/v1/export/full?format=csv", file: "markhub-items.csv" },
              { id: "yaml", label: "structure.yaml", url: "/api/v1/export/structure", file: "structure.yaml" },
              { id: "ndjson", label: "NDJSON 摘要", url: "/api/v1/export/digest", file: "markhub-digest.ndjson" },
            ] as const
          ).map((btn) => (
            <button
              key={btn.id}
              type="button"
              disabled={downloading === btn.id}
              onClick={() => void handleDownload(btn.id, btn.url, btn.file)}
              className="inline-flex items-center gap-1.5 rounded-lg border border-zinc-200 bg-white px-3 py-1.5 text-xs font-medium text-zinc-700 transition hover:bg-zinc-50 disabled:opacity-50 dark:border-zinc-800 dark:bg-zinc-950 dark:text-zinc-200 dark:hover:bg-zinc-800"
            >
              <Download className="h-3.5 w-3.5" />
              {downloading === btn.id ? "导出中…" : btn.label}
            </button>
          ))}
        </div>
      </section>

      <section className="space-y-3 rounded-xl border border-zinc-200 bg-white p-5 dark:border-zinc-800 dark:bg-zinc-900">
        <div>
          <h2 className="text-sm font-medium">空库全量 JSON 恢复</h2>
          <p className="mt-0.5 text-xs text-zinc-500 dark:text-zinc-400">
            仅限在空白库执行（若当前已有条目/文件夹将被服务端安全拒绝），原子恢复后自动重建中文检索索引。
          </p>
        </div>

        <label className="flex cursor-pointer items-center justify-center gap-2 rounded-lg border border-dashed border-zinc-300 px-4 py-5 text-xs text-zinc-500 transition hover:border-zinc-500 dark:border-zinc-700">
          <Upload className="h-4 w-4" />
          <span>{restoreFilename || "选择带版本号的 markhub-export.json 文件"}</span>
          <input type="file" accept=".json,application/json" className="hidden" onChange={handleFileChange} />
        </label>

        {errorMsg && <p role="alert" className="text-xs text-red-600 dark:text-red-400">{errorMsg}</p>}

        {report && (
          <div className="rounded-lg border border-emerald-300 bg-emerald-50/70 p-3.5 text-xs text-emerald-900 dark:border-emerald-800 dark:bg-emerald-950/40 dark:text-emerald-200">
            <div className="flex items-center gap-1.5 font-medium">
              <CheckCircle2 className="h-4 w-4" />
              空库恢复完成（Schema v{report.schema_version} · 结构 v{report.structure_version}）
            </div>
            <div className="mt-1.5 flex flex-wrap gap-x-3 font-mono text-[11px] tabular-nums">
              <span>条目 {report.items_restored}</span>
              <span>回收站 {report.trashed_items_restored}</span>
              <span>文件夹 {report.folders_restored}</span>
              <span>标签 {report.tags_restored}</span>
              <span>快照 {report.snapshots_restored}</span>
              <span>墓碑 {report.tombstones_restored}</span>
              <span>检索索引 {report.search_indexed}</span>
            </div>
          </div>
        )}

        <div className="flex justify-end">
          <button
            type="button"
            disabled={!restoreJson.trim() || restoreMutation.isPending}
            onClick={() => restoreMutation.mutate()}
            className="rounded-lg bg-zinc-900 px-4 py-1.5 text-xs font-medium text-white disabled:opacity-50 dark:bg-zinc-100 dark:text-zinc-900"
          >
            {restoreMutation.isPending ? "正在原子恢复…" : "执行空库恢复"}
          </button>
        </div>
      </section>
    </div>
  );
}

function PreferencesAndGuideSection({
  settings,
  onThemeChange,
}: {
  settings: SettingsDTO;
  onThemeChange: (next: ThemePref) => void;
}) {
  const qc = useQueryClient();
  const [theme, setTheme] = useState<ThemePref>(settings.ui.theme);
  const [language, setLanguage] = useState<"system" | "zh-CN" | "en">(settings.ui.language);
  const [prefSaved, setPrefSaved] = useState(false);

  const guideQuery = useQuery({
    queryKey: ["guide"],
    queryFn: async () => {
      const { data, error } = await api.GET("/api/v1/guide");
      if (error || !data) throw error ?? new Error("加载 Guide 失败");
      return data;
    },
  });

  const [guideDraft, setGuideDraft] = useState<string | null>(null);
  const [guideMode, setGuideMode] = useState<"edit" | "preview">("edit");
  const [guideSaved, setGuideSaved] = useState(false);
  const [errorMsg, setErrorMsg] = useState("");

  const currentGuide = guideDraft ?? guideQuery.data?.markdown ?? "";

  const savePrefsMutation = useMutation({
    mutationFn: async () => {
      const { data, error } = await api.PUT("/api/v1/settings", {
        body: { ui: { theme, language } },
      });
      if (error || !data) throw error ?? new Error("保存界面偏好失败");
      return data;
    },
    onSuccess: (updated) => {
      qc.setQueryData(["settings"], updated);
      onThemeChange(updated.ui.theme);
      setPrefSaved(true);
      setErrorMsg("");
      setTimeout(() => setPrefSaved(false), 2000);
    },
    onError: (err) => setErrorMsg(extractErrorDetail(err)),
  });

  const saveGuideMutation = useMutation({
    mutationFn: async () => {
      const { data, error } = await api.PUT("/api/v1/guide", {
        body: { markdown: currentGuide },
      });
      if (error || !data) throw error ?? new Error("保存整理规则失败");
      return data;
    },
    onSuccess: (updated) => {
      qc.setQueryData(["guide"], updated);
      setGuideDraft(null);
      setGuideSaved(true);
      setErrorMsg("");
      setTimeout(() => setGuideSaved(false), 2000);
    },
    onError: (err) => setErrorMsg(extractErrorDetail(err)),
  });

  return (
    <div className="space-y-5">
      <section className="space-y-4 rounded-xl border border-zinc-200 bg-white p-5 dark:border-zinc-800 dark:bg-zinc-900">
        <h2 className="text-sm font-medium">界面外观与语言</h2>
        <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
          <div>
            <label htmlFor="pref-theme" className="mb-1 block text-xs text-zinc-500">
              外观主题
            </label>
            <select
              id="pref-theme"
              value={theme}
              onChange={(e) => {
                const next = e.target.value as ThemePref;
                setTheme(next);
                onThemeChange(next);
              }}
              className="w-full rounded-lg border border-zinc-200 bg-white px-3 py-1.5 text-xs outline-none dark:border-zinc-800 dark:bg-zinc-950"
            >
              <option value="system">跟随系统</option>
              <option value="light">浅色模式</option>
              <option value="dark">深色模式</option>
            </select>
          </div>
          <div>
            <label htmlFor="pref-lang" className="mb-1 block text-xs text-zinc-500">
              语言偏好
            </label>
            <select
              id="pref-lang"
              value={language}
              onChange={(e) => setLanguage(e.target.value as "system" | "zh-CN" | "en")}
              className="w-full rounded-lg border border-zinc-200 bg-white px-3 py-1.5 text-xs outline-none dark:border-zinc-800 dark:bg-zinc-950"
            >
              <option value="system">跟随系统</option>
              <option value="zh-CN">简体中文</option>
              <option value="en">English</option>
            </select>
          </div>
        </div>

        <div className="flex items-center justify-end gap-3">
          {prefSaved && <span className="text-xs text-emerald-600 dark:text-emerald-400">偏好已保存</span>}
          <button
            type="button"
            disabled={savePrefsMutation.isPending}
            onClick={() => savePrefsMutation.mutate()}
            className="rounded-lg bg-zinc-900 px-3.5 py-1.5 text-xs font-medium text-white disabled:opacity-50 dark:bg-zinc-100 dark:text-zinc-900"
          >
            保存偏好
          </button>
        </div>
      </section>

      <section className="space-y-3 rounded-xl border border-zinc-200 bg-white p-5 dark:border-zinc-800 dark:bg-zinc-900">
        <div className="flex flex-wrap items-center justify-between gap-2">
          <div>
            <h2 className="text-sm font-medium">个人整理规则文档（Guide）</h2>
            <p className="mt-0.5 text-xs text-zinc-500 dark:text-zinc-400">
              供外部 Agent 通过 CLI / MCP 读取的分类边界与标签命名约定；每次结构快照自动存档副本。
            </p>
          </div>
          <div className="inline-flex rounded-md border border-zinc-200 p-0.5 text-[11px] dark:border-zinc-800">
            <button
              type="button"
              onClick={() => setGuideMode("edit")}
              className={`rounded px-2.5 py-0.5 ${
                guideMode === "edit"
                  ? "bg-zinc-900 text-white dark:bg-zinc-100 dark:text-zinc-900"
                  : "text-zinc-500"
              }`}
            >
              编辑
            </button>
            <button
              type="button"
              onClick={() => setGuideMode("preview")}
              className={`rounded px-2.5 py-0.5 ${
                guideMode === "preview"
                  ? "bg-zinc-900 text-white dark:bg-zinc-100 dark:text-zinc-900"
                  : "text-zinc-500"
              }`}
            >
              预览
            </button>
          </div>
        </div>

        {guideMode === "edit" ? (
          <textarea
            rows={10}
            value={currentGuide}
            onChange={(e) => setGuideDraft(e.target.value)}
            placeholder="# 分类与标签规则&#10;- 文件夹表达唯一主要归宿&#10;- 正式标签使用 2 级分面（如 tech/soft-router、lang/rust）"
            className="w-full resize-y rounded-lg border border-zinc-200 bg-transparent px-3 py-2 font-mono text-xs leading-relaxed outline-none focus:border-zinc-500 dark:border-zinc-800"
          />
        ) : (
          <div className="min-h-48 rounded-lg border border-zinc-200 bg-zinc-50/70 p-4 dark:border-zinc-800 dark:bg-zinc-950/60">
            <MarkdownView content={currentGuide} emptyText="尚未编写 Guide 整理规则" />
          </div>
        )}

        {errorMsg && <p role="alert" className="text-xs text-red-600 dark:text-red-400">{errorMsg}</p>}
        <div className="flex items-center justify-between gap-2">
          <span className="font-mono text-[10px] text-zinc-400">
            {guideQuery.data?.updated_at ? `上次更新：${formatDateTime(guideQuery.data.updated_at)}` : ""}
          </span>
          <div className="flex items-center gap-3">
            {guideSaved && <span className="text-xs text-emerald-600 dark:text-emerald-400">Guide 已保存</span>}
            <button
              type="button"
              disabled={saveGuideMutation.isPending}
              onClick={() => saveGuideMutation.mutate()}
              className="rounded-lg bg-zinc-900 px-3.5 py-1.5 text-xs font-medium text-white disabled:opacity-50 dark:bg-zinc-100 dark:text-zinc-900"
            >
              {saveGuideMutation.isPending ? "保存中…" : "保存 Guide"}
            </button>
          </div>
        </div>
      </section>
    </div>
  );
}

export function SettingsPage({
  me,
  initialTab,
  settings,
  onThemeChange,
  onPasswordChanged,
}: {
  me: Me;
  initialTab?: string;
  settings?: SettingsDTO;
  onThemeChange: (next: ThemePref) => void;
  onPasswordChanged: () => void;
}) {
  const validInitial: SettingsTab =
    initialTab === "proxy" ||
    initialTab === "webdav" ||
    initialTab === "ai" ||
    initialTab === "telegram" ||
    initialTab === "backup" ||
    initialTab === "preferences"
      ? initialTab
      : "security";
  const [tab, setTab] = useState<SettingsTab>(validInitial);

  const tabs: { id: SettingsTab; label: string; icon: typeof Settings }[] = [
    { id: "security", label: "安全与 Token", icon: ShieldCheck },
    { id: "proxy", label: "出站代理", icon: Globe },
    { id: "webdav", label: "WebDAV 备份", icon: Cloud },
    { id: "ai", label: "AI 推荐与摘要", icon: Sparkles },
    { id: "telegram", label: "Telegram Bot", icon: Send },
    { id: "backup", label: "导出与恢复", icon: HardDrive },
    { id: "preferences", label: "外观与 Guide", icon: BookOpen },
  ];

  return (
    <div className="flex h-full flex-1 flex-col overflow-hidden">
      <header className="shrink-0 border-b border-zinc-200 bg-white px-4 py-3 sm:px-6 sm:py-3.5 dark:border-zinc-800 dark:bg-zinc-950">
        <div className="flex items-center gap-2">
          <Settings className="h-4 w-4 text-zinc-500" />
          <h1 className="text-sm font-semibold tracking-tight text-zinc-950 dark:text-zinc-50">
            系统设置
          </h1>
          {me.version && (
            <span className="ml-auto truncate font-mono text-xs text-zinc-500 dark:text-zinc-400">
              MarkHub {me.version}
            </span>
          )}
        </div>
        <p className="mt-0.5 text-xs text-zinc-500 dark:text-zinc-400">
          安全管理、出站代理、WebDAV 自动备份与全量导出恢复（高危操作仅限 Web 会话）。
        </p>
      </header>

      <div className="flex-1 overflow-y-auto px-4 py-4 sm:px-6 sm:py-5">
        <div className="mx-auto flex max-w-5xl flex-col gap-5 lg:flex-row">
          <nav className="flex shrink-0 flex-row gap-1 overflow-x-auto lg:w-48 lg:flex-col">
            {tabs.map(({ id, label, icon: Icon }) => (
              <button
                key={id}
                type="button"
                onClick={() => setTab(id)}
                className={`inline-flex shrink-0 items-center gap-2 rounded-lg px-3 py-2 text-left text-xs transition ${
                  tab === id
                    ? "bg-zinc-900 font-medium text-white dark:bg-zinc-100 dark:text-zinc-900"
                    : "text-zinc-600 hover:bg-zinc-100 dark:text-zinc-400 dark:hover:bg-zinc-900"
                }`}
              >
                <Icon className="h-3.5 w-3.5" />
                {label}
              </button>
            ))}
          </nav>

          <div className="min-w-0 flex-1">
            {tab === "security" && (
              <SecuritySection me={me} onPasswordChanged={onPasswordChanged} />
            )}
            {tab === "proxy" &&
              (settings ? (
                <ProxySection key={JSON.stringify(settings.proxy)} settings={settings} />
              ) : (
                <p className="py-12 text-center text-xs text-zinc-400">正在加载代理设置…</p>
              ))}
            {tab === "webdav" &&
              (settings ? (
                <WebDAVSection key={JSON.stringify(settings.webdav)} settings={settings} />
              ) : (
                <p className="py-12 text-center text-xs text-zinc-400">正在加载 WebDAV 设置…</p>
              ))}
            {tab === "ai" &&
              (settings ? (
                <AISection key={JSON.stringify(settings.ai)} settings={settings} />
              ) : (
                <p className="py-12 text-center text-xs text-zinc-400">正在加载 AI 设置…</p>
              ))}
            {tab === "telegram" &&
              (settings ? (
                <TelegramSection settings={settings} />
              ) : (
                <p className="py-12 text-center text-xs text-zinc-400">正在加载 Telegram 设置…</p>
              ))}
            {tab === "backup" && <ExportRestoreSection />}
            {tab === "preferences" &&
              (settings ? (
                <PreferencesAndGuideSection
                  key={JSON.stringify(settings.ui)}
                  settings={settings}
                  onThemeChange={onThemeChange}
                />
              ) : (
                <p className="py-12 text-center text-xs text-zinc-400">正在加载界面偏好…</p>
              ))}
          </div>
        </div>
      </div>
    </div>
  );
}
