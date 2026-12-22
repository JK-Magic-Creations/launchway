import { useCallback, useState } from "react";
import { useMemberId } from "../../access/memberSession.ts";
import type { ApiError } from "../../api/http.ts";
import { useRead } from "../../app/useRead.ts";
import { refused } from "./data.ts";

/** What a card shows of its read: it is being read, it was left out, it failed (with a way to try again), or it has its value. */
export type Section<T> =
  | { readonly state: "loading" }
  | { readonly state: "left-out" }
  | { readonly state: "failed"; readonly error: ApiError; readonly retry: () => void }
  | { readonly state: "done"; readonly value: T };

const lifetime = 30_000;
const shared = new Map<string, { readonly at: number; readonly promise: Promise<unknown> }>();

/** cached makes one read serve every card that asks for it within half a minute: Home and Learn read the same
 * things, and each reads them once. The read is not tied to the card that asked first, so that card leaving does not stop it for the
 * others; one that failed is forgotten at once. */
function cached<T>(key: string, run: (signal: AbortSignal) => Promise<T>): Promise<T> {
  const now = Date.now();
  const held = shared.get(key);
  if (held !== undefined && now - held.at < lifetime) {
    return held.promise as Promise<T>;
  }
  const promise = run(new AbortController().signal);
  shared.set(key, { at: now, promise });
  promise.catch(() => shared.delete(key));
  return promise;
}

/** useSection reads for a card, under a name that shares the read with the others that use the same name. A read the person may not
 * make leaves the card out; any other failure is shown in it, with a retry that reads again. */
export function useSection<T>(
  slug: string,
  name: string,
  load: (slug: string, signal: AbortSignal) => Promise<T>,
): Section<T> {
  const [round, setRound] = useState(0);
  const member = useMemberId();
  // What one person read is not another's: two members of an Organization do not share a read, such as that of their own keys.
  const key = `${slug}/${member}/${name}`;
  const read = useRead(
    useCallback(
      (signal: AbortSignal) => {
        // A round after the first is a retry: it reads afresh, and the one that failed is not served again.
        if (round > 0) {
          shared.delete(key);
        }
        return cached(key, (own) => load(slug, own)).then((v) => {
          if (signal.aborted) {
            throw new DOMException("stopped", "AbortError");
          }
          return v;
        });
      },
      [slug, key, load, round],
    ),
  );
  if (read.state === "failed") {
    return refused(read.error)
      ? { state: "left-out" }
      : { state: "failed", error: read.error, retry: () => setRound(round + 1) };
  }
  return read;
}
