import { useCallback, useEffect, useState } from "react";
import type { ThemePref } from "./types";

const STORAGE_KEY = "mh_theme";

export function readStoredTheme(): ThemePref {
  try {
    if (typeof window === "undefined" || typeof window.localStorage?.getItem !== "function") {
      return "system";
    }
    const raw = window.localStorage.getItem(STORAGE_KEY);
    if (raw === "light" || raw === "dark" || raw === "system") {
      return raw;
    }
  } catch {
    // ignore storage errors in restricted environments
  }
  return "system";
}

export function applyThemeClass(pref: ThemePref): void {
  const prefersDark =
    typeof window !== "undefined" &&
    typeof window.matchMedia === "function" &&
    window.matchMedia("(prefers-color-scheme: dark)").matches;
  const isDark = pref === "dark" || (pref === "system" && prefersDark);
  document.documentElement.classList.toggle("dark", isDark);
}

export function useThemePreference(serverTheme?: ThemePref) {
  const [localOverride, setLocalOverride] = useState<ThemePref | null>(null);
  const theme: ThemePref = localOverride ?? serverTheme ?? readStoredTheme();

  useEffect(() => {
    applyThemeClass(theme);
    try {
      if (typeof window !== "undefined" && typeof window.localStorage?.setItem === "function") {
        window.localStorage.setItem(STORAGE_KEY, theme);
      }
    } catch {
      // ignore
    }
    if (theme !== "system" || typeof window.matchMedia !== "function") {
      return;
    }
    const mq = window.matchMedia("(prefers-color-scheme: dark)");
    const listener = () => applyThemeClass("system");
    mq.addEventListener("change", listener);
    return () => mq.removeEventListener("change", listener);
  }, [theme]);

  const setTheme = useCallback((next: ThemePref) => {
    setLocalOverride(next);
  }, []);

  return { theme, setTheme };
}
