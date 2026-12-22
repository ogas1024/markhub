import { useEffect, useState, type FormEvent } from "react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { KeyRound, LogOut, ShieldCheck, ShieldOff, Copy, Check, Trash2, Lock } from "lucide-react";
import { api } from "./api/client";
import type { components } from "./api/generated/schema";

type Me = components["schemas"]["MeBody"];
type TokenDTO = components["schemas"]["APITokenDTO"];

function extractErrorDetail(err: unknown): string {
  if (err && typeof err === "object" && "detail" in err && typeof err.detail === "string") {
    return err.detail;
  }
  return "请求失败，请稍后重试";
}

function LoginView({ onSuccess }: { onSuccess: (me: Me) => void }) {
  const [username, setUsername] = useState("");
  const [password, setPassword] = useState("");
  const [totpCode, setTotpCode] = useState("");
  const [needsTOTP, setNeedsTOTP] = useState(false);
  const [errorMsg, setErrorMsg] = useState("");

  const loginMutation = useMutation({
    mutationFn: async () => {
      const { data, error } = await api.POST("/api/v1/auth/login", {
        body: {
          username,
          password,
          ...(totpCode.trim() ? { totp_code: totpCode.trim() } : {}),
        },
      });
      if (error || !data) {
        throw error ?? new Error("login failed");
      }
      return data;
    },
    onSuccess: (me) => {
      setErrorMsg("");
      onSuccess(me);
    },
    onError: (err) => {
      const detail = extractErrorDetail(err);
      if (detail === "totp_required") {
        setNeedsTOTP(true);
        setErrorMsg("请输入验证器中的 6 位动态验证码");
        return;
      }
      if (detail === "invalid_totp") {
        setNeedsTOTP(true);
        setErrorMsg("动态验证码不正确");
        return;
      }
      if (detail.includes("too many")) {
        setErrorMsg("尝试次数过多，请稍后再试");
        return;
      }
      setErrorMsg("账号或密码错误");
    },
  });

  const handleSubmit = (e: FormEvent) => {
    e.preventDefault();
    loginMutation.mutate();
  };

  return (
    <main className="flex min-h-screen items-center justify-center px-4">
      <div className="w-full max-w-sm rounded-xl border border-zinc-200 bg-white p-7 shadow-xs dark:border-zinc-800 dark:bg-zinc-900">
        <div className="mb-6 flex items-center gap-2.5">
          <div className="flex h-8 w-8 items-center justify-center rounded-lg border border-zinc-200 bg-zinc-50 dark:border-zinc-800 dark:bg-zinc-950">
            <Lock className="h-4 w-4 text-zinc-700 dark:text-zinc-300" />
          </div>
          <h1 className="text-base font-medium tracking-tight text-zinc-900 dark:text-zinc-100">
            登录
          </h1>
        </div>

        <form onSubmit={handleSubmit} className="space-y-4">
          <div>
            <label htmlFor="username" className="mb-1.5 block text-xs font-medium text-zinc-600 dark:text-zinc-400">
              用户名
            </label>
            <input
              id="username"
              type="text"
              autoComplete="username"
              required
              value={username}
              onChange={(e) => setUsername(e.target.value)}
              className="w-full rounded-lg border border-zinc-200 bg-transparent px-3 py-2 text-sm outline-none transition focus:border-zinc-500 dark:border-zinc-800 dark:focus:border-zinc-500"
            />
          </div>

          <div>
            <label htmlFor="password" className="mb-1.5 block text-xs font-medium text-zinc-600 dark:text-zinc-400">
              密码
            </label>
            <input
              id="password"
              type="password"
              autoComplete="current-password"
              required
              value={password}
              onChange={(e) => setPassword(e.target.value)}
              className="w-full rounded-lg border border-zinc-200 bg-transparent px-3 py-2 text-sm outline-none transition focus:border-zinc-500 dark:border-zinc-800 dark:focus:border-zinc-500"
            />
          </div>

          {needsTOTP && (
            <div>
              <label htmlFor="totp" className="mb-1.5 block text-xs font-medium text-zinc-600 dark:text-zinc-400">
                动态验证码 (2FA)
              </label>
              <input
                id="totp"
                type="text"
                inputMode="numeric"
                autoComplete="one-time-code"
                placeholder="6 位数字"
                value={totpCode}
                onChange={(e) => setTotpCode(e.target.value)}
                className="w-full rounded-lg border border-zinc-200 bg-transparent px-3 py-2 font-mono text-sm tracking-widest outline-none transition focus:border-zinc-500 dark:border-zinc-800 dark:focus:border-zinc-500"
              />
            </div>
          )}

          {errorMsg && (
            <p role="alert" className="text-xs text-red-600 dark:text-red-400">
              {errorMsg}
            </p>
          )}

          <button
            type="submit"
            disabled={loginMutation.isPending}
            className="w-full rounded-lg bg-zinc-900 px-3 py-2 text-sm font-medium text-white transition hover:bg-zinc-800 disabled:opacity-50 dark:bg-zinc-100 dark:text-zinc-900 dark:hover:bg-zinc-200"
          >
            {loginMutation.isPending ? "验证中…" : "继续"}
          </button>
        </form>
      </div>
    </main>
  );
}

function SecurityDashboard({ me, onLogout }: { me: Me; onLogout: () => void }) {
  const qc = useQueryClient();
  const [tokenName, setTokenName] = useState("");
  const [tokenScope, setTokenScope] = useState<"read_only" | "read_write">("read_write");
  const [mintedRaw, setMintedRaw] = useState<string | null>(null);
  const [copied, setCopied] = useState(false);

  const [totpSecret, setTotpSecret] = useState<string | null>(null);
  const [totpCode, setTotpCode] = useState("");
  const [totpFeedback, setTotpFeedback] = useState("");

  useEffect(() => {
    document.title = "MarkHub";
    return () => {
      document.title = "Sign in";
    };
  }, []);

  const tokensQuery = useQuery({
    queryKey: ["tokens"],
    queryFn: async () => {
      const { data, error } = await api.GET("/api/v1/tokens");
      if (error || !data) throw error ?? new Error("failed to load tokens");
      return data.tokens ?? [];
    },
  });

  const createToken = useMutation({
    mutationFn: async () => {
      const { data, error } = await api.POST("/api/v1/tokens", {
        body: { name: tokenName.trim(), scope: tokenScope },
      });
      if (error || !data) throw error ?? new Error("failed to create token");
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
      if (error || !data) throw error ?? new Error("totp setup failed");
      return data;
    },
    onSuccess: (data) => {
      setTotpSecret(data.secret);
      setTotpFeedback("请将密钥添加至验证器 App，并输入 6 位验证码确认开启。");
    },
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
      setTotpCode("");
      setTotpFeedback("TOTP 二步验证已开启。");
      void qc.invalidateQueries({ queryKey: ["me"] });
    },
    onError: () => {
      setTotpFeedback("验证码无效，请重试。");
    },
  });

  const logoutMutation = useMutation({
    mutationFn: async () => {
      await api.POST("/api/v1/auth/logout");
    },
    onSuccess: onLogout,
  });

  const handleCopy = async () => {
    if (!mintedRaw) return;
    await navigator.clipboard.writeText(mintedRaw);
    setCopied(true);
    setTimeout(() => setCopied(false), 1800);
  };

  return (
    <div className="min-h-screen">
      <header className="border-b border-zinc-200 bg-white/80 backdrop-blur-xs dark:border-zinc-800 dark:bg-zinc-950/80">
        <div className="mx-auto flex h-14 max-w-4xl items-center justify-between px-6">
          <div className="flex items-center gap-3">
            <span className="text-sm font-semibold tracking-tight">MarkHub</span>
            <span className="rounded-md border border-zinc-200 px-2 py-0.5 font-mono text-[11px] text-zinc-500 dark:border-zinc-800 dark:text-zinc-400">
              S1 Security Base
            </span>
          </div>
          <div className="flex items-center gap-4 text-xs text-zinc-500 dark:text-zinc-400">
            <span className="font-mono">{me.actor}</span>
            <button
              type="button"
              onClick={() => logoutMutation.mutate()}
              className="inline-flex items-center gap-1.5 rounded-md border border-zinc-200 px-2.5 py-1.5 text-zinc-700 transition hover:bg-zinc-100 dark:border-zinc-800 dark:text-zinc-300 dark:hover:bg-zinc-900"
            >
              <LogOut className="h-3.5 w-3.5" />
              退出
            </button>
          </div>
        </div>
      </header>

      <main className="mx-auto max-w-4xl space-y-6 px-6 py-8">
        <section className="rounded-xl border border-zinc-200 bg-white p-6 dark:border-zinc-800 dark:bg-zinc-900">
          <div className="flex items-center justify-between">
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
          </div>

          {totpSecret && (
            <div className="mt-4 space-y-3 rounded-lg border border-zinc-200 bg-zinc-50 p-4 dark:border-zinc-800 dark:bg-zinc-950">
              <div className="text-xs text-zinc-500">TOTP Secret（手动录入验证器）：</div>
              <code className="block break-all font-mono text-xs text-zinc-900 dark:text-zinc-100">
                {totpSecret}
              </code>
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
                  onClick={() => verifyTOTP.mutate()}
                  className="rounded-lg bg-zinc-900 px-3 py-1.5 text-xs font-medium text-white dark:bg-zinc-100 dark:text-zinc-900"
                >
                  验证并开启
                </button>
              </div>
            </div>
          )}

          {totpFeedback && <p className="mt-3 text-xs text-zinc-500">{totpFeedback}</p>}
        </section>

        <section className="rounded-xl border border-zinc-200 bg-white p-6 dark:border-zinc-800 dark:bg-zinc-900">
          <div className="mb-4 flex items-center gap-2">
            <KeyRound className="h-4 w-4 text-zinc-500" />
            <h2 className="text-sm font-medium">API Token（供外部 Agent / CLI / 扩展使用）</h2>
          </div>

          <form
            onSubmit={(e) => {
              e.preventDefault();
              if (tokenName.trim()) createToken.mutate();
            }}
            className="mb-5 flex flex-wrap gap-2"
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
              className="rounded-lg border border-zinc-200 bg-transparent px-3 py-1.5 text-xs outline-none dark:border-zinc-800 dark:bg-zinc-900"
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
            <div className="mb-5 flex items-center justify-between gap-3 rounded-lg border border-amber-300/70 bg-amber-50/70 px-3.5 py-2.5 text-xs dark:border-amber-800/60 dark:bg-amber-950/30">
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
            {(tokensQuery.data ?? []).map((tok: TokenDTO) => (
              <div key={tok.id} className="flex items-center justify-between py-2.5 text-xs">
                <div className="flex items-center gap-3">
                  <span className="font-medium text-zinc-900 dark:text-zinc-100">{tok.name}</span>
                  <code className="font-mono text-zinc-500">{tok.token_prefix}…</code>
                  <span className="rounded bg-zinc-100 px-1.5 py-0.5 font-mono text-[11px] text-zinc-600 dark:bg-zinc-800 dark:text-zinc-300">
                    {tok.scope}
                  </span>
                  {tok.revoked_at && (
                    <span className="text-[11px] text-zinc-400 line-through">已吊销</span>
                  )}
                </div>
                {!tok.revoked_at && (
                  <button
                    type="button"
                    onClick={() => revokeToken.mutate(tok.id)}
                    className="inline-flex items-center gap-1 rounded-md px-2 py-1 text-zinc-500 transition hover:bg-zinc-100 hover:text-red-600 dark:hover:bg-zinc-800 dark:hover:text-red-400"
                  >
                    <Trash2 className="h-3.5 w-3.5" />
                    吊销
                  </button>
                )}
              </div>
            ))}
            {tokensQuery.data?.length === 0 && (
              <p className="py-4 text-center text-xs text-zinc-400">暂无已签发的 API Token</p>
            )}
          </div>
        </section>
      </main>
    </div>
  );
}

export function App() {
  const qc = useQueryClient();
  const meQuery = useQuery({
    queryKey: ["me"],
    queryFn: async () => {
      const { data, error } = await api.GET("/api/v1/auth/me");
      if (error || !data) return null;
      return data;
    },
  });

  if (meQuery.isPending) {
    return (
      <div className="flex min-h-screen items-center justify-center text-xs text-zinc-400">
        Loading…
      </div>
    );
  }

  if (!meQuery.data) {
    return (
      <LoginView
        onSuccess={(me) => {
          qc.setQueryData(["me"], me);
        }}
      />
    );
  }

  return (
    <SecurityDashboard
      me={meQuery.data}
      onLogout={() => {
        qc.setQueryData(["me"], null);
        void qc.removeQueries({ queryKey: ["tokens"] });
      }}
    />
  );
}
