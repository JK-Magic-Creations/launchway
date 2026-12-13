import { useCallback, useEffect, useRef, useState } from "react";
import { ApiError } from "../api/http.ts";

/** A page of a list as the server answers it: the items, and the cursor of the next page, left out on the last. */
type Page<T> = { readonly items: readonly T[]; readonly next?: string | undefined };

/** A list read a page at a time. */
type Keyset<T> =
  | { readonly state: "loading" }
  | { readonly state: "failed"; readonly error: ApiError }
  | {
      readonly state: "done";
      readonly items: readonly T[];
      /** Whether the server has more after these. */
      readonly more: boolean;
      /** A next page is being read. */
      readonly reading: boolean;
      /** Why the last next page was not read. */
      readonly failed: ApiError | null;
      /** readMore reads the next page and adds it to the items. */
      readonly readMore: () => void;
    };

/** The rows read, with the reader they were read with: a cursor belongs to the list it came from. */
type Held<T> = {
  readonly items: readonly T[];
  readonly next: string | undefined;
  readonly from: (cursor: string | undefined, signal: AbortSignal) => Promise<Page<T>>;
};

/** useKeyset reads the first page of a list when the component appears, and each next page when asked, with the cursor the page
 * before gave: never an offset, so a list that changes meanwhile neither repeats nor skips an item. To read from the start again,
 * the caller draws it anew with another key. An error that is not an ApiError is thrown on, to the error boundary. */
export function useKeyset<T>(load: (cursor: string | undefined, signal: AbortSignal) => Promise<Page<T>>): Keyset<T> {
  const [held, setHeld] = useState<Held<T> | null>(null);
  const [error, setError] = useState<ApiError | null>(null);
  const [reading, setReading] = useState(false);
  const [failed, setFailed] = useState<ApiError | null>(null);
  const [thrown, setThrown] = useState<unknown>(null);
  const stop = useRef<AbortController | null>(null);
  if (thrown !== null) {
    throw thrown;
  }

  // refused keeps why a page was not read: the first page's failure replaces the list, a next page's is shown under it.
  const refused = useCallback((err: unknown, first: boolean) => {
    if (!(err instanceof ApiError)) {
      setThrown(err);
    } else if (first) {
      setError(err);
    } else {
      setFailed(err);
    }
  }, []);

  const read = useCallback(
    async (cursor: string | undefined, before: readonly T[]) => {
      stop.current?.abort();
      const controller = new AbortController();
      stop.current = controller;
      try {
        const page = await load(cursor, controller.signal);
        if (!controller.signal.aborted) {
          setHeld({ items: [...before, ...page.items], next: page.next, from: load });
          setFailed(null);
        }
      } catch (err) {
        if (!controller.signal.aborted) {
          refused(err, cursor === undefined);
        }
      } finally {
        if (!controller.signal.aborted) {
          setReading(false);
        }
      }
    },
    [load, refused],
  );

  useEffect(() => {
    setError(null);
    setFailed(null);
    setReading(false);
    void read(undefined, []);
    return () => stop.current?.abort();
  }, [read]);

  if (error !== null) {
    return { state: "failed", error };
  }
  // Rows read with another reader, as before a filter changed, are never shown nor continued: the list reads from the start.
  if (held === null || held.from !== load) {
    return { state: "loading" };
  }
  return {
    state: "done",
    items: held.items,
    more: held.next !== undefined,
    reading,
    failed,
    readMore: () => {
      if (held.next !== undefined && !reading) {
        setReading(true);
        void read(held.next, held.items);
      }
    },
  };
}
