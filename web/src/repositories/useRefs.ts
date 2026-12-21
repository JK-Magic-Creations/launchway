import { useCallback, useEffect, useState } from "react";
import { useKeyset } from "../app/useKeyset.ts";
import type { CodeSource } from "./source.ts";

/** useDebounced gives a value once it has stopped changing for a moment, so that typing does not ask the server for each letter. */
export function useDebounced(value: string, ms = 250): string {
  const [held, setHeld] = useState(value);
  useEffect(() => {
    const timer = window.setTimeout(() => setHeld(value), ms);
    return () => window.clearTimeout(timer);
  }, [value, ms]);
  return held;
}

/** useRefs reads the branches or the tags of the repository, a page at a time, those whose name holds q. */
export function useRefs(source: CodeSource, kind: "branch" | "tag", q: string, limit = 50) {
  const load = useCallback(
    (cursor: string | undefined, signal: AbortSignal) => source.refs({ kind, q, limit }, cursor, signal),
    [source, kind, q, limit],
  );
  return useKeyset(load);
}
