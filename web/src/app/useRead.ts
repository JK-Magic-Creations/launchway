import { useEffect, useState } from "react";
import { ApiError } from "../api/http.ts";

/** The state of a read from the server. */
type Read<T> =
  | { readonly state: "loading" }
  | { readonly state: "done"; readonly value: T }
  | { readonly state: "failed"; readonly error: ApiError };

/** useRead reads once when the component appears (to read again, the caller draws it anew with another key); a read that is
 * no longer wanted is stopped. An error that is not an ApiError is not the server's answer: it is thrown on, to the error boundary. */
export function useRead<T>(load: (signal: AbortSignal) => Promise<T>): Read<T> {
  const [read, setRead] = useState<Read<T>>({ state: "loading" });
  const [thrown, setThrown] = useState<unknown>(null);
  if (thrown !== null) {
    throw thrown;
  }
  useEffect(() => {
    const stop = new AbortController();
    setRead({ state: "loading" });
    load(stop.signal).then(
      (value) => {
        if (!stop.signal.aborted) {
          setRead({ state: "done", value });
        }
      },
      (err: unknown) => {
        if (stop.signal.aborted) {
          return;
        }
        if (err instanceof ApiError) {
          setRead({ state: "failed", error: err });
        } else {
          setThrown(err);
        }
      },
    );
    return () => stop.abort();
  }, [load]);
  return read;
}
