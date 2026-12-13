import { useCallback, useEffect, useRef, useState } from "react";

/** An action a page runs on a person's request: whether it runs now, and what stopped it last. */
type Action = {
  readonly busy: boolean;
  /** What the last run threw: the server's refusal, a passkey ceremony that stopped, a step-up that was closed. A page shows
   * it with Failure, which throws on anything it cannot explain. */
  readonly error: unknown;
  /** run starts the work with a signal that stops when the page leaves; a run that starts stops the one before. */
  readonly run: (work: (signal: AbortSignal) => Promise<void>) => Promise<void>;
  readonly clear: () => void;
};

/** useAction runs one change at a time for a page, and keeps whether it runs and why it failed. Work that the page's leaving
 * stopped is neither shown nor kept. */
export function useAction(): Action {
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<unknown>(null);
  const stop = useRef<AbortController | null>(null);
  useEffect(() => () => stop.current?.abort(), []);

  const run = useCallback(async (work: (signal: AbortSignal) => Promise<void>) => {
    stop.current?.abort();
    const controller = new AbortController();
    stop.current = controller;
    setBusy(true);
    setError(null);
    try {
      await work(controller.signal);
    } catch (err) {
      if (!controller.signal.aborted) {
        setError(err);
      }
    } finally {
      if (!controller.signal.aborted) {
        setBusy(false);
      }
    }
  }, []);
  const clear = useCallback(() => setError(null), []);
  return { busy, error, run, clear };
}
