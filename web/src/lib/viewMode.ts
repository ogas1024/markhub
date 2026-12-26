import type { ViewMode } from "./types";

export const WORKBENCH_VIEW_MODE_STORAGE_KEY = "mh_workbench_view_mode";
export const WORKBENCH_PAGE_SIZE_STORAGE_KEY = "mh_workbench_page_size";

export const PAGE_SIZE_OPTIONS = [20, 50, 100, 200] as const;
export type PageSizeOption = (typeof PAGE_SIZE_OPTIONS)[number];
export const DEFAULT_PAGE_SIZE: PageSizeOption = 50;

export function readStoredPageSize(): PageSizeOption {
  try {
    if (typeof window === "undefined" || typeof window.localStorage?.getItem !== "function") {
      return DEFAULT_PAGE_SIZE;
    }
    const raw = window.localStorage.getItem(WORKBENCH_PAGE_SIZE_STORAGE_KEY);
    const parsed = raw ? Number(raw) : NaN;
    if (PAGE_SIZE_OPTIONS.includes(parsed as PageSizeOption)) {
      return parsed as PageSizeOption;
    }
  } catch {
    // ignore storage errors in restricted environments
  }
  return DEFAULT_PAGE_SIZE;
}

export function writeStoredPageSize(size: PageSizeOption): void {
  try {
    if (typeof window !== "undefined" && typeof window.localStorage?.setItem === "function") {
      window.localStorage.setItem(WORKBENCH_PAGE_SIZE_STORAGE_KEY, String(size));
    }
  } catch {
    // ignore storage errors in restricted environments
  }
}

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
