import { RunBars } from "../kit/Charts.tsx";
import { Pill } from "../kit/Pill.tsx";
import { Light, type LightState } from "../kit/Runway.tsx";
import type { PipelineRow, Result } from "./model.ts";

export const resultWords: Readonly<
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
  return (
    <Pill tone={resultWords[status].tone}>
      <Light state={lights[status]} />
      {resultWords[status].words}
    </Pill>
  );
}

export const lights: Readonly<Record<Result, LightState>> = {
  passed: "ok",
  failed: "failed",
  running: "running",
  queued: "waiting",
  waiting: "hold",
  canceled: "skipped",
};

/** Strip shows the last runs of a pipeline, oldest first, so the newest is on the right: a taller bar took longer. */
export function Strip({ runs }: { readonly runs: PipelineRow["strip"] }) {
  return (
    <RunBars
      runs={runs.map((r, n) => ({
        id: `run-${n}`,
        state: lights[r.result],
        words: resultWords[r.result].words,
        seconds: r.seconds,
      }))}
    />
  );
}
