// What Home reads: the repositories, pipelines and their runs, Stations, members and keys of the Organization, each from an
// operation of the contract. Each read stands alone, so a card whose read the person may not make is left out and the others
// still show.
import { memberCall } from "../../access/operatorCall.ts";
import type { Schemas } from "../../api/contract.gen.ts";
import type { ApiError } from "../../api/http.ts";
import { latestAttempts } from "../../pipelines/reads.ts";
import { layersOf } from "../../pipelines/runway.ts";
import { refWords } from "../../pipelines/words.ts";

type Repository = Schemas["GitRepository"];
type Flight = Schemas["Flight"];

/** A run (the contract calls it a Flight) with the pipeline and repository it belongs to. */
export type Run = {
  readonly id: string;
  readonly number: number;
  readonly pipeline: string;
  readonly repository: string;
  readonly status: Flight["status"];
  readonly ref: string;
  readonly commit: string | null;
  readonly startedBy: Flight["started_by"];
  readonly createdAt: string;
  readonly startedAt: string | null;
  readonly finishedAt: string | null;
  /** Why a queued run waits, as the server's code; null when it does not. */
  readonly waits: Flight["wait_reason"] | null;
};

/** The most pipelines whose runs are read, and the most runs read of each: Home sums up recent work, it does not page through
 * all of it. A pipeline list longer than this is cut, and Home says so. */
export const pipelineLimit = 6;
const runsPerPipeline = 100;
const page = 100;

/** repositories reads the first page of the Organization's repositories, in the order of their names. */
export async function readRepositories(
  slug: string,
  signal: AbortSignal,
): Promise<{ readonly items: readonly Repository[]; readonly more: boolean }> {
  const { data } = await memberCall(
    "gitListRepositories",
    { path: { organization: slug }, query: { limit: page } },
    signal,
  );
  return { items: data.items, more: data.next_cursor !== undefined };
}

/** nameFromAddress is the last part of a repository's address: its name. */
function nameFromAddress(address: string): string {
  const last = address.replace(/\/+$/, "").split("/").pop() ?? address;
  return last.replace(/\.git$/, "");
}

function runOf(p: Schemas["Pipeline"], f: Flight): Run {
  return {
    id: f.id,
    number: f.number,
    pipeline: p.name,
    repository: nameFromAddress(p.repository_url),
    status: f.status,
    ref: refWords(f),
    commit: f.commit ?? null,
    startedBy: f.started_by,
    createdAt: f.created_at,
    startedAt: f.started_at ?? null,
    finishedAt: f.finished_at ?? null,
    waits: f.wait_reason ?? null,
  };
}

/** How far back Home's numbers can speak for the whole of what was read. */
type Reach = {
  /** Every run of the last seven days of every live pipeline was read. */
  readonly week: boolean;
  /** And of the seven days before them, so that the two weeks can be set side by side. */
  readonly fortnight: boolean;
};

/** reachOf says whether the runs read of each pipeline go back to a moment: the page was the last one, or its oldest run is older. */
function reachOf(lists: readonly { readonly runs: readonly Run[]; readonly more: boolean }[], since: number): boolean {
  return lists.every((l) => {
    const oldest = l.runs[l.runs.length - 1];
    return !l.more || (oldest !== undefined && new Date(oldest.createdAt).getTime() < since);
  });
}

/** readRuns reads the pipelines, and the newest runs of each live one. */
export async function readRuns(
  slug: string,
  signal: AbortSignal,
): Promise<{
  readonly pipelines: number;
  readonly pipelineList: readonly { readonly name: string; readonly repository: string; readonly file: string }[];
  readonly runs: readonly Run[];
  readonly cut: boolean;
  readonly reach: Reach;
}> {
  const { data } = await memberCall(
    "pipelinesListPipelines",
    { path: { organization: slug }, query: { limit: page } },
    signal,
  );
  const live = data.items.filter((p) => !p.archived);
  const read = live.slice(0, pipelineLimit);
  const lists = await Promise.all(
    read.map(async (p) => {
      const { data: flights } = await memberCall(
        "pipelinesListFlights",
        { path: { organization: slug, pipeline: p.name }, query: { limit: runsPerPipeline } },
        signal,
      );
      return { runs: flights.items.map((f) => runOf(p, f)), more: flights.next_cursor !== undefined };
    }),
  );
  const cut = live.length > read.length || data.next_cursor !== undefined;
  const now = Date.now();
  return {
    pipelines: live.length,
    pipelineList: live.map((p) => ({
      name: p.name,
      repository: nameFromAddress(p.repository_url),
      file: p.definition_path,
    })),
    runs: lists.flatMap((l) => l.runs).sort((a, b) => b.createdAt.localeCompare(a.createdAt)),
    cut,
    reach: {
      week: !cut && reachOf(lists, daysBack(now, 6)),
      fortnight: !cut && reachOf(lists, daysBack(now, 13)),
    },
  };
}

/** readRunSummary is the light version of readRuns, for what only asks whether there is a pipeline and whether anything has run: the
 * pipelines, and the newest run of each of the first few. */
export async function readRunSummary(slug: string, signal: AbortSignal): Promise<Awaited<ReturnType<typeof readRuns>>> {
  const { data } = await memberCall(
    "pipelinesListPipelines",
    { path: { organization: slug }, query: { limit: 25 } },
    signal,
  );
  const live = data.items.filter((p) => !p.archived);
  const lists = await Promise.all(
    live.slice(0, 3).map(async (p) => {
      const { data: flights } = await memberCall(
        "pipelinesListFlights",
        { path: { organization: slug, pipeline: p.name }, query: { limit: 1 } },
        signal,
      );
      return flights.items.map((f) => runOf(p, f));
    }),
  );
  return {
    pipelines: live.length,
    pipelineList: live.map((p) => ({
      name: p.name,
      repository: nameFromAddress(p.repository_url),
      file: p.definition_path,
    })),
    runs: lists.flat(),
    cut: data.next_cursor !== undefined,
    reach: { week: false, fortnight: false },
  };
}

/** readSteps reads the steps of a run, the latest try of each, in the order they run: a step after the ones it waits for. One page is
 * read, which holds more steps than a strip can show. */
export async function readSteps(
  slug: string,
  run: string,
  signal: AbortSignal,
): Promise<readonly Schemas["FlightStep"][]> {
  const { data } = await memberCall(
    "pipelinesListFlightSteps",
    { path: { organization: slug, flight: run }, query: { limit: 200 } },
    signal,
  );
  const named = latestAttempts(data.items).map((s) => ({ ...s, name: s.step }));
  return layersOf(named).flat();
}

/** A commit as a log lists it. */
export type Listed = Awaited<ReturnType<typeof listCommits>>[number];

async function listCommits(slug: string, repository: string, signal: AbortSignal) {
  const { data } = await memberCall(
    "gitListCommits",
    { path: { organization: slug, repository }, query: { limit: 1 } },
    signal,
  );
  return data.items;
}

/** readLastCommit reads the newest commit of a repository's default branch; null when it has none. */
export async function readLastCommit(slug: string, repository: string, signal: AbortSignal): Promise<Listed | null> {
  return (await listCommits(slug, repository, signal))[0] ?? null;
}

/** readStations reads the Stations of every pool of the Organization, the first page of the pools and the first page of each pool's.
 * `more` says that a page was cut: a count of these is a lower bound and is shown as one. */
export async function readStations(
  slug: string,
  signal: AbortSignal,
): Promise<{ readonly stations: readonly Schemas["StationInfo"][]; readonly more: boolean }> {
  const { data: pools } = await memberCall(
    "listStationPools",
    { path: { organization: slug }, query: { limit: page } },
    signal,
  );
  const lists = await Promise.all(
    pools.items.map(async (pool) => {
      const { data } = await memberCall(
        "listStations",
        { path: { organization: slug, pool: pool.id }, query: { limit: page } },
        signal,
      );
      return { items: data.items, more: data.next_cursor !== undefined };
    }),
  );
  return {
    stations: lists.flatMap((l) => l.items),
    more: pools.next_cursor !== undefined || lists.some((l) => l.more),
  };
}

/** readMembers reads how many members the Organization has, up to one page; `more` says the page was cut. */
export async function readMembers(
  slug: string,
  signal: AbortSignal,
): Promise<{ readonly count: number; readonly more: boolean }> {
  const { data } = await memberCall("listMembers", { path: { organization: slug }, query: { limit: page } }, signal);
  return { count: data.items.length, more: data.next_cursor !== undefined };
}

/** readKeys reads how many SSH keys the signed-in person has added. */
export async function readKeys(signal: AbortSignal): Promise<number> {
  const { data } = await memberCall("listMemberSSHKeys", {}, signal);
  return data.keys.length;
}

/** readDeployKeys reads how many deploy keys the Organization has. */
export async function readDeployKeys(slug: string, signal: AbortSignal): Promise<number> {
  const { data } = await memberCall("listDeployKeys", { path: { organization: slug } }, signal);
  return data.keys.length;
}

/** refused says whether a read failed because the person may not make it: that card is left out, not shown as broken. */
export function refused(err: ApiError): boolean {
  return err.kind === "forbidden" || err.kind === "not_found";
}

/** daysBack is the start of the day so many days before the day of now, by the reader's own calendar. */
function daysBack(now: number, days: number): number {
  const d = new Date(now);
  d.setHours(0, 0, 0, 0);
  d.setDate(d.getDate() - days);
  return d.getTime();
}

/** One day's runs that ended. */
type Day = { readonly at: number; readonly passed: number; readonly failed: number };

/** A sum of the runs of seven days of the calendar, the last of them today. */
export type Week = {
  readonly total: number;
  readonly passed: number;
  readonly failed: number;
  /** The share of the runs that passed or failed which passed, as a whole percent; null when none did either. */
  readonly share: number | null;
  /** The median time of the runs that passed or failed, in seconds; null when none did. */
  readonly typicalSeconds: number | null;
  readonly days: readonly Day[];
};

function seconds(run: Run): number | null {
  if (run.startedAt === null || run.finishedAt === null) {
    return null;
  }
  const s = (new Date(run.finishedAt).getTime() - new Date(run.startedAt).getTime()) / 1000;
  return Number.isNaN(s) || s < 0 ? null : s;
}

function median(values: readonly number[]): number | null {
  const sorted = [...values].sort((a, b) => a - b);
  const low = sorted[Math.floor((sorted.length - 1) / 2)];
  const high = sorted[Math.ceil((sorted.length - 1) / 2)];
  return low === undefined || high === undefined ? null : (low + high) / 2;
}

/** weekOfRuns sums the seven days that end weeksBack weeks before today. */
export function weekOfRuns(runs: readonly Run[], now: number, weeksBack = 0): Week {
  const days = Array.from({ length: 7 }, (_, i) => {
    const back = weeksBack * 7 + 6 - i;
    const from = daysBack(now, back);
    const to = daysBack(now, back - 1);
    const those = runs.filter((r) => {
      const at = new Date(r.createdAt).getTime();
      return at >= from && at < to;
    });
    return { at: from, runs: those };
  });
  const all = days.flatMap((d) => d.runs);
  const count = (list: readonly Run[], status: Run["status"]) => list.filter((r) => r.status === status).length;
  const passed = count(all, "succeeded");
  const failed = count(all, "failed");
  return {
    total: all.length,
    passed,
    failed,
    share: passed + failed === 0 ? null : Math.round((passed / (passed + failed)) * 100),
    typicalSeconds: median(
      all
        .filter((r) => r.status === "succeeded" || r.status === "failed")
        .map(seconds)
        .filter((s): s is number => s !== null),
    ),
    days: days.map((d) => ({ at: d.at, passed: count(d.runs, "succeeded"), failed: count(d.runs, "failed") })),
  };
}

/** A pipeline that needs a person or is at work: its run, and how it stands. */
export type Now = { readonly state: "failing" | "queued" | "running"; readonly run: Run };

/** rightNow is, for each pipeline, the one run that says how it stands now, of runs that are newest first: the run that is open, else
 * the last one that passed or failed when it failed. Those that failed come first, then those that wait. */
export function rightNow(runs: readonly Run[]): readonly Now[] {
  const out: Now[] = [];
  for (const pipeline of new Set(runs.map((r) => r.pipeline))) {
    const own = runs.filter((r) => r.pipeline === pipeline);
    const open = own.find((r) => r.status === "running") ?? own.find((r) => r.status === "queued");
    const ended = own.find((r) => r.status === "succeeded" || r.status === "failed");
    // A run started since a failure is what stands now; one that was started before it and is still open is not.
    if (ended?.status === "failed" && (open === undefined || open.createdAt < ended.createdAt)) {
      out.push({ state: "failing", run: ended });
    } else if (open !== undefined) {
      out.push({ state: open.status === "running" ? "running" : "queued", run: open });
    }
  }
  const order = { failing: 0, queued: 1, running: 2 };
  return out.sort((a, b) => order[a.state] - order[b.state] || b.run.createdAt.localeCompare(a.run.createdAt));
}

const counts = ["no", "one", "two", "three", "four", "five", "six", "seven", "eight", "nine"];
const count = (n: number) => counts[n] ?? String(n);

/** sentenceOf says in one sentence what stands now, from the pipelines that were read. */
export function sentenceOf(now: readonly Now[], cut: boolean): string {
  const of = (state: Now["state"]) => now.filter((n) => n.state === state).length;
  const failing = of("failing");
  const queued = of("queued");
  const running = of("running");
  const parts = [
    failing === 0 ? null : `${count(failing)} ${failing === 1 ? "pipeline is" : "pipelines are"} failing`,
    queued === 0 ? null : `${count(queued)} ${queued === 1 ? "run is" : "runs are"} waiting to start`,
    running === 0 ? null : `${count(running)} ${running === 1 ? "run is" : "runs are"} running`,
  ].filter((p): p is string => p !== null);
  const last = parts.pop();
  const joined = last === undefined ? null : parts.length === 0 ? last : `${parts.join(", ")} and ${last}`;
  const said = joined === null ? "Nothing needs you" : `${joined.charAt(0).toUpperCase()}${joined.slice(1)}`;
  return cut ? `${said}. Only the first ${pipelineLimit} pipelines are read.` : `${said}.`;
}

/** A Station counts as online when a request of it was seen in this long. The server records when it was last seen to the minute. */
export const onlineMinutes = 5;

export function stationsOnline(
  stations: readonly Schemas["StationInfo"][],
  now: number,
): { readonly online: number; readonly active: number } {
  const active = stations.filter((s) => s.revoked_at === undefined);
  return {
    online: active.filter(
      (s) => s.seen_at !== undefined && now - new Date(s.seen_at).getTime() < onlineMinutes * 60_000,
    ).length,
    active: active.length,
  };
}

/** duration writes a number of seconds the way a person says it: "48s", "3m 12s", "1h 05m". */
export function duration(total: number): string {
  const s = Math.round(total);
  if (s < 60) {
    return `${s}s`;
  }
  if (s < 3600) {
    return `${Math.floor(s / 60)}m ${String(s % 60).padStart(2, "0")}s`;
  }
  return `${Math.floor(s / 3600)}h ${String(Math.floor((s % 3600) / 60)).padStart(2, "0")}m`;
}

/** myRuns is the person's own newest runs: those a person started, and that person is the one signed in. */
export function myRuns(runs: readonly Run[], member: string, count: number): readonly Run[] {
  return runs.filter((r) => r.startedBy.kind === "person" && r.startedBy.id === member).slice(0, count);
}

/** recentlyChanged is the repositories changed most recently, newest first. */
export function recentlyChanged(repositories: readonly Repository[], count: number): readonly Repository[] {
  return [...repositories].sort((a, b) => b.updated_at.localeCompare(a.updated_at)).slice(0, count);
}
