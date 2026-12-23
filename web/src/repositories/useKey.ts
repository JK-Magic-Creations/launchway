import { useRef } from "react";

/** One key names one request: the same words sent again open one pull request, and changed words are a new request. */
export function useKey(body: unknown): string {
  const held = useRef<{ readonly of: string; readonly key: string } | null>(null);
  const of = JSON.stringify(body);
  if (held.current?.of !== of) {
    held.current = { of, key: crypto.randomUUID() };
  }
  return held.current.key;
}
