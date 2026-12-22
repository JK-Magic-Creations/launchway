import { useCallback, useState } from "react";
import type { useKeyset } from "../app/useKeyset.ts";
import { Button } from "../kit/Button.tsx";
import { Card } from "../kit/Card.tsx";
import { RunBars } from "../kit/Charts.tsx";
import { EmptyState } from "../kit/EmptyState.tsx";
import { FilterTabs } from "../kit/FilterTabs.tsx";
import { Link } from "../kit/Link.tsx";
import { Loading } from "../kit/Loading.tsx";
import { Stack } from "../kit/layout.tsx";
import { type ListRow, RowList } from "../kit/RowList.tsx";
import { SelectField } from "../kit/SelectField.tsx";
import { ShowMore } from "../kit/ShowMore.tsx";
import { Time } from "../kit/Time.tsx";
import { hasHidden } from "../repositories/code.ts";
import { HiddenNote, Listed, Name } from "../repositories/Name.tsx";
import { runAddress } from "./addresses.ts";
import { keepShown, listEvery, type Next, usePoller } from "./poll.ts";
import { Refused } from "./Refused.tsx";
import type { Flight, FlightStep, PipelineSource } from "./reads.ts";
import { flightLights, flightTook, flightWords, secondsOf, shortCommit, startedBy } from "./words.ts";

/** How many runs are read at a time. */
export const runsPage = 25;

/** How many of the newest runs the strip above the list shows. */
const onStrip = 10;

/** RunRow is one run as a plain line: its light and number, then in words what state it is in, who started it, the ref and commit, and how
 * long it took; the time it began is at the end. Opening it opens the run. The ref and the commit come from the server, and each is
 * in a Name of its own. */
function runRow(pipeline: string, f: Flight): ListRow {
  return {
    id: f.id,
    light: flightLights[f.status],
    title: `Run ${f.number}`,
    detail: (
      <Listed>
        {flightWords[f.status]}
        <Name>
          {startedBy(f)
            .replace(/^Started/, "started")
            .replace(/^Run/, "run")}
        </Name>
        <Name>{f.ref}</Name>
        {f.commit === undefined ? null : <Name>{shortCommit(f.commit)}</Name>}
        {flightTook(f)}
        {f.replaced_by === undefined ? null : `replaced by run ${f.replaced_by.number}`}
      </Listed>
    ),
    end: <Time at={f.created_at} relative={true} />,
    to: runAddress(pipeline, f.number, f.id),
  };
}

const ended: ReadonlySet<FlightStep["status"]> = new Set(["succeeded", "failed", "skipped", "canceled"]);

/** Running says, for the newest run that is not over, how far it is, and leads to it. */
export function Running({
  source,
  pipeline,
  flight,
}: {
  readonly source: Pick<PipelineSource, "steps">;
  readonly pipeline: string;
  readonly flight: Flight;
}) {
  const [steps, setSteps] = useState<readonly FlightStep[] | null>(null);
  const round = useCallback(
    async (signal: AbortSignal): Promise<Next> => {
      const { items } = await source.steps(flight.id, signal);
      setSteps(items);
      return listEvery;
    },
    [source, flight.id],
  );
  usePoller(round, true, 0, keepShown);
  const latest = new Map((steps ?? []).map((s) => [s.step, s]));
  const done = [...latest.values()].filter((s) => ended.has(s.status)).length;
  return (
    <p className="row-meta">
      Run {flight.number} is {flight.status === "queued" ? "waiting to start" : "running"}
      {latest.size === 0 ? "" : `: ${done} of ${latest.size} steps are over`}.{" "}
      <Link to={runAddress(pipeline, flight.number, flight.id)}>Watch it</Link>
    </p>
  );
}

type Result = "all" | "running" | "failed";

const matches: Readonly<Record<Result, (f: Flight) => boolean>> = {
  all: () => true,
  running: (f) => f.status === "running" || f.status === "queued",
  failed: (f) => f.status === "failed",
};

/** RunsTab is the pipeline's recent runs, newest first, with a filter by result and by ref over the runs read so far. */
export function RunsTab({
  name,
  list,
  runs,
  onAgain,
}: {
  readonly name: string;
  readonly list: ReturnType<typeof useKeyset<Flight>>;
  readonly runs: readonly Flight[];
  readonly onAgain: () => void;
}) {
  const [result, setResult] = useState<Result>("all");
  const [ref, setRef] = useState("");
  const refs = [...new Set(runs.map((f) => f.ref))];
  const chosen = refs.includes(ref) ? ref : "";
  const shown = runs.filter((f) => matches[result](f) && (chosen === "" || f.ref === chosen));
  return (
    <Card title="Recent runs" focal={true}>
      {list.state === "loading" ? <Loading what="the runs" /> : null}
      {list.state === "failed" ? (
        <Refused
          error={list.error}
          what="The list of runs"
          permission="pipelines.read"
          action={<Button onClick={onAgain}>Try again</Button>}
        />
      ) : null}
      {list.state === "done" && runs.length === 0 ? (
        <EmptyState title="No run yet">Start one, or push to the repository.</EmptyState>
      ) : null}
      {list.state === "done" && runs.length > 0 ? (
        <Stack>
          <RunBars
            runs={runs
              .slice(0, onStrip)
              .reverse()
              .map((f) => ({
                id: f.id,
                state: flightLights[f.status],
                words: flightWords[f.status],
                seconds: secondsOf(f),
              }))}
          />
          <FilterTabs<Result>
            label="Show runs by result"
            options={[
              { id: "all", label: "All" },
              { id: "running", label: "Running" },
              { id: "failed", label: "Failed" },
            ]}
            value={result}
            onChange={setResult}
          />
          <SelectField
            label="Branch or tag"
            value={chosen}
            onChange={setRef}
            choices={[{ value: "", label: "Any" }, ...refs.map((r) => ({ value: r, label: r }))]}
            {...(list.more ? { hint: "Filters look at the runs shown so far." } : {})}
          />
          {shown.length === 0 ? (
            <EmptyState title="No run matches">Choose another result or branch.</EmptyState>
          ) : (
            <RowList label={`Runs of ${name}, newest first`} rows={shown.map((f) => runRow(name, f))} />
          )}
          {hasHidden(...runs.map((f) => f.ref)) ? <HiddenNote what="name" /> : null}
          <ShowMore
            shown={runs.length}
            more={list.more}
            reading={list.reading}
            failed={list.failed}
            onMore={list.readMore}
            label="Show older runs"
            after="older ones"
          />
        </Stack>
      ) : null}
    </Card>
  );
}
