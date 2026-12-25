import type { ViewMode } from "./types";

export const WORKBENCH_VIEW_MODE_STORAGE_KEY = "mh_workbench_view_mode";

export function readStoredViewMode(): ViewMode {
  try {
    if (typeof window === "undefined" || typeof window.localStorage?.getItem !== "function") {
      return "list";
    }
    const raw = window.localStorage.getItem(WORKBENCH_VIEW_MODE_STORAGE_KEY);
    if (raw === "list" || raw === "card" || raw === "table") {
      return raw;
    }
  } catch {
    // ignore storage errors in restricted environments
  }
  return "list";
}

export function writeStoredViewMode(mode: ViewMode): void {
  try {
    if (typeof window !== "undefined" && typeof window.localStorage?.setItem === "function") {
      window.localStorage.setItem(WORKBENCH_VIEW_MODE_STORAGE_KEY, mode);
    }
  } catch {
    // ignore storage errors in restricted environments
  }
}
