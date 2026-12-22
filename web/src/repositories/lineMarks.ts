// The lines a file's address points at: #L5, or #L5-L12 for a stretch.

import { useSyncExternalStore } from "react";
import { navigationEvent } from "../kit/Link.tsx";

export type Marked = { readonly from: number; readonly to: number } | null;

/** markedIn reads the lines of an address's fragment, or null when it names none. */
export function markedIn(hash: string): Marked {
  const m = /^#L(\d{1,7})(?:-L(\d{1,7}))?$/.exec(hash);
  if (m === null) {
    return null;
  }
  const a = Number(m[1]);
  const b = m[2] === undefined ? a : Number(m[2]);
  return { from: Math.min(a, b), to: Math.max(a, b) };
}

const events = ["hashchange", "popstate", navigationEvent];

function subscribe(onChange: () => void): () => void {
  for (const e of events) {
    window.addEventListener(e, onChange);
  }
  return () => {
    for (const e of events) {
      window.removeEventListener(e, onChange);
    }
  };
}

/** useHash is the fragment of the address shown, followed as it changes. */
export function useHash(): string {
  return useSyncExternalStore(subscribe, () => window.location.hash);
}
