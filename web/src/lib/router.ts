import { useCallback, useEffect, useState } from "react";

export type AppRoute =
  | { page: "workbench" }
  | { page: "plans" }
  | { page: "plan_detail"; planId: string }
  | { page: "snapshots"; snapshotId?: string }
  | { page: "imports" }
  | { page: "settings"; tab?: string };

export function parseRoute(pathname: string): AppRoute {
  const clean = pathname.replace(/\/+$/, "") || "/";
  if (clean === "/plans") {
    return { page: "plans" };
  }
  if (clean.startsWith("/plans/")) {
    const planId = decodeURIComponent(clean.slice("/plans/".length));
    if (planId) {
      return { page: "plan_detail", planId };
    }
  }
  if (clean === "/snapshots") {
    return { page: "snapshots" };
  }
  if (clean.startsWith("/snapshots/")) {
    const snapshotId = decodeURIComponent(clean.slice("/snapshots/".length));
    return { page: "snapshots", snapshotId: snapshotId || undefined };
  }
  if (clean === "/imports") {
    return { page: "imports" };
  }
  if (clean === "/settings") {
    return { page: "settings" };
  }
  if (clean.startsWith("/settings/")) {
    const tab = decodeURIComponent(clean.slice("/settings/".length));
    return { page: "settings", tab: tab || undefined };
  }
  return { page: "workbench" };
}

export function useRouter() {
  const [pathname, setPathname] = useState<string>(() => window.location.pathname || "/");

  useEffect(() => {
    const onPop = () => {
      setPathname(window.location.pathname || "/");
    };
    window.addEventListener("popstate", onPop);
    return () => window.removeEventListener("popstate", onPop);
  }, []);

  const navigate = useCallback((to: string, replace = false) => {
    const target = to.startsWith("/") ? to : `/${to}`;
    if (window.location.pathname === target) return;
    if (replace) {
      window.history.replaceState({}, "", target);
    } else {
      window.history.pushState({}, "", target);
    }
    setPathname(target);
  }, []);

  return {
    pathname,
    route: parseRoute(pathname),
    navigate,
  };
}
