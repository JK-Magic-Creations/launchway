import { Pill } from "../kit/Pill.tsx";
import type { Result } from "./model.ts";

const words: Readonly<
  Record<Result, { readonly words: string; readonly tone: "ok" | "bad" | "info" | "warn" | "neutral" }>
> = {
  passed: { words: "Passed", tone: "ok" },
  failed: { words: "Failed", tone: "bad" },
  running: { words: "Running", tone: "info" },
  queued: { words: "Queued", tone: "neutral" },
  waiting: { words: "Waiting", tone: "warn" },
  canceled: { words: "Canceled", tone: "neutral" },
};

export function ResultPill({ status }: { readonly status: Result }) {
  return <Pill tone={words[status].tone}>{words[status].words}</Pill>;
}

/** Strip shows the last runs, oldest first, so the newest is on the right. Each has its result in words for a screen reader and a
 * shape that differs from the others, so the color is never the only difference. */
export function Strip({ runs }: { readonly runs: readonly Result[] }) {
  const keyed = runs.map((status, n) => ({ status, id: `run-${n}` }));
  return (
    <ol className="strip" aria-label="Last runs, newest last">
      {keyed.map((r) => (
        <li key={r.id} className={`strip-item strip-${r.status}`}>
          <span className="visually-hidden">{words[r.status].words}</span>
        </li>
      ))}
    </ol>
  );
}
