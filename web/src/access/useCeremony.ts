import { useCallback, useEffect, useRef, useState } from "react";
import type { Step } from "../webauthn/ceremony.ts";

/** A ceremony that stopped: what stopped it, and the step it had reached, which says what the refusal means. */
type Stopped = { readonly error: unknown; readonly at: Step };

/** A passkey ceremony a page runs: the step it is at, and why it stopped last. */
type Ceremony = {
  readonly step: Step | null;
  readonly stopped: Stopped | null;
  /** run runs the ceremony with the step to report and a signal that stops when the page leaves, and says whether it ended. */
  readonly run: (work: (step: (s: Step) => void, signal: AbortSignal) => Promise<void>) => Promise<boolean>;
  /** stop forgets why the last one stopped. */
  readonly clear: () => void;
};

/** useCeremony runs one passkey ceremony at a time for a page. A ceremony the page's leaving stopped is not shown. */
export function useCeremony(): Ceremony {
  const [step, setStep] = useState<Step | null>(null);
  const [stopped, setStopped] = useState<Stopped | null>(null);
  const stop = useRef<AbortController | null>(null);
  useEffect(() => () => stop.current?.abort(), []);

  const run = useCallback(async (work: (step: (s: Step) => void, signal: AbortSignal) => Promise<void>) => {
    stop.current?.abort();
    const controller = new AbortController();
    stop.current = controller;
    let reached: Step = "starting";
    setStopped(null);
    try {
      await work((s) => {
        reached = s;
        setStep(s);
      }, controller.signal);
      return true;
    } catch (err) {
      if (!controller.signal.aborted) {
        setStopped({ error: err, at: reached });
      }
      return false;
    } finally {
      if (!controller.signal.aborted) {
        setStep(null);
      }
    }
  }, []);
  const clear = useCallback(() => setStopped(null), []);
  return { step, stopped, run, clear };
}
