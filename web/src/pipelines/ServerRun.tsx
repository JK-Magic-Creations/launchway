import { useCallback, useMemo, useState } from "react";
import { useOrganizationSlug } from "../access/memberSession.ts";
import { ApiError } from "../api/http.ts";
import { useParam, useQuery } from "../app/router.ts";
import { useAction } from "../app/useAction.ts";
import { useKeyset } from "../app/useKeyset.ts";
import { useRead } from "../app/useRead.ts";
import { useMayChange } from "../app/viewer.ts";
import { Button } from "../kit/Button.tsx";
import { Card } from "../kit/Card.tsx";
import { EmptyState } from "../kit/EmptyState.tsx";
import { Facts } from "../kit/Facts.tsx";
import { Link, navigate } from "../kit/Link.tsx";
import { Loading } from "../kit/Loading.tsx";
import { Page, Split, Stack } from "../kit/layout.tsx";
import { ShowMore } from "../kit/ShowMore.tsx";
import { Time } from "../kit/Time.tsx";
import { hasHidden, sizeWords } from "../repositories/code.ts";
import { HiddenNote, Name } from "../repositories/Name.tsx";
import { pipelineAddress, pipelinesAddress, runAddress } from "./addresses.ts";
import type { StepRef } from "./definition.ts";
import type { StepResult } from "./model.ts";
import { Picture } from "./Picture.tsx";
import { type Next, stepsEvery, usePoller } from "./poll.ts";
import {
  artifactAddress,
  type Flight,
  type FlightStep,
  idPattern,
  latestAttempts,
  namePattern,
  numberPattern,
  type PipelineSource,
  refPattern,
  serverPipeline,
} from "./reads.ts";
import { Refused } from "./Refused.tsx";
import { definitionOf, layersOf } from "./runway.ts";
import { ServerLog } from "./ServerLog.tsx";
import { StartFailed } from "./StartFailed.tsx";
import { verdictOf } from "./says.tsx";
import { Verdict } from "./Verdict.tsx";
import {
  flightEnded,
  flightLights,
  flightTook,
  flightWords,
  shortCommit,
  startedBy,
  stepBegun,
  stepEnded,
  stepWords,
  took,
} from "./words.ts";

/** How many pages of runs are read to find a run by its number when the address does not carry its id. */
const findPages = 5;
/** The runs of a page of that scan. */
const findPage = 100;

function notFound(): ApiError {
  return new ApiError({
    kind: "not_found",
    status: 404,
    code: "not_found",
    detail: null,
    requestId: null,
    violations: [],
    retryAfter: null,
  });
}

/** scanFor reads the runs of a pipeline, newest first, until it has the one with this number; "older" is that it read as far as the scan
 * goes and the run may be further back, and nothing is that the number is not among the runs the list holds. all reads the list that
 * has the skipped and replaced runs too. */
async function scanFor(
  source: PipelineSource,
  number: number,
  signal: AbortSignal,
  all: boolean,
): Promise<Flight | "older" | null> {
  let cursor: string | undefined;
  for (let page = 0; page < findPages; page += 1) {
    const { items, next } = await source.flights(cursor, findPage, signal, all);
    const found = items.find((f) => f.number === number);
    if (found !== undefined) {
      return found;
    }
    if (next === undefined || items.some((f) => f.number < number)) {
      return null;
    }
    cursor = next;
  }
  return "older";
}

/** findRun finds a run by its number: in the list of runs, which is the common case and the cheapest, and when the number is not there
 * (a push that the definition did not want, or one a newer push replaced, has a number and is left out of the list) in the list that
 * has those too. The server has no operation that reads a run by its number (one is coming, and this scan is then only what a link
 * without an id falls back to), so a link that has the id goes straight to the run. */
async function findRun(source: PipelineSource, number: number, signal: AbortSignal): Promise<Flight | "older"> {
  const found = (await scanFor(source, number, signal, false)) ?? (await scanFor(source, number, signal, true));
  if (found === null) {
    throw notFound();
  }
  return found;
}

/** hintedRun reads the run a link names by its id, or nothing when there is no such run (the link is only a shortcut: a stale or wrong
 * id falls back to the scan). */
async function hintedRun(source: PipelineSource, id: string | null, signal: AbortSignal): Promise<Flight | null> {
  if (id === null) {
    return null;
  }
  try {
    return await source.flight(id, signal);
  } catch (err) {
    if (err instanceof ApiError && err.kind === "not_found") {
      return null;
    }
    throw err;
  }
}

const resultState: Readonly<Record<FlightStep["status"], StepResult["state"]>> = {
  pending: "waiting",
  queued: "waiting",
  claimed: "running",
  running: "running",
  succeeded: "ok",
  failed: "failed",
  skipped: "skipped",
  canceled: "skipped",
};

function noteOf(s: FlightStep): string {
  if (s.status === "skipped") {
    return s.skip_kind === "upstream" ? "Skipped: a step before it did not pass" : "Skipped: its condition was not met";
  }
  if (s.status === "pending" || s.status === "queued") {
    return stepWords[s.status];
  }
  if (s.status === "canceled") {
    return "Canceled";
  }
  return [
    s.status === "failed" && s.exit_code !== undefined ? `exit code ${s.exit_code}` : null,
    s.started_at === undefined ? null : s.finished_at === undefined ? "running" : took(s.started_at, s.finished_at),
  ]
    .filter((w): w is string => w !== null)
    .join(", ");
}

/** The step to show a log of when none is chosen: the first that failed, else one that runs, else the last. */
function defaultStep(rows: readonly (readonly FlightStep[])[]): string | null {
  const all = rows.flat();
  return (
    (all.find((s) => s.status === "failed") ?? all.find((s) => s.status === "running") ?? all[all.length - 1])?.step ??
    null
  );
}

function About({ flight, steps }: { readonly flight: Flight; readonly steps: number }) {
  return (
    <Card title="This run" weight="quiet">
      <Facts
        items={[
          { name: "State", value: flightWords[flight.status] },
          { name: "Started by", value: <Name>{startedBy(flight).replace("Started by ", "")}</Name> },
          {
            name: "Ref",
            value: (
              <code>
                <Name>{flight.ref}</Name>
              </code>
            ),
          },
          {
            name: "Commit",
            value:
              flight.commit === undefined ? (
                "Not read yet"
              ) : (
                <code title={flight.commit}>
                  <Name>{shortCommit(flight.commit)}</Name>
                </code>
              ),
          },
          { name: "Made", value: <Time at={flight.created_at} relative={true} /> },
          ...(flight.finished_at === undefined ? [] : [{ name: "Took", value: flightTook(flight) ?? "Not known" }]),
          { name: "Steps", value: String(steps) },
        ]}
      />
      {flight.wait === undefined ? null : (
        <p>
          <Name>{flight.wait}</Name>
        </p>
      )}
      {flight.cancel_requested ? (
        <p>
          A cancel was asked for
          {flight.cancel_reason === undefined ? (
            "."
          ) : (
            <>
              : <Name>{flight.cancel_reason}</Name>
            </>
          )}
        </p>
      ) : null}
      {flight.cause === undefined ? null : (
        <p>
          It ended because:{" "}
          <code>
            <Name>{flight.cause}</Name>
          </code>
        </p>
      )}
      {flight.problems === undefined || flight.problems.length === 0 ? null : (
        <ul aria-label="Problems with the pipeline file">
          {flight.problems.map((p) => (
            <li key={`${p.code}:${p.line ?? 0}:${p.column ?? 0}:${p.path ?? ""}:${p.message}`}>
              <Name>
                {p.severity === "error" ? "Error" : "Warning"}
                {p.line === undefined ? "" : ` at line ${p.line}`}: {p.message}
              </Name>
            </li>
          ))}
        </ul>
      )}
    </Card>
  );
}

function Artifacts({
  source,
  slug,
  flight,
}: {
  readonly source: PipelineSource;
  readonly slug: string;
  readonly flight: string;
}) {
  const list = useKeyset(
    useCallback(
      (cursor: string | undefined, signal: AbortSignal) => source.artifacts(flight, cursor, signal),
      [source, flight],
    ),
  );
  return (
    <Card title="Artifacts" weight="quiet">
      {list.state === "loading" ? <Loading what="the artifacts" /> : null}
      {list.state === "failed" ? (
        <Refused error={list.error} what="The list of artifacts" permission="pipelines.read" />
      ) : null}
      {list.state === "done" ? (
        <>
          {list.items.length === 0 ? (
            <EmptyState title="No artifacts">No step of this run kept files.</EmptyState>
          ) : (
            <ul className="list" aria-label="Artifacts of this run">
              {list.items.map((a) => (
                <li key={a.id}>
                  <div className="list-row">
                    <span className="list-main">
                      <span className="list-title">
                        <Name>{a.name}</Name>
                      </span>
                      <span className="list-detail">
                        <Name>{a.step}</Name>, {a.files} {a.files === 1 ? "file" : "files"}, {sizeWords(a.bytes)}
                      </span>
                    </span>
                    <span className="list-end">
                      {a.expired ? (
                        "Expired"
                      ) : a.quarantined ? (
                        "Set apart"
                      ) : (
                        // A plain link to the contract's download address: the browser sends its own session, and the server
                        // answers a file to save, never to show.
                        <a href={artifactAddress(slug, flight, a.id)}>
                          Download<span className="visually-hidden"> {a.name}</span>
                        </a>
                      )}
                    </span>
                  </div>
                </li>
              ))}
            </ul>
          )}
          <ShowMore
            shown={list.items.length}
            more={list.more}
            reading={list.reading}
            failed={list.failed}
            onMore={list.readMore}
          />
        </>
      ) : null}
    </Card>
  );
}

type Held = { readonly flight: Flight; readonly steps: readonly FlightStep[]; readonly more: boolean };

type Row = FlightStep & { readonly name: string };

/** useRun holds a run and its steps, and reads them again every few seconds while the run is open. */
function useRun(source: PipelineSource, first: Held) {
  const [held, setHeld] = useState(first);
  const [trouble, setTrouble] = useState<ApiError | null>(null);
  const id = held.flight.id;
  const round = useCallback(
    async (signal: AbortSignal): Promise<Next> => {
      const [f, s] = await Promise.all([source.flight(id, signal), source.steps(id, signal)]);
      setHeld({ flight: f, steps: s.items, more: s.more });
      return flightEnded(f.status) ? "stop" : stepsEvery;
    },
    [source, id],
  );
  usePoller(round, !flightEnded(held.flight.status), stepsEvery, setTrouble);
  return { held, trouble };
}

/** The steps as rows of the runway: each on the row after the last step it waits for, with how each stands. */
function useRows(steps: readonly FlightStep[], pipeline: string) {
  return useMemo(() => {
    const latest = latestAttempts(steps);
    const rows: readonly (readonly Row[])[] = layersOf(latest.map((s) => ({ ...s, name: s.step })));
    const results: readonly StepResult[] = rows.flatMap((row, block) =>
      row.map((s) => ({
        name: s.step,
        state: resultState[s.status],
        note: noteOf(s),
        locked: false,
        block,
        together: row.length > 1,
      })),
    );
    const definition = definitionOf(
      pipeline,
      [],
      rows.map((r) => r.map((s) => ({ name: s.step }))),
    );
    return { latest, rows, results, definition };
  }, [steps, pipeline]);
}

/** refOf is where a step stands in the picture. */
function refOf(rows: readonly (readonly Row[])[], name: string): StepRef | null {
  for (const [block, row] of rows.entries()) {
    const sub = row.findIndex((s) => s.step === name);
    if (sub !== -1) {
      return row.length > 1 ? { block, sub } : { block };
    }
  }
  return null;
}

function LogCard({
  source,
  flight,
  step,
}: {
  readonly source: PipelineSource;
  readonly flight: string;
  readonly step: FlightStep;
}) {
  const note = noteOf(step);
  return (
    <Card
      title={
        <>
          Log of <Name>{step.step}</Name>
          {step.attempt > 1 ? `, try ${step.attempt}` : ""}
        </>
      }
    >
      <p className="muted">
        {stepWords[step.status]}
        {note === "" || stepWords[step.status] === note ? "" : `, ${note}`}
      </p>
      <ServerLog
        key={`${flight}/${step.step}/${step.attempt}/${stepBegun(step.status)}`}
        source={source}
        flight={flight}
        step={step}
        ended={stepEnded(step.status)}
        begun={stepBegun(step.status)}
      />
    </Card>
  );
}

function Notes({ held, trouble }: { readonly held: Held; readonly trouble: ApiError | null }) {
  return (
    <>
      {held.more ? (
        <p className="muted" role="note">
          This run has more step attempts than the page reads; the first {held.steps.length} are shown.
        </p>
      ) : null}
      {trouble === null ? null : (
        <p role="status" className="muted">
          The latest state of the run could not be read{trouble.detail === null ? "" : ` (${trouble.detail})`}. Trying
          again.
        </p>
      )}
    </>
  );
}

function Body({
  source,
  slug,
  pipeline,
  first,
}: {
  readonly source: PipelineSource;
  readonly slug: string;
  readonly pipeline: string;
  readonly first: Held;
}) {
  const { held, trouble } = useRun(source, first);
  const [chosen, setChosen] = useState<string | null>(null);
  const { flight } = held;
  const { latest, rows, results, definition } = useRows(held.steps, pipeline);
  const name = chosen ?? defaultStep(rows);
  const step = latest.find((s) => s.step === name);
  return (
    <>
      <Verdict state={flightLights[flight.status]} {...verdictOf(flight, latest)}>
        {latest.length === 0 ? null : (
          <Picture
            definition={definition}
            results={results}
            selected={name === null ? null : refOf(rows, name)}
            onSelect={(ref) => setChosen(rows[ref.block]?.[ref.sub ?? 0]?.step ?? null)}
            start={
              <>
                Run {flight.number} at <Name>{flight.ref}</Name>
              </>
            }
            focal={false}
            across={true}
          />
        )}
      </Verdict>
      <Again source={source} pipeline={pipeline} flight={flight} />
      {hasHidden(...latest.map((s) => s.step)) ? <HiddenNote what="name" /> : null}
      <Notes held={held} trouble={trouble} />
      <Split ratio="2:1">
        <Stack>{step === undefined ? null : <LogCard source={source} flight={flight.id} step={step} />}</Stack>
        <Stack gap="loose">
          <About flight={flight} steps={latest.length} />
          <Artifacts key={String(flightEnded(flight.status))} source={source} slug={slug} flight={flight.id} />
        </Stack>
      </Split>
    </>
  );
}

/** Again starts a new run at the ref of a run that ended, for a person whose role may change things. The ref may have moved since, and
 * the button says what it does: a new run at the ref, not this one once more. */
function Again({
  source,
  pipeline,
  flight,
}: {
  readonly source: PipelineSource;
  readonly pipeline: string;
  readonly flight: Flight;
}) {
  const action = useAction();
  const may = useMayChange();
  if (!may || !flightEnded(flight.status) || !refPattern.test(flight.ref)) {
    return null;
  }
  const start = () =>
    action.run(async (signal) => {
      const made = await source.start(flight.ref, signal);
      navigate(runAddress(pipeline, made.number, made.id));
    });
  return (
    <div>
      <Button onClick={start} busy={action.busy}>
        Start a new run at <Name>{flight.ref}</Name>
      </Button>
      {action.error === null ? null : <StartFailed error={action.error} />}
    </div>
  );
}

function Loaded({
  slug,
  name,
  number,
  hint,
  source,
  onRetry,
}: {
  readonly slug: string;
  readonly name: string;
  readonly number: number;
  readonly hint: string | null;
  readonly source: PipelineSource;
  readonly onRetry: () => void;
}) {
  const load = useCallback(
    async (signal: AbortSignal): Promise<Held | "older"> => {
      const [pipeline, hinted] = await Promise.all([source.pipeline(signal), hintedRun(source, hint, signal)]);
      // A link's id is only a shortcut: it must be a run of this pipeline with this number, or the runs are searched for the number.
      const flight =
        hinted !== null && hinted.pipeline_id === pipeline.id && hinted.number === number
          ? hinted
          : await findRun(source, number, signal);
      if (flight === "older") {
        return flight;
      }
      const steps = await source.steps(flight.id, signal);
      return { flight, steps: steps.items, more: steps.more };
    },
    [source, number, hint],
  );
  const read = useRead(load);
  const title = read.state === "failed" && read.error.kind === "not_found" ? "Run not found" : `Run ${number}`;
  const pipelineHere = { label: name, to: pipelineAddress(name) };
  return (
    <Page
      crumbs={[{ label: "Pipelines", to: pipelinesAddress }, pipelineHere]}
      here={title}
      title={title}
      {...(read.state === "done" && read.value !== "older"
        ? { lead: `${startedBy(read.value.flight)}, at ${read.value.flight.ref}.` }
        : {})}
    >
      {read.state === "loading" ? <Loading what="the run" /> : null}
      {read.state === "failed" ? (
        <Refused
          error={read.error}
          what="This run"
          permission="pipelines.read"
          action={
            <>
              <Button onClick={onRetry}>Try again</Button> <Link to={pipelineAddress(name)}>Back to the pipeline</Link>
            </>
          }
        />
      ) : null}
      {read.state === "done" && read.value === "older" ? (
        <EmptyState title="This run is older than the page can look back">
          The page finds a run by its number in the newest {findPages * findPage} runs of the pipeline, and run {number}{" "}
          is not among them. It may exist: open <Link to={pipelineAddress(name)}>the runs of {name}</Link> and press
          &ldquo;Show older runs&rdquo; to look further back.
        </EmptyState>
      ) : null}
      {read.state === "done" && read.value !== "older" ? (
        <Body key={read.value.flight.id} source={source} slug={slug} pipeline={name} first={read.value} />
      ) : null}
    </Page>
  );
}

function Reading({
  slug,
  name,
  number,
  hint,
}: {
  readonly slug: string;
  readonly name: string;
  readonly number: number;
  readonly hint: string | null;
}) {
  const [round, setRound] = useState(0);
  const source = useMemo(() => serverPipeline(slug, name), [slug, name]);
  return (
    <Loaded
      key={round}
      slug={slug}
      name={name}
      number={number}
      hint={hint}
      source={source}
      onRetry={() => setRound(round + 1)}
    />
  );
}

/** ServerRun is one run (a Flight) on real data: its state in words, who started it, the ref and commit, its steps in order with each
 * one's state and how long it took, the log of the step chosen, and the artifacts it kept. */
export function ServerRun() {
  const name = useParam("pipeline");
  const number = useParam("number");
  const given = useQuery().get("flight");
  const slug = useOrganizationSlug();
  if (slug === null) {
    return (
      <Page title={`Run ${number}`}>
        <EmptyState title="Name your Organization first">
          <Link to="/organization">Open your Organization</Link> to read its runs.
        </EmptyState>
      </Page>
    );
  }
  if (!namePattern.test(name) || !numberPattern.test(number)) {
    return (
      <Page crumbs={[{ label: "Pipelines", to: pipelinesAddress }]} here="Run not found" title="Run not found">
        <EmptyState title="No run has this address">
          A run is named by its pipeline and its number, which counts from one.{" "}
          <Link to={pipelinesAddress}>Back to all pipelines</Link>.
        </EmptyState>
      </Page>
    );
  }
  const hint = given !== null && idPattern.test(given) ? given : null;
  return (
    <Reading
      key={`${slug}/${name}/${number}/${hint ?? ""}`}
      slug={slug}
      name={name}
      number={Number(number)}
      hint={hint}
    />
  );
}
