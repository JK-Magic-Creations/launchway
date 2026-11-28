// Keeps a change of the dashboard a moment after it is made. What is waiting is the layout together with where it
// goes (the person's own Home or a role's default), so a change is never written to the wrong place; it is written at
// once when the person finishes, switches what they arrange, leaves the page or closes the tab.

export interface SaveJob<T> { layout: T; target: string; run: () => Promise<unknown>; failed: () => void }

const DELAY = 350;
let waiting: { job: SaveJob<unknown>; timer: number } | null = null;

/** Keeps a job in a moment; a newer job for the same place replaces it, one for another place goes first. */
export function queueSave<T>(job: SaveJob<T>): void {
  if (waiting && waiting.job.target !== job.target) flushSave();
  if (waiting) window.clearTimeout(waiting.timer);
  waiting = { job: job as SaveJob<unknown>, timer: window.setTimeout(flushSave, DELAY) };
}

/** Writes what is waiting, now. */
export function flushSave(): Promise<void> {
  if (!waiting) return Promise.resolve();
  const { job, timer } = waiting;
  waiting = null;
  window.clearTimeout(timer);
  return job.run().then(() => undefined, job.failed);
}

/** Whether a change is waiting to be written. */
export function savePending(): boolean { return waiting !== null; }
