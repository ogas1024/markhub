import { useState, type FormEvent } from "react";
import { useMutation } from "@tanstack/react-query";
import { Lock } from "lucide-react";
import { api, extractErrorDetail } from "../../api/client";
import type { Me } from "../../lib/types";

export function LoginView({
  onSuccess,
  notice,
}: {
  onSuccess: (me: Me) => void;
  notice?: string;
}) {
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

        {notice && (
          <p className="mb-4 rounded-lg border border-zinc-200 bg-zinc-50 px-3 py-2 text-xs text-zinc-600 dark:border-zinc-800 dark:bg-zinc-950 dark:text-zinc-400">
            {notice}
          </p>
        )}

        <form onSubmit={handleSubmit} className="space-y-4">
          <div>
            <label
              htmlFor="username"
              className="mb-1.5 block text-xs font-medium text-zinc-600 dark:text-zinc-400"
            >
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
            <label
              htmlFor="password"
              className="mb-1.5 block text-xs font-medium text-zinc-600 dark:text-zinc-400"
            >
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
              <label
                htmlFor="totp"
                className="mb-1.5 block text-xs font-medium text-zinc-600 dark:text-zinc-400"
              >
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
