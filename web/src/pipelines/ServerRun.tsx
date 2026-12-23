import { lazy, Suspense, useCallback, useMemo, useState } from "react";
import { useMemberId, useOrganizationSlug } from "../access/memberSession.ts";
import { ApiError } from "../api/http.ts";
import { part } from "../app/lazyPart.tsx";
import { useParam, useQuery } from "../app/router.ts";
import { useAction } from "../app/useAction.ts";
import { useKeyset } from "../app/useKeyset.ts";
import { useRead } from "../app/useRead.ts";
import { useMayChange } from "../app/viewer.ts";
import { Button } from "../kit/Button.tsx";
import { Card } from "../kit/Card.tsx";
import { EmptyState } from "../kit/EmptyState.tsx";
import { Facts } from "../kit/Facts.tsx";
import { FilterTabs } from "../kit/FilterTabs.tsx";
import { FocusHere } from "../kit/FocusHere.tsx";
import { Link, navigate } from "../kit/Link.tsx";
import { Loading } from "../kit/Loading.tsx";
import { Page, Split, Stack } from "../kit/layout.tsx";
import { ShowMore } from "../kit/ShowMore.tsx";
import { Time } from "../kit/Time.tsx";
import { viewAddress } from "../repositories/addresses.ts";
import { hasHidden, sizeWords } from "../repositories/code.ts";
import { HiddenNote, Name } from "../repositories/Name.tsx";
import { pipelineAddress, pipelinesAddress, runAddress } from "./addresses.ts";
import type { StepRef } from "./definition.ts";
import type { StepResult } from "./model.ts";
import { Picture } from "./Picture.tsx";
import { type Next, stepsEvery, usePoller } from "./poll.ts";
import { Refused } from "./Refused.tsx";
import {
  artifactAddress,
  type Flight,
  type FlightStep,
  idPattern,
  latestAttempts,
  namePattern,
  numberPattern,
  type Pipeline,
  type PipelineSource,
  refPattern,
  repositoryToRead,
  serverPipeline,
  triesOf,
} from "./reads.ts";
import { PastNotes, pastFacts } from "./runPast.tsx";
import { definitionOf, layersOf } from "./runway.ts";
import { ServerLog } from "./ServerLog.tsx";
import { StartFailed } from "./StartFailed.tsx";
import { verdictOf } from "./says.tsx";
import { useStartRun } from "./useStartRun.ts";
import { Verdict } from "./Verdict.tsx";
import {
  flightEnded,
  flightLights,
  flightTook,
  refWords,
  shortCommit,
  startedBy,
  stateWords,
  stepBegun,
  stepEnded,
  stepWords,
  took,
  who,
} from "./words.ts";
import "./pipelines.css";

/** hintedRun reads the run a link names by its id, or nothing when there is no such run (the link is only a shortcut: a stale or wrong
 * id falls back to the number). */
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

/** What a step that waits waits for: a later try says which it is. */
function waitingNote(s: FlightStep): string {
  if (s.attempt === 1) {
    return stepWords[s.status];
  }
  return `Try ${s.attempt}: ${s.not_before === undefined ? "waiting for a Station" : "after a pause"}`;
}

function canceledNote(s: FlightStep): string {
  if (s.cause === "station_silent") {
    return "Canceled; its Station did not say that it stopped";
  }
  return s.exit_code === undefined ? "Canceled" : `Canceled, exit code ${s.exit_code}`;
}

function noteOf(s: FlightStep): string {
  if (s.taken_from !== undefined) {
    return `taken over from run ${s.taken_from.number}`;
  }
  if (s.stopping === true) {
    return "Stopping";
  }
  if (s.status === "skipped") {
    return s.skip_kind === "upstream" ? "Skipped: a step before it did not pass" : "Skipped: its condition was not met";
  }
  if (s.status === "pending" || s.status === "queued") {
    return waitingNote(s);
  }
  if (s.status === "canceled") {
    return canceledNote(s);
  }
  return [
    s.failure_allowed ? "allowed to fail" : null,
    s.status === "failed" && s.exit_code !== undefined ? `exit code ${s.exit_code}` : null,
    s.started_at === undefined ? null : s.finished_at === undefined ? "running" : took(s.started_at, s.finished_at),
  ]
    .filter((w): w is string => w !== null)
    .join(", ");
}

/** The step to show a log of when none is chosen: the first that failed, before one that was allowed to, else one that runs, else the last. */
function defaultStep(rows: readonly (readonly FlightStep[])[]): string | null {
  const all = rows.flat();
  return (
    (
      all.find((s) => s.status === "failed" && !s.failure_allowed) ??
      all.find((s) => s.status === "failed") ??
      all.find((s) => s.status === "running") ??
      all[all.length - 1]
    )?.step ?? null
  );
}

/** The codes of a problem that is the repository's, not the file's: a Station could not read it at all. */
const unread: readonly string[] = ["credential_refused", "unreachable", "git_failed", "no_repository"];

/** The file the run was planned from, as it was at the commit it was read at. */
function FileAtCommit({ file, commit }: { readonly file: PipelineFile; readonly commit: string }) {
  return (
    <Link to={viewAddress(file.repository, { ref: commit, file: file.path })}>
      <Name>{file.path}</Name> at {shortCommit(commit)}
    </Link>
  );
}

/**
 * The commit the run's pipeline file was read at, once it is known. It is the run's own, but for a run of a pull request, whose steps run
 * on a merge the file was not read at: the server is asked, so the page holds no rule of its own about where that was.
 */
function useReadAt(source: PipelineSource, flight: Flight, steps: number): string | undefined {
  const pull = flight.pull_request !== undefined;
  const ask = pull && (steps > 0 || flight.status !== "queued");
  const { number } = flight;
  const read = useRead(
    useCallback(
      async (signal: AbortSignal) => (ask ? (await source.fileOfRun(number, signal)).commit : undefined),
      [source, number, ask],
    ),
  );
  if (!pull) {
    return flight.commit;
  }
  return read.state === "done" ? read.value : undefined;
}

function About({
  flight,
  pipeline,
  steps,
  file,
  source,
}: {
  readonly source: PipelineSource;
  readonly flight: Flight;
  readonly pipeline: string;
  readonly steps: number;
  readonly file: PipelineFile | null;
}) {
  const me = useMemberId();
  const readAt = useReadAt(source, flight, steps);
  return (
    <Card title="This run" weight="quiet">
      <Facts
        items={[
          { name: "State", value: stateWords(flight) },
          { name: "Started by", value: <Name>{who(flight.started_by, me)}</Name> },
          {
            name: flight.pull_request === undefined ? "Ref" : "Pull request",
            value:
              flight.pull_request === undefined ? (
                <code>
                  <Name>{flight.ref}</Name>
                </code>
              ) : (
                <Name>{refWords(flight).replace("pull request ", "")}</Name>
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
          ...(file === null || readAt === undefined
            ? []
            : [{ name: "Pipeline file", value: <FileAtCommit file={file} commit={readAt} /> }]),
          { name: "Made", value: <Time at={flight.created_at} relative={true} /> },
          ...(flight.finished_at === undefined ? [] : [{ name: "Took", value: flightTook(flight) ?? "Not known" }]),
          { name: "Steps", value: String(steps) },
          ...pastFacts(flight, pipeline, me),
        ]}
      />
      {flight.wait === undefined ? null : (
        <p>
          <Name>{flight.wait}</Name>
        </p>
      )}
      <PastNotes flight={flight} />
      {flight.cause === undefined || flight.cause === flight.cancel_cause ? null : (
        <p>
          It ended because:{" "}
          <code>
            <Name>{flight.cause}</Name>
          </code>
        </p>
      )}
      {flight.problems === undefined || flight.problems.length === 0 ? null : (
        <ul
          aria-label={
            flight.problems.every((p) => unread.includes(p.code))
              ? "Why the repository could not be read"
              : "Problems with this run"
          }
        >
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

const Notices = lazy(() => part(import("./RunNotices.tsx")).then((m) => ({ default: m.RunNotices })));

/** Whether a Station of a step has stopped answering, or may still run one that was ended without it. */
const unheard = (steps: readonly FlightStep[]) =>
  steps.some((s) => s.station_silent_since !== undefined || s.may_run_until !== undefined);

/** tryWords says which try of a step kept something, when it was not the first. */
const tryWords = (attempt: number) => (attempt > 1 ? `, try ${attempt}` : "");

function Artifacts(props: {
  readonly source: PipelineSource;
  readonly slug: string;
  readonly flight: string;
  readonly ended: boolean;
}) {
  const [round, setRound] = useState(0);
  return <Kept key={round} {...props} onAgain={() => setRound(round + 1)} />;
}

function Kept({
  source,
  slug,
  flight,
  ended,
  onAgain,
}: {
  readonly source: PipelineSource;
  readonly slug: string;
  readonly flight: string;
  readonly ended: boolean;
  readonly onAgain: () => void;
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
        <Refused
          error={list.error}
          what="The list of artifacts"
          permission="pipelines.read"
          action={<Button onClick={onAgain}>Try again</Button>}
        />
      ) : null}
      {list.state === "done" ? (
        <>
          {list.items.length === 0 ? (
            <EmptyState title={ended ? "No artifacts" : "No artifacts yet"}>
              {ended
                ? "No step of this run kept files."
                : "No step has kept files so far. The list is read again when the run ends."}
            </EmptyState>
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
                        <Name>{a.step}</Name>
                        {tryWords(a.attempt)}, {a.files} {a.files === 1 ? "file" : "files"}, {sizeWords(a.bytes)}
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

type Held = {
  readonly flight: Flight;
  readonly steps: readonly FlightStep[];
  readonly more: boolean;
  /** Whether the caller may start a run of the pipeline, as the pipeline's answer says. */
  readonly mayRun: boolean;
  /** Who may run may also stop. An archived pipeline starts nothing, so `can.run` says no of it, and its open runs may still be
   * stopped: the answer has no word of its own for that. */
  readonly stops: boolean;
  /** Where the pipeline's file is, when its repository is one this server can look up. */
  readonly file: PipelineFile | null;
};

type PipelineFile = { readonly repository: string; readonly path: string };

/** fileOf is where to read the pipeline's file, or nothing for a repository kept elsewhere. */
function fileOf(pipeline: Pipeline): PipelineFile | null {
  const repository = pipeline.repository_id === undefined ? null : repositoryToRead(pipeline.repository_url);
  return repository === null ? null : { repository, path: pipeline.definition_path };
}

type Row = FlightStep & { readonly name: string };

/** useRun holds a run and its steps, and reads them again every few seconds while the run is open. */
function useRun(source: PipelineSource, first: Held) {
  const [held, setHeld] = useState(first);
  const [trouble, setTrouble] = useState<ApiError | null>(null);
  const id = held.flight.id;
  const round = useCallback(
    async (signal: AbortSignal): Promise<Next> => {
      const [f, s] = await Promise.all([source.flight(id, signal), source.steps(id, signal)]);
      setHeld((was) => ({ ...was, flight: f, steps: s.items, more: s.more }));
      return flightEnded(f.status) ? "stop" : stepsEvery;
    },
    [source, id],
  );
  usePoller(round, !flightEnded(held.flight.status), stepsEvery, setTrouble);
  /** Reads the run and its steps now: after something was done to it. */
  const refresh = () => void round(new AbortController().signal).catch(setTrouble);
  return { held, trouble, refresh };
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

/** Where a step runs or ran: the pool of Stations, the labels it asks for and the Station, and what a queued one waits for. */
function Where({ step }: { readonly step: FlightStep }) {
  if (step.pool === undefined) {
    return null;
  }
  return (
    <>
      <p className="muted">
        Pool <Name>{step.pool}</Name>
        {step.labels === undefined || step.labels.length === 0 ? "" : `, labels ${step.labels.join(", ")}`}
        {step.station_id === undefined ? (
          ""
        ) : (
          <>
            , Station <Name>{step.station_id}</Name>
          </>
        )}
      </p>
      {step.wait === undefined ? null : <p role="status">{step.wait}</p>}
    </>
  );
}

/** The log of a step: of its latest try, unless the person chooses an earlier one. */
function LogCard({
  source,
  flight,
  tries,
  onFrom,
}: {
  readonly source: PipelineSource;
  readonly flight: string;
  readonly tries: readonly [FlightStep, ...FlightStep[]];
  /** Runs the run again from this step, when that can be asked for. */
  readonly onFrom: ((step: string) => void) | undefined;
}) {
  const [chosen, setChosen] = useState("");
  const step = tries.find((s) => s.id === chosen) ?? tries[0];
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
      {tries.length < 2 ? null : (
        <FilterTabs
          label="Tries of this step"
          options={tries.map((s) => ({ id: s.id, label: `Try ${s.attempt}` })).reverse()}
          value={step.id}
          onChange={(id) => setChosen(id === tries[0].id ? "" : id)}
        />
      )}
      <p className="muted">
        {stepWords[step.status]}
        {note === "" || stepWords[step.status] === note ? "" : `, ${note}`}
      </p>
      {step.not_before === undefined ? null : (
        <p>
          The next try is queued <Time at={step.not_before} relative={true} />.
        </p>
      )}
      {step.explanation === undefined ? null : <p>{step.explanation}</p>}
      <Where step={step} />
      <ServerLog
        key={`${flight}/${step.step}/${step.attempt}/${stepBegun(step.status)}`}
        source={source}
        flight={flight}
        step={step}
        ended={stepEnded(step.status)}
        begun={stepBegun(step.status)}
      />
      {onFrom === undefined ? null : (
        <div className="actions">
          <Button onClick={() => onFrom(step.step)}>
            <span>
              Run again from <Name>{step.step}</Name>
            </span>
          </Button>
        </div>
      )}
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
  run,
  onFrom,
  mayStop,
}: {
  readonly mayStop: boolean;
  readonly source: PipelineSource;
  readonly slug: string;
  readonly pipeline: string;
  readonly run: ReturnType<typeof useRun>;
  readonly onFrom: ((step: string) => void) | undefined;
}) {
  const { held, trouble } = run;
  const [chosen, setChosen] = useState<string | null>(null);
  const { flight } = held;
  const { latest, rows, results, definition } = useRows(held.steps, pipeline);
  const first = defaultStep(rows);
  const name = chosen ?? first;
  const step = latest.find((s) => s.step === name);
  // Once the log shown is of a step that has begun, the page stays on it: only the person changes which log is read.
  if (chosen === null && step !== undefined && stepBegun(step.status)) {
    setChosen(step.step);
  }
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
                Run {flight.number} at <Name>{refWords(flight)}</Name>
              </>
            }
            focal={false}
            across={true}
          />
        )}
      </Verdict>
      {hasHidden(...latest.map((s) => s.step)) ? <HiddenNote what="name" /> : null}
      {unheard(latest) || flight.clean_up !== undefined ? (
        <Suspense>
          <Notices source={source} flight={flight} steps={latest} mayStop={mayStop} onForced={run.refresh} />
        </Suspense>
      ) : null}
      <Notes held={held} trouble={trouble} />
      <Split ratio="2:1">
        <Stack>
          {step === undefined ? null : (
            <LogCard
              key={step.step}
              source={source}
              flight={flight.id}
              tries={triesOf(held.steps, step)}
              onFrom={onFrom}
            />
          )}
        </Stack>
        <Stack gap="loose">
          <About source={source} flight={flight} pipeline={pipeline} steps={latest.length} file={held.file} />
          <Artifacts
            key={String(flightEnded(flight.status))}
            source={source}
            slug={slug}
            flight={flight.id}
            ended={flightEnded(flight.status)}
          />
        </Stack>
      </Split>
    </>
  );
}

/** Again is the one action of the page of a run that ended, for a person the pipeline says may run it: a new run at the same ref. The
 * ref may have moved since, and the button says what it does: a new run at the ref, not this one once more. */
function Again({
  source,
  pipeline,
  flight,
  action,
  plain,
}: {
  readonly source: PipelineSource;
  readonly pipeline: string;
  readonly flight: Flight;
  readonly action: ReturnType<typeof useAction>;
  /** Running this run again is offered too, and is the main action. */
  readonly plain: boolean;
}) {
  const startRun = useStartRun(source);
  const start = () =>
    action.run(async (signal) => {
      const made = await startRun(flight.ref, flight.ref, signal);
      navigate(runAddress(pipeline, made.number, made.id));
    });
  return (
    <Button kind={plain ? "secondary" : "primary"} onClick={start} busy={action.busy}>
      <span>
        Start a new run at <Name>{flight.ref}</Name>
      </span>
    </Button>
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
    async (signal: AbortSignal): Promise<Held> => {
      const [pipeline, hinted] = await Promise.all([source.pipeline(signal), hintedRun(source, hint, signal)]);
      // A link's id is only a shortcut: it must be a run of this pipeline with this number, or the run is read by its number.
      const flight =
        hinted !== null && hinted.pipeline_id === pipeline.id && hinted.number === number
          ? hinted
          : await source.numbered(number, signal);
      const steps = await source.steps(flight.id, signal);
      return {
        flight,
        steps: steps.items,
        more: steps.more,
        mayRun: pipeline.can?.run === true,
        stops: pipeline.can?.run === true || pipeline.archived,
        file: fileOf(pipeline),
      };
    },
    [source, number, hint],
  );
  const read = useRead(load);
  if (read.state === "done") {
    return <Followed key={read.value.flight.id} source={source} slug={slug} name={name} first={read.value} />;
  }
  const title = read.state === "failed" && read.error.kind === "not_found" ? "Run not found" : `Run ${number}`;
  return (
    <Page crumbs={crumbsOf(name)} here={title} title={title}>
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
    </Page>
  );
}

function crumbsOf(pipeline: string) {
  return [
    { label: "Pipelines", to: pipelinesAddress },
    { label: pipeline, to: pipelineAddress(pipeline) },
  ];
}

/** leadOf is the line under a run's title: who started it and, once it has ended, how long it took. How it stands is the verdict's
 * to say. */
function leadOf(flight: Flight): string {
  const took = flightTook(flight);
  return took === null || !flightEnded(flight.status)
    ? `${startedBy(flight)}.`
    : `${startedBy(flight)}. It took ${took}.`;
}

/** What the person asked to do with the run. */
type Asked = { readonly what: "cancel" } | { readonly what: "repeat"; readonly from: string | null } | null;

// What can be done to a run is loaded when it is asked for.
const Cancel = lazy(() => part(import("./RunControls.tsx")).then((m) => ({ default: m.CancelDialog })));
const Repeating = lazy(() => part(import("./RunControls.tsx")).then((m) => ({ default: m.RepeatDialog })));

function Controls({
  asked,
  source,
  pipeline,
  flight,
  steps,
  onClose,
  onCanceled,
}: {
  readonly asked: NonNullable<Asked>;
  readonly source: PipelineSource;
  readonly pipeline: string;
  readonly flight: Flight;
  readonly steps: readonly FlightStep[];
  readonly onClose: () => void;
  readonly onCanceled: () => void;
}) {
  return asked.what === "cancel" ? (
    <Cancel source={source} flight={flight} onDone={onCanceled} onClose={onClose} />
  ) : (
    <Repeating
      source={source}
      flight={flight}
      steps={steps}
      from={asked.from}
      onClose={onClose}
      onStarted={(made) => navigate(runAddress(pipeline, made.number, made.id))}
    />
  );
}

/** Followed is a run that was read, followed while it is open: the line under its title and its verdict change as the run does. */
function Followed({
  source,
  slug,
  name,
  first,
}: {
  readonly source: PipelineSource;
  readonly slug: string;
  readonly name: string;
  readonly first: Held;
}) {
  const run = useRun(source, first);
  const { flight } = run.held;
  const action = useAction();
  const ended = flightEnded(flight.status);
  // Nobody starts a pull request's merge by hand: a push to its branch does, and running this run again.
  const again = run.held.mayRun && ended && flight.pull_request === undefined && refPattern.test(flight.ref);
  // The server repeats a run that ended at a commit it knows, and that its definition wanted.
  const repeats = run.held.mayRun && ended && flight.commit !== undefined && flight.cause !== "not_triggered";
  // A Viewer stops nothing; of an archived pipeline the server is left to decide.
  const mayStop = useMayChange() && run.held.stops;
  const cancels = mayStop && !ended && !flight.cancel_requested;
  const [asked, setAsked] = useState<Asked>(null);
  const [said, setSaid] = useState<string | null>(null);
  const actions = (
    <div className="page-actions">
      {repeats ? (
        <Button kind="primary" onClick={() => setAsked({ what: "repeat", from: null })}>
          Run again…
        </Button>
      ) : null}
      {again ? <Again source={source} pipeline={name} flight={flight} action={action} plain={repeats} /> : null}
      {cancels ? <Button onClick={() => setAsked({ what: "cancel" })}>Cancel run…</Button> : null}
    </div>
  );
  return (
    <Page
      crumbs={crumbsOf(name)}
      here={`Run ${flight.number}`}
      title={`Run ${flight.number}`}
      lead={leadOf(flight)}
      {...(again || repeats || cancels ? { actions } : {})}
    >
      {action.error === null ? null : <StartFailed error={action.error} />}
      {again ? (
        <p className="muted">
          A new run at <Name>{flight.ref}</Name> takes the newest commit there, which may not be this run's.
        </p>
      ) : null}
      {said === null ? null : (
        <FocusHere>
          <p role="status">{said}</p>
        </FocusHere>
      )}
      <Body
        source={source}
        slug={slug}
        pipeline={name}
        run={run}
        mayStop={mayStop}
        onFrom={repeats ? (from) => setAsked({ what: "repeat", from }) : undefined}
      />
      {asked === null ? null : (
        <Suspense fallback={<Loading what="the run" />}>
          <Controls
            asked={asked}
            source={source}
            pipeline={name}
            flight={flight}
            steps={latestAttempts(run.held.steps)}
            onClose={() => setAsked(null)}
            onCanceled={() => {
              setAsked(null);
              setSaid("Cancel asked for.");
              run.refresh();
            }}
          />
        </Suspense>
      )}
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
  // The frame draws this page only for a signed-in person, whose session names the Organization.
  if (slug === null) {
    return null;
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
