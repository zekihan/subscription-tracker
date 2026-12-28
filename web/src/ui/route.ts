import { useSyncExternalStore } from "react";

export type Route =
  | { page: "home" | "costs" | "settings" | "payment-methods" }
  | { page: "history"; subscriptionId?: string }
  | { page: "subscription"; id: string };

const listeners = new Set<() => void>();

function subscribe(listener: () => void): () => void {
  listeners.add(listener);
  window.addEventListener("popstate", listener);
  return () => {
    listeners.delete(listener);
    window.removeEventListener("popstate", listener);
  };
}

export function parseRoute(path: string): Route {
  const [first, second] = path.split("/").filter(Boolean);
  if (first === "subscriptions" && second) return { page: "subscription", id: second };
  if (first === "history") return { page: "history", subscriptionId: second };
  if (first === "costs" || first === "settings" || first === "payment-methods") return { page: first };
  return { page: "home" };
}

function pathOf(route: Route): string {
  switch (route.page) {
    case "home": return "/";
    case "subscription": return `/subscriptions/${route.id}`;
    case "history": return route.subscriptionId ? `/history/${route.subscriptionId}` : "/history";
    default: return `/${route.page}`;
  }
}

export function navigate(route: Route, replace = false): void {
  const state = { inApp: true };
  if (replace) history.replaceState(state, "", pathOf(route));
  else history.pushState(state, "", pathOf(route));
  window.scrollTo(0, 0);
  for (const listener of listeners) listener();
}

/** Goes back within the app, or to a page of it when it was opened here. */
export function goBack(fallback: Route): void {
  if ((history.state as { inApp?: boolean } | null)?.inApp) history.back();
  else navigate(fallback, true);
}

export function useRoute(): Route {
  return parseRoute(useSyncExternalStore(subscribe, () => location.pathname));
}
