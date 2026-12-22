// What Home reads: the repositories, pipelines and their runs, Stations, members and keys of the Organization, each from an
// operation of the contract. Each read stands alone, so a card whose read the person may not make is left out and the others
// still show.
import { memberCall } from "../../access/operatorCall.ts";
import type { Schemas } from "../../api/contract.gen.ts";
import type { ApiError } from "../../api/http.ts";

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
};

/** The most pipelines whose runs are read, and the most runs read of each: Home sums up recent work, it does not page through
 * all of it. A pipeline list longer than this is cut, and Home says so. */
export const pipelineLimit = 6;
const runsPerPipeline = 20;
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
    ref: f.ref,
    commit: f.commit ?? null,
    startedBy: f.started_by,
    createdAt: f.created_at,
    startedAt: f.started_at ?? null,
    finishedAt: f.finished_at ?? null,
  };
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
      return flights.items.map((f) => runOf(p, f));
    }),
  );
  const runs = lists.flat().sort((a, b) => b.createdAt.localeCompare(a.createdAt));
  const pipelineList = live.map((p) => ({
    name: p.name,
    repository: nameFromAddress(p.repository_url),
    file: p.definition_path,
  }));
  return {
    pipelines: live.length,
    pipelineList,
    runs,
    cut: live.length > read.length || data.next_cursor !== undefined,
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
  };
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

const day = 86_400_000;

/** A sum of the runs of the last seven days. */
type Week = {
  readonly total: number;
  readonly finished: number;
  readonly succeeded: number;
  readonly failed: number;
  /** The median time of the runs that finished, in seconds; null when none did. */
  readonly medianSeconds: number | null;
};

function seconds(run: Run): number | null {
  if (run.startedAt === null || run.finishedAt === null) {
    return null;
  }
  const s = (new Date(run.finishedAt).getTime() - new Date(run.startedAt).getTime()) / 1000;
  return Number.isNaN(s) || s < 0 ? null : s;
}

export function weekOfRuns(runs: readonly Run[], now: number): Week {
  const recent = runs.filter((r) => now - new Date(r.createdAt).getTime() < 7 * day);
  const done = recent.filter((r) => r.status === "succeeded" || r.status === "failed");
  const times = recent
    .map(seconds)
    .filter((s): s is number => s !== null)
    .sort((a, b) => a - b);
  const middle = Math.floor(times.length / 2);
  const median =
    times.length === 0
      ? null
      : times.length % 2 === 1
        ? (times[middle] ?? null)
        : ((times[middle - 1] ?? 0) + (times[middle] ?? 0)) / 2;
  return {
    total: recent.length,
    finished: done.length,
    succeeded: done.filter((r) => r.status === "succeeded").length,
    failed: done.filter((r) => r.status === "failed").length,
    medianSeconds: median,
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

/** failedRuns is the runs of the last seven days that failed, newest first. */
export function failedRuns(runs: readonly Run[], now: number): readonly Run[] {
  return runs.filter((r) => r.status === "failed" && now - new Date(r.createdAt).getTime() < 7 * day);
}

/** The newest runs of one pipeline of these runs, which are newest first. */
export function runsOf(runs: readonly Run[], pipeline: string, count: number): readonly Run[] {
  return runs.filter((r) => r.pipeline === pipeline).slice(0, count);
}

/** stillFailing says whether a failed run is what its pipeline last came to: no run of it that finished after this one passed. */
export function stillFailing(runs: readonly Run[], run: Run): boolean {
  return !runs.some((r) => r.pipeline === run.pipeline && r.status === "succeeded" && r.createdAt > run.createdAt);
}

/** recentlyChanged is the repositories changed most recently, newest first. */
export function recentlyChanged(repositories: readonly Repository[], count: number): readonly Repository[] {
  return [...repositories].sort((a, b) => b.updated_at.localeCompare(a.updated_at)).slice(0, count);
}

/** changedToday counts the repositories changed in the last day. */
export function changedToday(repositories: readonly Repository[], now: number): number {
  return repositories.filter((r) => now - new Date(r.updated_at).getTime() < day).length;
}
