import { createContext, useContext, useSyncExternalStore } from "react";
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

/** useQuery returns the query of the address shown now, and follows every change to it. */
export function useQuery(): URLSearchParams {
  return new URLSearchParams(useSyncExternalStore(subscribe, () => window.location.search));
}

/** useQueryString returns the query string of the address as text, and follows every change to it: the same text from one
 * drawing to the next until the address changes, so what a page works out from it is worked out once. */
export function useQueryString(): string {
  return useSyncExternalStore(subscribe, () => window.location.search);
}

/** The parts of the address that the shown page's pattern names, given by the frame. */
export const Params = createContext<Readonly<Record<string, string>>>({});

/** useParam returns the part of the address the page's pattern names :name. A page asks only for a part its own pattern has. */
export function useParam(name: string): string {
  const value = useContext(Params)[name];
  if (value === undefined) {
    throw new Error(`the address of this page has no part :${name}`);
  }
  return value;
}
