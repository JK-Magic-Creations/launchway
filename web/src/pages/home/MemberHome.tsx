import { type FormEvent, type ReactNode, useState } from "react";
import {
  memberSession,
  membersAddress,
  rememberOrganization,
  useOrganizationSlug,
} from "../../access/memberSession.ts";
import { memberCall } from "../../access/operatorCall.ts";
import type { Schemas } from "../../api/contract.gen.ts";
import { ApiError } from "../../api/http.ts";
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
import { StatTile } from "../../kit/StatTile.tsx";
import { TextField } from "../../kit/TextField.tsx";
import { Time } from "../../kit/Time.tsx";
import { runAddress } from "../../pipelines/addresses.ts";
import { sampleDataOn } from "../../sample/flag.ts";
import "./home.css";
import { slugError } from "../slug.ts";
import {
  changedToday,
  duration,
  failedRuns,
  myRuns,
  pipelineLimit,
  type Run,
  recentlyChanged,
  weekOfRuns,
} from "./data.ts";
import { type Reads, stepsOf, useReads } from "./reads.ts";
import type { Section } from "./useSection.ts";

type Me = Schemas["MemberMe"];

const resultWords: Readonly<
  Record<Run["status"], { readonly words: string; readonly tone: "ok" | "bad" | "info" | "warn" | "neutral" }>
> = {
  succeeded: { words: "Passed", tone: "ok" },
  failed: { words: "Failed", tone: "bad" },
  running: { words: "Running", tone: "info" },
  queued: { words: "Waiting", tone: "warn" },
  canceled: { words: "Canceled", tone: "neutral" },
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

/** The Organization's slug is not known to this page after it was loaded again: the server names the Organization of a session by
 * its id and its pages by its slug. The person names it once, and the server's answer confirms it. */
function FindOrganization() {
  const [slug, setSlug] = useState("");
  const [problem, setProblem] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);
  const submit = (e: FormEvent) => {
    e.preventDefault();
    const bad = slugError(slug);
    if (bad !== null) {
      setProblem(bad);
      return;
    }
    setBusy(true);
    memberCall("listMembers", { path: { organization: slug }, query: { limit: 1 } }).then(
      () => rememberOrganization(slug),
      (err: unknown) => {
        setBusy(false);
        if (err instanceof ApiError) {
          setProblem("No Organization with this slug is open to you.");
        } else {
          throw err;
        }
      },
    );
  };
  return (
    <form onSubmit={submit} noValidate={true} className="card">
      <TextField
        label="Which Organization is this?"
        hint="Its slug: the short name in its addresses, the one you sign in with. This page asks once after it is loaded again."
        value={slug}
        onChange={(v) => setSlug(v.trim().toLowerCase())}
        maxLength={40}
        {...(problem === null ? {} : { error: problem })}
      />
      <div className="actions">
        <Button kind="primary" submit={true} busy={busy}>
          Show Home
        </Button>
      </div>
    </form>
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
  const partial = s.value.cut ? ` · of the first ${pipelineLimit} pipelines` : "";
  if (week.finished === 0) {
    return { value: String(week.total), line: `None finished yet${partial}` };
  }
  return {
    value: String(week.total),
    line: (
      <>
        <Pill
          tone={week.failed === 0 ? "ok" : "warn"}
        >{`${Math.round((week.succeeded / week.finished) * 100)}% passed`}</Pill>
        {week.medianSeconds === null ? "" : ` median ${duration(week.medianSeconds)}`}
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
    line: `active · ${stations.length - active}${more ? "+" : ""} revoked${more ? " (first pages)" : ""}`,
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
    lead: <Pill tone={result.tone}>{result.words}</Pill>,
    title: `${run.repository} · ${run.pipeline}`,
    detail,
    code: true,
    end: <Time at={run.createdAt} relative={true} />,
    ...(sampleDataOn() ? { to: runAddress(run.pipeline, run.number) } : {}),
  };
}

function runDetail(run: Run): string {
  const parts = [run.ref, run.commit === null ? null : run.commit.slice(0, 7)];
  if (run.startedAt !== null && run.finishedAt !== null) {
    const s = (new Date(run.finishedAt).getTime() - new Date(run.startedAt).getTime()) / 1000;
    parts.push(duration(s));
  } else if (run.status === "queued") {
    parts.push("waiting for a Station");
  }
  return parts.filter((p): p is string => p !== null).join(" · ");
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
    <Card title="My recent runs" span={4}>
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
  const failed = failedRuns(runs.value.runs, Date.now()).slice(0, 5);
  return (
    <Card title="Needs attention" span={8} focal={true}>
      {failed.length === 0 ? (
        <EmptyState title="Nothing needs you">A failed run shows here, with the pipeline it belongs to.</EmptyState>
      ) : (
        <RowList
          label="Failed runs of the last 7 days"
          rows={failed.map((r) => ({
            id: r.id,
            icon: { name: "cross", tone: "bad" },
            title: `${r.repository} · ${r.pipeline} failed`,
            detail: `Run ${r.number} on ${r.ref}`,
            end: <Time at={r.createdAt} relative={true} />,
            ...(sampleDataOn() ? { to: runAddress(r.pipeline, r.number) } : {}),
          }))}
        />
      )}
      {runs.value.cut ? <p className="muted">Only the first {pipelineLimit} pipelines are read.</p> : null}
    </Card>
  );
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
    <Card title="Recently changed" span={8}>
      {latest.length === 0 ? (
        <EmptyState title="No repositories yet">
          Make a repository, or push one here, and it shows in this list.
        </EmptyState>
      ) : (
        <RowList
          label="The three repositories changed most recently"
          rows={latest.map((r) => ({
            id: r.id,
            icon: { name: "repository", tone: "info" },
            title: (
              <>
                {r.name}{" "}
                <Pill>
                  {r.visibility === "private" ? "Private" : r.visibility === "internal" ? "Internal" : "Public"}
                </Pill>
              </>
            ),
            detail: `Default branch ${r.default_branch}${r.archived ? " · archived" : ""}`,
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
    <Stack>
      <Grid>
        <Tiles all={all} slug={slug} />
      </Grid>
      <Split ratio="2:1">
        <Stack>
          <NeedsAttention runs={all.runs} />
          <RecentlyChanged repositories={all.repositories} />
        </Stack>
        <Stack>
          <RecentRuns me={me} runs={all.runs} />
          <GetStarted me={me} all={all} slug={slug} />
        </Stack>
      </Split>
    </Stack>
  );
}

/** MemberHome is Home for a person signed in to an Organization: what is true of it now, in cards. Every card reads an operation
 * of the contract; a card whose operation does not exist yet is not drawn, and one the person may not read is left out. */
export function MemberHome() {
  const session = memberSession.useSession();
  const slug = useOrganizationSlug();
  if (session.state !== "signed-in") {
    return null;
  }
  return (
    <Page
      title="Home"
      lead={slug === null ? "Name your Organization to see it." : `Here is ${slug} right now.`}
      {...(sampleDataOn() ? { badge: <Pill tone="info">Sample data</Pill> } : {})}
    >
      {slug === null ? <FindOrganization /> : <Cards me={session.me} slug={slug} />}
    </Page>
  );
}
