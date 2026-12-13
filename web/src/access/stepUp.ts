// Step-up: an operation that needs a recent passkey answers step_up_required, and the page asks the operator to use their passkey
// again, then repeats the request. Any code can ask for it; the frame shows the one dialog that answers, and requests made while
// it is open wait for the same answer.
import { useSyncExternalStore } from "react";

/** StepUpDeclined is a step-up the operator closed without using their passkey. Nothing was changed. */
export class StepUpDeclined extends Error {
  constructor() {
    super("the operator did not confirm with their passkey");
    this.name = "StepUpDeclined";
  }
}

type Waiting = { readonly done: Promise<void>; readonly settle: (confirmed: boolean) => void };

let waiting: Waiting | null = null;
let confirmedAt = Number.NEGATIVE_INFINITY;

/** A request that was already on its way when the operator confirmed may be answered step_up_required just after: it is sent
 * again without a second dialog. */
const fresh = 10_000;
const listeners = new Set<() => void>();

function changed(): void {
  for (const l of listeners) {
    l();
  }
}

function subscribe(onChange: () => void): () => void {
  listeners.add(onChange);
  return () => listeners.delete(onChange);
}

/** useStepUpAsked says whether a step-up is waiting for the operator. */
export function useStepUpAsked(): boolean {
  return useSyncExternalStore(subscribe, () => waiting !== null);
}

/** askStepUp asks the operator to use their passkey again. It resolves once they did, and rejects with StepUpDeclined when they
 * closed the dialog or the caller stopped waiting. */
export function askStepUp(signal?: AbortSignal): Promise<void> {
  if (waiting === null && Date.now() - confirmedAt < fresh) {
    return Promise.resolve();
  }
  if (waiting === null) {
    let settle: (confirmed: boolean) => void = () => undefined;
    const done = new Promise<void>((resolve, reject) => {
      settle = (confirmed) => (confirmed ? resolve() : reject(new StepUpDeclined()));
    });
    waiting = { done, settle };
    changed();
  }
  const { done } = waiting;
  if (signal === undefined) {
    return done;
  }
  return new Promise<void>((resolve, reject) => {
    const stop = () => reject(new StepUpDeclined());
    if (signal.aborted) {
      stop();
      return;
    }
    signal.addEventListener("abort", stop, { once: true });
    done.then(resolve, reject).finally(() => signal.removeEventListener("abort", stop));
  });
}

/** settleStepUp answers the waiting step-up: confirmed after a passkey proved who the operator is, or declined. */
export function settleStepUp(confirmed: boolean): void {
  const w = waiting;
  if (w === null) {
    return;
  }
  waiting = null;
  if (confirmed) {
    confirmedAt = Date.now();
  }
  w.settle(confirmed);
  changed();
}
