import { useEffect, useRef, useState } from "react";
import { ApiError } from "../api/http.ts";

/** How often the page asks again while something runs, in milliseconds: calm, not a stream. */
export const stepsEvery = 5000;
export const logEvery = 3000;
/** How often a list of runs or of pipelines is read again while its page is open. */
export const listEvery = 15_000;

/** The onFail of a refresh whose failure changes nothing on the page. */
export function keepShown() {
  // What is shown stays, and the read is tried again, later each time.
}
/** A catch-up read, while more of a log is already there to read: soon, but never in a tight loop. */
export const catchUp = 250;
/** The longest wait after answers that did not come. */
const longest = 60_000;

/** What one round of polling decides: ask again after this many milliseconds, or stop. */
export type Next = number | "stop";

/** waitAfter is how long to wait after a round the server answered with a refusal: what it asks for (Retry-After), else twice the last
 * wait; never less than the first interval (a Retry-After of 0, or one that is not a number of seconds, must not make a tight loop)
 * and never more than a minute. */
function waitAfter(err: ApiError, last: number, first: number): number {
  const asked = err.retryAfter === null ? Math.max(last, first) * 2 : err.retryAfter * 1000;
  return Math.min(Math.max(asked, first), longest);
}

type Loop = {
  readonly stop: () => void;
  /** The tab is shown again: a round that was held back goes now. */
  readonly shown: () => void;
};

/** startLoop runs rounds one after another, the first after first milliseconds. A round does not start while the tab is hidden: it
 * waits until the tab is shown. Nothing runs after stop. */
function startLoop(
  run: (signal: AbortSignal) => Promise<Next>,
  first: number,
  report: (error: ApiError | null) => void,
  fail: (err: unknown) => void,
): Loop {
  const stop = new AbortController();
  let timer: number | undefined;
  let parked = false;
  let wait = first;
  const later = (ms: number) => {
    timer = window.setTimeout(() => void go(), ms);
  };
  const go = async () => {
    if (document.hidden) {
      parked = true;
      return;
    }
    try {
      const next = await run(stop.signal);
      if (!stop.signal.aborted) {
        report(null);
        if (next !== "stop") {
          wait = Math.max(next, 0);
          later(wait);
        }
      }
    } catch (err) {
      if (stop.signal.aborted) {
        return;
      }
      if (!(err instanceof ApiError)) {
        fail(err);
        return;
      }
      report(err);
      wait = waitAfter(err, wait, first);
      later(wait);
    }
  };
  later(first);
  return {
    stop: () => {
      stop.abort();
      window.clearTimeout(timer);
    },
    shown: () => {
      if (parked) {
        parked = false;
        void go();
      }
    },
  };
}

/** usePoller runs a read now and again while active: after each round it waits what the round says, and stops when the round says so.
 * It pauses while the tab is hidden (a round in flight is let finish, and the next waits until the tab is shown), stops when the
 * component goes, and ends the read in flight. A round that fails with an answer from the server waits what the server asks for
 * (Retry-After), else twice as long as the last wait, up to a minute, and tells the page through onFail; one that succeeds tells it
 * with onFail(null). An error that is not the server's answer is thrown on, to the error boundary. */
export function usePoller(
  round: (signal: AbortSignal) => Promise<Next>,
  active: boolean,
  first: number,
  onFail: (error: ApiError | null) => void,
): void {
  const [thrown, setThrown] = useState<unknown>(null);
  if (thrown !== null) {
    throw thrown;
  }
  // The latest of what the page gave, so that a render does not restart the loop.
  const latest = useRef({ round, onFail });
  latest.current = { round, onFail };
  useEffect(() => {
    if (!active) {
      return undefined;
    }
    const loop = startLoop(
      (signal) => latest.current.round(signal),
      first,
      (error) => latest.current.onFail(error),
      setThrown,
    );
    const shown = () => {
      if (!document.hidden) {
        loop.shown();
      }
    };
    document.addEventListener("visibilitychange", shown);
    return () => {
      loop.stop();
      document.removeEventListener("visibilitychange", shown);
    };
  }, [active, first]);
}
