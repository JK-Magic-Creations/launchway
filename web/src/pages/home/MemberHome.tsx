import type { ReactNode } from "react";
import { memberSession, membersAddress } from "../../access/memberSession.ts";
import type { Schemas } from "../../api/contract.gen.ts";
import type { ApiError } from "../../api/http.ts";
import { Bar } from "../../kit/Bar.tsx";
import { Button } from "../../kit/Button.tsx";
import { Card, type Span } from "../../kit/Card.tsx";
import { EmptyState } from "../../kit/EmptyState.tsx";
import { ErrorState } from "../../kit/ErrorState.tsx";
import { Icon } from "../../kit/Icon.tsx";
import { Link } from "../../kit/Link.tsx";
import { Loading } from "../../kit/Loading.tsx";
import { Grid, Page, Split, Stack } from "../../kit/layout.tsx";
import { Pill } from "../../kit/Pill.tsx";
import { type ListRow, RowList } from "../../kit/RowList.tsx";
import { type LightState, RunwayStrip } from "../../kit/Runway.tsx";
import { StatTile } from "../../kit/StatTile.tsx";
import { Time } from "../../kit/Time.tsx";
import { runAddress } from "../../pipelines/addresses.ts";
import { sampleDataOn } from "../../sample/flag.ts";
import "./home.css";
import {
  changedToday,
  duration,
  failedRuns,
  myRuns,
  pipelineLimit,
  type Run,
  recentlyChanged,
  runsOf,
  stillFailing,
  weekOfRuns,
} from "./data.ts";
import { type Reads, stepsOf, useReads } from "./reads.ts";
import type { Section } from "./useSection.ts";

type Me = Schemas["MemberMe"];

const resultWords: Readonly<Record<Run["status"], { readonly words: string; readonly light: LightState }>> = {
  succeeded: { words: "Passed", light: "ok" },
  failed: { words: "Failed", light: "failed" },
  running: { words: "Running", light: "running" },
  queued: { words: "Waiting", light: "waiting" },
  canceled: { words: "Canceled", light: "skipped" },
};

function CardError({
  title,
  error,
  span,
  retry,
}: {
  readonly title: string;
  readonly error: ApiError;
  readonly span: Span;
  readonly retry: () => void;
}) {
  return (
    <Card title={title} span={span}>
      <ErrorState error={error} action={<Button onClick={retry}>Try again</Button>} />
    </Card>
  );
}

function CardLoading({ title, what, span }: { readonly title: string; readonly what: string; readonly span: Span }) {
  return (
    <Card title={title} span={span}>
      <Loading what={what} />
    </Card>
  );
}

type Tile = { readonly value: string; readonly line: ReactNode } | null;

/** A tile is left out (null) when its read is, and says it is reading until then. */
function reading(section: Section<unknown>): Tile {
  if (section.state === "left-out") {
    return null;
  }
  if (section.state === "failed") {
    return {
      value: "–",
      line: (
        <>
          Could not read it.{" "}
          <Button kind="quiet" onClick={section.retry}>
            Try again
          </Button>
        </>
      ),
    };
  }
  return { value: "–", line: "Reading…" };
}

function repositoryTile(s: Reads["repositories"], now: number): Tile {
  if (s.state !== "done") {
    return reading(s);
  }
  return {
    value: `${s.value.items.length}${s.value.more ? "+" : ""}`,
    line: `${changedToday(s.value.items, now)} changed today`,
  };
}

function runTile(s: Reads["runs"], now: number): Tile {
  if (s.state !== "done") {
    return reading(s);
  }
  const week = weekOfRuns(s.value.runs, now);
  // The runs are read from the newest of each pipeline, and from at most the first pipelines: a number that is partial says so.
  const partial = s.value.cut ? `, of the first ${pipelineLimit} pipelines` : "";
  if (week.finished === 0) {
    return { value: String(week.total), line: `None finished yet${partial}` };
  }
  return {
    value: String(week.total),
    line: (
      <>
        {`${Math.round((week.succeeded / week.finished) * 100)}% passed`}
        {week.medianSeconds === null ? "" : `, usually in ${duration(week.medianSeconds)}`}
        {partial}
      </>
    ),
  };
}

function stationTile(s: Reads["stations"]): Tile {
  if (s.state !== "done") {
    return reading(s);
  }
  const { stations, more } = s.value;
  const active = stations.filter((st) => st.revoked_at === undefined).length;
  return {
    value: more ? `${active}+` : String(active),
    line: `active, ${stations.length - active}${more ? "+" : ""} revoked${more ? " (first pages)" : ""}`,
  };
}

function memberTile(s: Reads["members"]): Tile {
  return s.state === "done"
    ? {
        value: s.value.more ? `${s.value.count}+` : String(s.value.count),
        line: s.value.more ? `the first ${s.value.count} are counted` : "in this Organization",
      }
    : reading(s);
}

/** The number tiles: one per read the person may make. A tile is a link when the page it opens exists. */
function Tiles({ all, slug }: { readonly all: Reads; readonly slug: string }) {
  const now = Date.now();
  const tiles: readonly (readonly [string, string, Tile])[] = [
    ["Repositories", "", repositoryTile(all.repositories, now)],
    ["Runs, last 7 days", "", runTile(all.runs, now)],
    ["Stations", "", stationTile(all.stations)],
    ["Members", membersAddress(slug), memberTile(all.members)],
  ];
  return (
    <>
      {tiles.map(([label, to, tile]) =>
        tile === null ? null : (
          <StatTile key={label} span={3} label={label} value={tile.value} {...(to === "" ? {} : { to })}>
            {tile.line}
          </StatTile>
        ),
      )}
    </>
  );
}

function runRow(run: Run, detail: string): ListRow {
  const result = resultWords[run.status];
  return {
    id: run.id,
    light: result.light,
    title: run.pipeline,
    detail: `${result.words}, ${detail}`,
    end: <Time at={run.createdAt} relative={true} />,
    to: runAddress(run.pipeline, run.number, run.id),
  };
}

function runDetail(run: Run): string {
  const parts = [
    `run ${run.number} of ${run.repository}`,
    run.ref,
    run.commit === null ? null : run.commit.slice(0, 7),
  ];
  if (run.startedAt !== null && run.finishedAt !== null) {
    const s = (new Date(run.finishedAt).getTime() - new Date(run.startedAt).getTime()) / 1000;
    parts.push(duration(s));
  } else if (run.status === "queued") {
    parts.push("waiting for a Station");
  }
  return parts.filter((p): p is string => p !== null).join(", ");
}

function RecentRuns({ me, runs }: { readonly me: Me; readonly runs: Section<{ readonly runs: readonly Run[] }> }) {
  if (runs.state === "left-out") {
    return null;
  }
  if (runs.state === "loading") {
    return <CardLoading title="My recent runs" what="your runs" span={4} />;
  }
  if (runs.state === "failed") {
    return <CardError title="My recent runs" error={runs.error} span={4} retry={runs.retry} />;
  }
  const mine = myRuns(runs.value.runs, me.member, 5);
  return (
    <Card title="My recent runs" span={4} weight="quiet">
      {mine.length === 0 ? (
        <EmptyState title="You have not started a run yet">
          Runs you start show here, newest first, with their result.
        </EmptyState>
      ) : (
        <RowList label="My recent runs" rows={mine.map((r) => runRow(r, runDetail(r)))} />
      )}
    </Card>
  );
}

function NeedsAttention({
  runs,
}: {
  readonly runs: Section<{ readonly runs: readonly Run[]; readonly cut: boolean }>;
}) {
  if (runs.state === "left-out") {
    return null;
  }
  if (runs.state === "loading") {
    return <CardLoading title="Needs attention" what="what needs you" span={8} />;
  }
  if (runs.state === "failed") {
    return <CardError title="Needs attention" error={runs.error} span={8} retry={runs.retry} />;
  }
  const all = runs.value.runs;
  const failed = failedRuns(all, Date.now());
  const now = failed.filter((r) => stillFailing(all, r));
  const since = failed.filter((r) => !now.includes(r));
  const count = new Set(now.map((r) => r.pipeline)).size;
  return (
    <Card
      title={count === 0 ? "Nothing needs you" : `${count} ${count === 1 ? "pipeline is" : "pipelines are"} failing`}
      span={8}
      focal={true}
    >
      {count > 0 ? null : (
        <p className="muted">
          {failed.length === 0
            ? "No run failed in the last 7 days. One that does shows here, with the way to its log."
            : "What failed in the last 7 days has passed since."}
        </p>
      )}
      {failed.length === 0 ? null : (
        <RowList
          label="Failed runs of the last 7 days"
          rows={[...now, ...since].slice(0, mostFailed).map((r) => failedRow(all, r, now.includes(r)))}
        />
      )}
      {runs.value.cut ? <p className="muted">Only the first {pipelineLimit} pipelines are read.</p> : null}
    </Card>
  );
}

/** The most failed runs shown: those of a pipeline that still fails come first. */
const mostFailed = 5;
/** How many of a pipeline's newest runs its strip shows. */
const onStrip = 8;

/** failedRow is one failed run. While its pipeline still fails it carries the pipeline's last runs and the way to the reason. */
function failedRow(all: readonly Run[], run: Run, failing: boolean): ListRow {
  return {
    id: run.id,
    light: failing ? "failed" : "ok",
    title: failing ? `${run.pipeline} failed` : `${run.pipeline} failed, and passed since`,
    detail: (
      <>
        Run {run.number} on {run.ref} of {run.repository}, <Time at={run.createdAt} relative={true} />
      </>
    ),
    ...(failing
      ? {
          aside: (
            <RunwayStrip
              runs={runsOf(all, run.pipeline, onStrip)
                .toReversed()
                .map((r) => ({ id: r.id, state: resultWords[r.status].light, words: resultWords[r.status].words }))}
            />
          ),
        }
      : {}),
    end: <span className="list-go">{failing ? "See why" : "Open run"}</span>,
    to: runAddress(run.pipeline, run.number, run.id),
  };
}

function RecentlyChanged({ repositories }: { readonly repositories: Reads["repositories"] }) {
  if (repositories.state === "left-out") {
    return null;
  }
  if (repositories.state === "loading") {
    return <CardLoading title="Recently changed" what="the repositories" span={8} />;
  }
  if (repositories.state === "failed") {
    return <CardError title="Recently changed" error={repositories.error} span={8} retry={repositories.retry} />;
  }
  const latest = recentlyChanged(repositories.value.items, 3);
  return (
    <Card title="Recently changed" span={8} weight="quiet">
      {latest.length === 0 ? (
        <EmptyState title="No repositories yet">
          Make a repository, or push one here, and it shows in this list.
        </EmptyState>
      ) : (
        <RowList
          label="The three repositories changed most recently"
          rows={latest.map((r) => ({
            id: r.id,
            icon: { name: "repository", tone: "neutral" },
            title: (
              <>
                {r.name}{" "}
                <Pill>
                  {r.visibility === "private" ? "Private" : r.visibility === "internal" ? "Internal" : "Public"}
                </Pill>
              </>
            ),
            detail: `Default branch ${r.default_branch}${r.archived ? ", archived" : ""}`,
            end: <Time at={r.updated_at} relative={true} />,
          }))}
        />
      )}
    </Card>
  );
}

function GetStarted({ me, all, slug }: { readonly me: Me; readonly all: Reads; readonly slug: string }) {
  const { repositories, runs, stations, members, sshKeys } = all;
  const known = [repositories, runs, stations, members, sshKeys];
  if (known.some((s) => s.state === "loading")) {
    return <CardLoading title="Get started" what="your progress" span={4} />;
  }
  const steps = stepsOf(me, all, slug);
  const done = steps.filter((s) => s.done).length;
  return (
    <Card title="Get started" span={4} weight="quiet">
      <p className="start-count">
        <strong>{`${done} of ${steps.length} done`}</strong>
      </p>
      <Bar label={`${done} of ${steps.length} steps done`} value={done} max={steps.length} />
      <ol className="steps">
        {steps.map((s) => (
          <li key={s.id} className={s.done ? "done" : undefined}>
            <span className="step-mark">{s.done ? <Icon name="check" /> : null}</span>
            <span className="visually-hidden">{s.done ? "Done: " : "To do: "}</span>
            {s.to === undefined || s.done ? s.words : <Link to={s.to}>{s.words}</Link>}
          </li>
        ))}
      </ol>
    </Card>
  );
}

function Cards({ me, slug }: { readonly me: Me; readonly slug: string }) {
  const all = useReads(slug);
  return (
    <Stack gap="loose">
      <Split ratio="2:1">
        <Stack gap="loose">
          <NeedsAttention runs={all.runs} />
          <RecentlyChanged repositories={all.repositories} />
        </Stack>
        <Stack gap="loose">
          <RecentRuns me={me} runs={all.runs} />
          <GetStarted me={me} all={all} slug={slug} />
        </Stack>
      </Split>
      <Grid>
        <Tiles all={all} slug={slug} />
      </Grid>
    </Stack>
  );
}

/** MemberHome is Home for a person signed in to an Organization: what is true of it now, in cards. Every card reads an operation
 * of the contract; a card whose operation does not exist yet is not drawn, and one the person may not read is left out. */
export function MemberHome() {
  const session = memberSession.useSession();
  if (session.state !== "signed-in") {
    return null;
  }
  return (
    <Page
      title="Home"
      lead={`Here is ${session.me.organization.slug} right now.`}
      {...(sampleDataOn() ? { badge: <Pill tone="info">Sample data</Pill> } : {})}
    >
      <Cards me={session.me} slug={session.me.organization.slug} />
    </Page>
  );
}
