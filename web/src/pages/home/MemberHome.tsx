import { memberSession } from "../../access/memberSession.ts";
import type { Schemas } from "../../api/contract.gen.ts";
import type { ApiError } from "../../api/http.ts";
import { Bar } from "../../kit/Bar.tsx";
import { Button } from "../../kit/Button.tsx";
import { Card } from "../../kit/Card.tsx";
import { DayBars } from "../../kit/Charts.tsx";
import { EmptyState } from "../../kit/EmptyState.tsx";
import { ErrorState } from "../../kit/ErrorState.tsx";
import { Icon } from "../../kit/Icon.tsx";
import { Link } from "../../kit/Link.tsx";
import { Loading } from "../../kit/Loading.tsx";
import { Page, Split, Stack } from "../../kit/layout.tsx";
import { Numbers } from "../../kit/Numbers.tsx";
import { Pill } from "../../kit/Pill.tsx";
import { type ListRow, RowList } from "../../kit/RowList.tsx";
import { Time } from "../../kit/Time.tsx";
import { pipelinesAddress, runAddress } from "../../pipelines/addresses.ts";
import { ResultPill } from "../../pipelines/parts.tsx";
import { repositoriesAddress } from "../../repositories/addresses.ts";
import { Name } from "../../repositories/Name.tsx";
import { sampleDataOn } from "../../sample/flag.ts";
import { ChangedList } from "./Changed.tsx";
import "./home.css";
import {
  duration,
  myRuns,
  onlineMinutes,
  pipelineLimit,
  type Run,
  recentlyChanged,
  rightNow,
  sentenceOf,
  stationsOnline,
  type Week,
  weekOfRuns,
} from "./data.ts";
import { NowList } from "./Now.tsx";
import { type Reads, stepsOf, useReads } from "./reads.ts";
import type { Section } from "./useSection.ts";

type Me = Schemas["MemberMe"];
type HomeReads = Omit<Reads, "deployKeys">;

const results = {
  succeeded: "passed",
  failed: "failed",
  running: "running",
  queued: "queued",
  canceled: "canceled",
} as const;

function CardError({
  title,
  error,
  retry,
}: {
  readonly title: string;
  readonly error: ApiError;
  readonly retry: () => void;
}) {
  return (
    <Card title={title}>
      <ErrorState error={error} action={<Button onClick={retry}>Try again</Button>} />
    </Card>
  );
}

function CardLoading({ title, what }: { readonly title: string; readonly what: string }) {
  return (
    <Card title={title}>
      <Loading what={what} />
    </Card>
  );
}

type Item = Parameters<typeof Numbers>[0]["items"][number];

/** A number is left out when its read is, and says it is reading, or that it could not, until then. */
function unread(id: string, label: string, section: Section<unknown>): readonly Item[] {
  if (section.state === "left-out") {
    return [];
  }
  const sub =
    section.state === "failed" ? (
      <>
        Could not read it.{" "}
        <Button kind="quiet" onClick={section.retry}>
          Try again
        </Button>
      </>
    ) : (
      "Reading…"
    );
  return [{ id, label, value: "–", sub }];
}

const dayName = new Intl.DateTimeFormat("en-US", { weekday: "long" });

function daysSaid(week: Week): string {
  const days = week.days.map((d) => `${dayName.format(d.at)} ${d.passed} passed and ${d.failed} failed`);
  return `Runs each day, oldest first: ${days.join("; ")}`;
}

/** What the runs read cannot speak for is said with the number (WD-44). */
function partial(runs: { readonly cut: boolean; readonly reach: { readonly week: boolean } }): string {
  if (runs.cut) {
    return `, of the first ${pipelineLimit} pipelines`;
  }
  return runs.reach.week ? "" : ", of the newest runs of each pipeline";
}

function shareChange(share: number, before: number | null): string {
  if (before === null) {
    return "of the runs that ended";
  }
  return share === before ? "as the week before" : `${share > before ? "up" : "down"} from ${before}%`;
}

function timeChange(seconds: number, before: number | null): string {
  if (before === null) {
    return "from start to end";
  }
  const by = Math.round(seconds - before);
  return by === 0 ? "as the week before" : `${duration(Math.abs(by))} ${by < 0 ? "faster" : "slower"}`;
}

function runNumbers(section: Reads["runs"], now: number): readonly Item[] {
  if (section.state !== "done") {
    return unread("runs", "Runs in the last 7 days", section);
  }
  const week = weekOfRuns(section.value.runs, now);
  // The week before is set beside this one only when both were read whole.
  const before = section.value.reach.fortnight ? weekOfRuns(section.value.runs, now, 1) : null;
  const runs: Item = {
    id: "runs",
    label: "Runs in the last 7 days",
    value: String(week.total),
    sub: `${week.passed} passed, ${week.failed} failed${partial(section.value)}`,
    chart: <DayBars label={daysSaid(week)} days={week.days} />,
  };
  return [
    runs,
    ...(week.share === null
      ? []
      : [
          {
            id: "passed",
            label: "Passed",
            value: `${week.share}%`,
            sub: shareChange(week.share, before?.share ?? null),
          },
        ]),
    ...(week.typicalSeconds === null
      ? []
      : [
          {
            id: "typical",
            label: "Typical run",
            value: duration(week.typicalSeconds),
            sub: timeChange(week.typicalSeconds, before?.typicalSeconds ?? null),
          },
        ]),
  ];
}

function stationNumber(section: Reads["stations"], now: number): readonly Item[] {
  if (section.state !== "done") {
    return unread("stations", "Stations online", section);
  }
  const { stations, more } = section.value;
  const { online, active } = stationsOnline(stations, now);
  return [
    {
      id: "stations",
      label: "Stations online",
      value: `${online} of ${active}${more ? "+" : ""}`,
      sub:
        active === 0
          ? "none connected yet"
          : `seen in the last ${onlineMinutes} minutes${more ? " (first pages)" : ""}`,
    },
  ];
}

function WeekNumbers({ all }: { readonly all: HomeReads }) {
  const now = Date.now();
  const items = [...runNumbers(all.runs, now), ...stationNumber(all.stations, now)];
  return items.length === 0 ? null : <Numbers label="The week in numbers" items={items} />;
}

function RightNow({ slug, runs }: { readonly slug: string; readonly runs: Reads["runs"] }) {
  if (runs.state === "left-out") {
    return null;
  }
  if (runs.state === "loading") {
    return <CardLoading title="Right now" what="what needs you" />;
  }
  if (runs.state === "failed") {
    return <CardError title="Right now" error={runs.error} retry={runs.retry} />;
  }
  const now = rightNow(runs.value.runs);
  return (
    <Card title="Right now" go={{ label: "All pipelines", to: pipelinesAddress }} focal={true}>
      {now.length === 0 ? (
        <p className="muted">No pipeline is failing or running. One that does shows here, with the way to its run.</p>
      ) : (
        <NowList slug={slug} now={now} />
      )}
      {runs.value.cut ? <p className="muted">Only the first {pipelineLimit} pipelines are read.</p> : null}
    </Card>
  );
}

function RecentlyChanged({
  slug,
  repositories,
}: {
  readonly slug: string;
  readonly repositories: Reads["repositories"];
}) {
  if (repositories.state === "left-out") {
    return null;
  }
  if (repositories.state === "loading") {
    return <CardLoading title="Recently changed" what="the repositories" />;
  }
  if (repositories.state === "failed") {
    return <CardError title="Recently changed" error={repositories.error} retry={repositories.retry} />;
  }
  const latest = recentlyChanged(repositories.value.items, 3);
  return (
    <Card title="Recently changed" go={{ label: "All repositories", to: repositoriesAddress }}>
      {latest.length === 0 ? (
        <EmptyState title="No repositories yet">
          Make a repository, or push one here, and it shows in this list.
        </EmptyState>
      ) : (
        <ChangedList slug={slug} repositories={latest} />
      )}
    </Card>
  );
}

function runRow(run: Run): ListRow {
  return {
    id: run.id,
    title: run.pipeline,
    detail: (
      <>
        Run {run.number}, <Name>{run.ref}</Name>
      </>
    ),
    end: (
      <span className="list-stack">
        <ResultPill status={results[run.status]} />
        <Time at={run.createdAt} relative={true} />
      </span>
    ),
    to: runAddress(run.pipeline, run.number, run.id),
  };
}

function RecentRuns({ me, runs }: { readonly me: Me; readonly runs: Reads["runs"] }) {
  if (runs.state === "left-out") {
    return null;
  }
  if (runs.state === "loading") {
    return <CardLoading title="My recent runs" what="your runs" />;
  }
  if (runs.state === "failed") {
    return <CardError title="My recent runs" error={runs.error} retry={runs.retry} />;
  }
  const mine = myRuns(runs.value.runs, me.member, 5);
  return (
    <Card title="My recent runs">
      {mine.length === 0 ? (
        <EmptyState title="You have not started a run yet">
          Runs you start show here, newest first, with their result.
        </EmptyState>
      ) : (
        <RowList label="My recent runs" rows={mine.map(runRow)} />
      )}
    </Card>
  );
}

/** GetStarted is shown to who has steps left, once every read it judges by has come. */
function GetStarted({ me, all, slug }: { readonly me: Me; readonly all: HomeReads; readonly slug: string }) {
  const { repositories, runs, stations, members, sshKeys } = all;
  if ([repositories, runs, stations, members, sshKeys].some((s) => s.state === "loading")) {
    return null;
  }
  const steps = stepsOf(me, all, slug);
  const done = steps.filter((s) => s.done).length;
  if (done === steps.length) {
    return null;
  }
  return (
    <Card title="Get started" weight="quiet">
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

/** leadOf is the sentence under the title: what stands now, or, when that cannot be told, where the person is. */
function leadOf(runs: Reads["runs"], slug: string): string {
  if (runs.state === "done") {
    return sentenceOf(rightNow(runs.value.runs), runs.value.cut);
  }
  return runs.state === "loading" ? "Reading what needs you…" : `Here is ${slug} right now.`;
}

function Shown({ me, slug }: { readonly me: Me; readonly slug: string }) {
  const all = useReads(slug);
  return (
    <Page
      title="Home"
      lead={leadOf(all.runs, slug)}
      {...(sampleDataOn() ? { badge: <Pill tone="info">Sample data</Pill> } : {})}
    >
      <WeekNumbers all={all} />
      <Split ratio="2:1">
        <Stack gap="loose">
          <RightNow slug={slug} runs={all.runs} />
          <RecentlyChanged slug={slug} repositories={all.repositories} />
        </Stack>
        <Stack gap="loose">
          <RecentRuns me={me} runs={all.runs} />
          <GetStarted me={me} all={all} slug={slug} />
        </Stack>
      </Split>
    </Page>
  );
}

/** MemberHome is Home for a person signed in to an Organization: what needs them, said first, then what the week came to, what
 * changed and what they ran. Every part reads operations of the contract; what the server has no operation for is not drawn, and
 * what the person may not read is left out. */
export function MemberHome() {
  const session = memberSession.useSession();
  if (session.state !== "signed-in") {
    return null;
  }
  return <Shown me={session.me} slug={session.me.organization.slug} />;
}
