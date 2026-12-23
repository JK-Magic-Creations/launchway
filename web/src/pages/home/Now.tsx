import { useCallback } from "react";
import type { Schemas } from "../../api/contract.gen.ts";
import { useRead } from "../../app/useRead.ts";
import { Link } from "../../kit/Link.tsx";
import { type ListRow, RowList } from "../../kit/RowList.tsx";
import { StepStrip } from "../../kit/StepStrip.tsx";
import { Time } from "../../kit/Time.tsx";
import { pipelinesAddress, runAddress } from "../../pipelines/addresses.ts";
import { stepWords } from "../../pipelines/words.ts";
import { Name } from "../../repositories/Name.tsx";
import { type Now, readSteps } from "./data.ts";

type Step = Schemas["FlightStep"];

/** The most lines shown, and the most of them whose steps are read: each read is one request (WD-71). */
const mostRows = 4;
const mostStepReads = 3;

const lights = {
  pending: "waiting",
  queued: "waiting",
  claimed: "running",
  running: "running",
  succeeded: "ok",
  failed: "failed",
  skipped: "skipped",
  canceled: "skipped",
} as const;

/** useSteps reads the steps of the first runs shown. A run whose steps cannot be read says what it can without them. */
function useSteps(slug: string, runs: string): ReadonlyMap<string, readonly Step[]> {
  const read = useRead(
    useCallback(
      async (signal: AbortSignal) =>
        new Map(
          await Promise.all(
            (runs === "" ? [] : runs.split(" ")).map(
              async (id) => [id, await readSteps(slug, id, signal).catch(() => [])] as const,
            ),
          ),
        ),
      [slug, runs],
    ),
  );
  return read.state === "done" ? read.value : new Map();
}

function failedAt(steps: readonly Step[]) {
  const step = steps.find((s) => s.status === "failed");
  if (step === undefined) {
    return "The run failed";
  }
  return (
    <>
      <Name>{step.step}</Name> failed{step.exit_code === undefined ? "" : ` with exit code ${step.exit_code}`}
    </>
  );
}

function runningAt(steps: readonly Step[]) {
  const at = steps.findIndex((s) => s.status === "running" || s.status === "claimed");
  const step = steps[at];
  if (step === undefined) {
    return "Running";
  }
  return (
    <>
      Step {at + 1} of {steps.length}, <Name>{step.step}</Name>
    </>
  );
}

function waitingFor(now: Now) {
  if (now.run.waits === "git_unconfirmed") {
    return "The Git server has not confirmed its commit yet";
  }
  if (now.run.waits === "older_stopping") {
    return "Waiting for an older run to stop";
  }
  return now.run.waits === "no_station" ? "No Station can take it yet" : "A Station has not read its pipeline file yet";
}

const kinds = {
  failing: { light: "failed", says: "failed", go: "See why" },
  queued: { light: "waiting", says: "is waiting to start", go: "Watch" },
  running: { light: "running", says: "is running", go: "Watch" },
} as const;

function lineOf(now: Now, steps: readonly Step[], first: boolean): ListRow {
  const { run } = now;
  const kind = kinds[now.state];
  const what = now.state === "failing" ? failedAt(steps) : now.state === "running" ? runningAt(steps) : waitingFor(now);
  return {
    id: run.id,
    light: kind.light,
    title: `${run.pipeline} ${kind.says}`,
    detail: (
      <>
        {what}, run {run.number} on <Name>{run.ref}</Name>, <Time at={run.createdAt} relative={true} />
      </>
    ),
    ...(steps.length === 0
      ? {}
      : {
          aside: (
            <StepStrip
              steps={steps.map((s) => ({
                id: s.id,
                state: lights[s.status],
                words: `${s.step}: ${stepWords[s.status]}`,
              }))}
            />
          ),
        }),
    end: <span className={first ? "button primary" : "button secondary"}>{kind.go}</span>,
    to: runAddress(run.pipeline, run.number, run.id),
  };
}

/** NowList is the pipelines that need a person or are at work, those that failed first. */
export function NowList({ slug, now }: { readonly slug: string; readonly now: readonly Now[] }) {
  const shown = now.slice(0, mostRows);
  const steps = useSteps(
    slug,
    shown
      .slice(0, mostStepReads)
      .map((n) => n.run.id)
      .join(" "),
  );
  return (
    <>
      <RowList
        label="Pipelines that are failing, waiting or running"
        rows={shown.map((n, i) => lineOf(n, steps.get(n.run.id) ?? [], i === 0 && n.state === "failing"))}
      />
      {now.length > shown.length ? (
        <p className="muted">
          <Link to={pipelinesAddress}>{`${now.length - shown.length} more`}</Link>
        </p>
      ) : null}
    </>
  );
}
