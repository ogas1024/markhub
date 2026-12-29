import { useCallback, useEffect, useEffectEvent, useState } from "react";

export type AppRoute =
  | { page: "workbench" }
  | { page: "start" }
  | { page: "share" }
  | { page: "plans" }
  | { page: "plan_detail"; planId: string }
  | { page: "snapshots"; snapshotId?: string }
  | { page: "imports" }
  | { page: "settings"; tab?: string };

export function parseRoute(pathname: string): AppRoute {
  const clean = pathname.replace(/\/+$/, "") || "/";
  if (clean === "/start") {
    return { page: "start" };
  }
  if (clean === "/share") {
    return { page: "share" };
  }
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

export function useRouter(beforePop?: (proceed: () => void) => Promise<boolean>) {
  const [locationState, setLocationState] = useState<{ pathname: string; search: string }>(() => ({
    pathname: window.location.pathname || "/",
    search: window.location.search || "",
  }));

  const handlePop = useEffectEvent(async () => {
    const { pathname, search } = window.location;
    const proceed = () => setLocationState({ pathname, search });
    if (!beforePop) return proceed();
    // popstate fires after the browser has already changed the address.
    if (!(await beforePop(proceed)) && window.location.pathname === pathname && window.location.search === search) {
      window.history.pushState({}, "", locationState.pathname + locationState.search);
    }
  });

  useEffect(() => {
    const onPop = () => void handlePop();
    window.addEventListener("popstate", onPop);
    return () => window.removeEventListener("popstate", onPop);
  }, []);

  const navigate = useCallback((to: string, replace = false) => {
    const target = to.startsWith("/") ? to : `/${to}`;
    const qIdx = target.indexOf("?");
    const nextPathname = qIdx >= 0 ? target.slice(0, qIdx) || "/" : target;
    const nextSearch = qIdx >= 0 ? target.slice(qIdx) : "";
    if (window.location.pathname === nextPathname && window.location.search === nextSearch) {
      return;
    }
    if (replace) {
      window.history.replaceState({}, "", target);
    } else {
      window.history.pushState({}, "", target);
    }
    setLocationState({ pathname: nextPathname, search: nextSearch });
  }, []);

  return {
    pathname: locationState.pathname,
    search: locationState.search,
    route: parseRoute(locationState.pathname),
    navigate,
  };
}
