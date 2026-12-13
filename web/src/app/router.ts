import { useSyncExternalStore } from "react";
import { navigationEvent } from "../kit/Link.tsx";

function subscribe(onChange: () => void): () => void {
  window.addEventListener("popstate", onChange);
  window.addEventListener(navigationEvent, onChange);
  return () => {
    window.removeEventListener("popstate", onChange);
    window.removeEventListener(navigationEvent, onChange);
  };
}

/** usePath returns the address of the page shown now, without a trailing slash, and follows every change to it. */
export function usePath(): string {
  const path = useSyncExternalStore(subscribe, () => window.location.pathname);
  return path.length > 1 && path.endsWith("/") ? path.slice(0, -1) : path;
}
