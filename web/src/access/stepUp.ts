// Step-up: an operation that needs a recent passkey answers step_up_required, and the page asks whoever made the call, the
// operator or the person signed in to an Organization, to use their passkey again, then repeats the request. Any code can ask for
// it; the frame shows the one dialog that answers, and requests made while it is open wait for the same answer.
import { useSyncExternalStore } from "react";
import type { Who } from "../app/define.ts";

/** StepUpDeclined is a step-up closed without using a passkey. Nothing was changed. */
export class StepUpDeclined extends Error {
  constructor() {
    super("the passkey was not used to confirm");
    this.name = "StepUpDeclined";
  }
}

type Waiting = {
  readonly who: Who;
  readonly done: Promise<void>;
  readonly settle: (confirmed: boolean) => void;
  /** The server's words, when a change asked for takes a passkey only: a provider's word would be refused again. */
  passkeyOnly: string | null;
};

let waiting: Waiting | null = null;
const confirmedAt: Record<Who, number> = { operator: Number.NEGATIVE_INFINITY, member: Number.NEGATIVE_INFINITY };

/** A request that was already on its way when the passkey was used may be answered step_up_required just after: it is sent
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

/** useStepUpFor says whose passkey the waiting step-up asks for, or null when none waits. */
export function useStepUpFor(): Who | null {
  return useSyncExternalStore(subscribe, () => waiting?.who ?? null);
}

/** usePasskeyOnly gives the server's words when what waits takes a passkey and nothing else, or null. */
export function usePasskeyOnly(): string | null {
  return useSyncExternalStore(subscribe, () => waiting?.passkeyOnly ?? null);
}

/** askStepUp asks for a passkey again: the operator's, or the signed-in person's. It resolves once it was used, and rejects with
 * StepUpDeclined when the dialog was closed or the caller stopped waiting. While one is asked, a second ask for the same kind of
 * account waits for the same answer; an ask for the other kind waits until it is answered, then opens its own. */
export function askStepUp(
  signal?: AbortSignal,
  who: Who = "operator",
  passkeyOnly: string | null = null,
): Promise<void> {
  const other = waiting;
  if (other !== null && other.who !== who) {
    // The passkey of one kind of account never confirms for the other: this ask waits for the one open, then asks its own.
    return other.done.then(
      () => askStepUp(signal, who, passkeyOnly),
      () => askStepUp(signal, who, passkeyOnly),
    );
  }
  if (waiting === null && Date.now() - confirmedAt[who] < fresh) {
    return Promise.resolve();
  }
  if (waiting === null) {
    let settle: (confirmed: boolean) => void = () => undefined;
    const done = new Promise<void>((resolve, reject) => {
      settle = (confirmed) => (confirmed ? resolve() : reject(new StepUpDeclined()));
    });
    waiting = { who, done, settle, passkeyOnly };
    changed();
  } else if (passkeyOnly !== null && waiting.passkeyOnly === null) {
    waiting.passkeyOnly = passkeyOnly;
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

/** settleStepUp answers the waiting step-up: confirmed after a passkey proved who is at the browser, or declined. */
export function settleStepUp(confirmed: boolean): void {
  const w = waiting;
  if (w === null) {
    return;
  }
  waiting = null;
  if (confirmed) {
    confirmedAt[w.who] = Date.now();
  }
  w.settle(confirmed);
  changed();
}
