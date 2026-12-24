import createClient from "openapi-fetch";
import type { paths } from "./generated/schema";

export const api = createClient<paths>({
  baseUrl:
    typeof window !== "undefined" && window.location?.origin && window.location.origin !== "null"
      ? window.location.origin
      : "",
  credentials: "include",
  fetch: (request: Request) => globalThis.fetch(request),
});

export function extractErrorDetail(err: unknown, fallback = "请求失败，请稍后重试"): string {
  if (!err) return fallback;
  if (typeof err === "string") return err;
  if (typeof err === "object") {
    const obj = err as Record<string, unknown>;
    if (typeof obj.detail === "string" && obj.detail.trim()) {
      return obj.detail;
    }
    if (Array.isArray(obj.errors) && obj.errors.length > 0) {
      const first = obj.errors[0] as Record<string, unknown> | undefined;
      if (first && typeof first.message === "string" && first.message.trim()) {
        return first.location ? `${String(first.location)}: ${first.message}` : first.message;
      }
    }
    if (typeof obj.title === "string" && obj.title.trim()) {
      return obj.title;
    }
    if (typeof obj.message === "string" && obj.message.trim()) {
      return obj.message;
    }
  }
  return fallback;
}

export async function downloadAuthenticatedFile(url: string, fallbackFilename: string): Promise<void> {
  const res = await fetch(url, { credentials: "include" });
  if (!res.ok) {
    let detail = `HTTP ${res.status}`;
    try {
      const parsed = (await res.json()) as Record<string, unknown>;
      detail = extractErrorDetail(parsed, detail);
    } catch {
      // ignore non-JSON error body
    }
    throw new Error(detail);
  }
  const disposition = res.headers.get("Content-Disposition") ?? "";
  const match = /filename="([^"]+)"/i.exec(disposition);
  const filename = match?.[1] || fallbackFilename;
  const blob = await res.blob();
  const objectUrl = URL.createObjectURL(blob);
  try {
    const a = document.createElement("a");
    a.href = objectUrl;
    a.download = filename;
    document.body.appendChild(a);
    a.click();
    a.remove();
  } finally {
    URL.revokeObjectURL(objectUrl);
  }
}
