// What the Repositories list works out from its rows: the status word, the tabs, the filters, the order and the page.
// Plain functions, so the rules are tested without drawing the page.

import { rowName, type RepoRow } from "./repoListApi";
import { stateOf, type State } from "./kit/Status";
import type { RunStatus } from "./api";

export type RowState = "ok" | "bad" | "warn" | "run" | "idle";

/** The one word and state a row shows in its Status column. */
export function rowStatus(r: RepoRow): { state: RowState; word: string } {
  if (r.error) return { state: "bad", word: "Cannot be reached" };
  if (r.running > 0 || r.last?.status === "running" || r.last?.status === "queued") return { state: "run", word: "Building" };
  if (r.last?.status === "failed") return { state: "bad", word: "Needs a look" };
  if (r.needs > 0 || r.last?.status === "waiting") return { state: "warn", word: "Waiting" };
  if (r.last?.status === "succeeded") return { state: "ok", word: "Healthy" };
  return { state: "idle", word: r.name ? "No Flights yet" : "Not connected" };
}

/** The state of a row in the shared status vocabulary (the disc and the chip the whole product uses), so its Status column says
 * what a Flight, a step or a pipeline says. A repository nothing was ever run for is "Not started". */
export function rowState(r: RepoRow): State {
  if (r.error) return "warn";
  if (r.running > 0 || r.last?.status === "running") return "run";
  const last = r.last ? stateOf(r.last.status as RunStatus) : "idle";
  if (last === "bad") return "bad";
  if (r.needs > 0) return "wait";
  return last;
}

/** The short name of a Git host: the built-in one is "Hosted here", well-known hosts are named, any other keeps its address
 * without a leading "www.". */
export function hostLabel(host: string): string {
  const h = host.trim().toLowerCase();
  if (!h) return "";
  if (h === "launchway" || (typeof location !== "undefined" && (h === location.host.toLowerCase() || h === location.hostname.toLowerCase()))) return "Hosted here";
  const known: Record<string, string> = { "github.com": "GitHub", "gitlab.com": "GitLab", "bitbucket.org": "Bitbucket", "codeberg.org": "Codeberg" };
  return known[h.replace(/^www\./, "")] ?? h.replace(/^www\./, "");
}

export const failing = (r: RepoRow) => rowStatus(r).state === "bad";

export type GlobalTab = "all" | "mine" | "starred" | "visited" | "unassigned";
export type ProjectTab = "all" | "home" | "shared" | "failing";
export type Sort = "activity" | "name" | "failing" | "pulls";

export const GLOBAL_TABS: { id: GlobalTab; label: string }[] = [
  { id: "all", label: "All" }, { id: "mine", label: "Mine" }, { id: "starred", label: "Starred" }, { id: "visited", label: "Last visited" }, { id: "unassigned", label: "Unassigned" },
];
export const PROJECT_TABS: { id: ProjectTab; label: string }[] = [{ id: "all", label: "All" }, { id: "home", label: "Home here" }, { id: "shared", label: "Shared" }, { id: "failing", label: "Failing" }];

/** The Project a repository is at home in: the inventory's home Project, else the one it is filed in. */
export const homeOf = (r: RepoRow) => r.home_project || r.project || "";
/** In a Project: its own (home here) or one it uses that is at home elsewhere (shared). */
export const inProject = (r: RepoRow, unit: string) => r.project === unit || (r.projects ?? []).includes(unit);
export const isShared = (r: RepoRow, unit: string) => inProject(r, unit) && homeOf(r) !== unit;
/** The inventory said anything about Projects: only then are the tabs Home here and Shared meaningful. */
export const hasMembership = (rows: RepoRow[]) => rows.some((r) => (r.projects ?? []).length > 0);
export const SORTS: { id: Sort; label: string }[] = [
  { id: "activity", label: "Last activity" }, { id: "name", label: "Name" }, { id: "failing", label: "Failing first" }, { id: "pulls", label: "Open pull requests" },
];
export const PAGE_SIZE = 25;

export interface Filters { unit?: string; tab: string; q: string; project: string; host: string; language: string; sort: Sort; visited: string[] }

export function applyFilters(rows: RepoRow[], f: Filters): RepoRow[] {
  const q = f.q.trim().toLowerCase();
  const out = rows.filter((r) => {
    if (f.tab === "mine" && !r.mine) return false;
    if (f.tab === "starred" && !r.starred) return false;
    if (f.tab === "visited" && !f.visited.includes(rowName(r))) return false;
    if (f.tab === "unassigned" && r.project) return false;
    if (f.tab === "failing" && !failing(r)) return false;
    if (f.tab === "home" && f.unit && (!inProject(r, f.unit) || isShared(r, f.unit))) return false;
    if (f.tab === "shared" && f.unit && !isShared(r, f.unit)) return false;
    if (f.project === "none" ? !!r.project : f.project && r.project !== f.project) return false;
    if (f.host && hostLabel(r.host) !== f.host) return false;
    if (f.language && r.language !== f.language) return false;
    if (q && !`${rowName(r)} ${r.path ?? ""} ${r.host} ${r.language ?? ""} ${r.project_name ?? ""}`.toLowerCase().includes(q)) return false;
    return true;
  });
  const byName = (a: RepoRow, b: RepoRow) => rowName(a).localeCompare(rowName(b));
  const cmp: Record<Sort, (a: RepoRow, b: RepoRow) => number> = {
    activity: (a, b) => b.updated_at - a.updated_at || byName(a, b),
    name: byName,
    failing: (a, b) => Number(failing(b)) - Number(failing(a)) || b.updated_at - a.updated_at || byName(a, b),
    pulls: (a, b) => b.open_pulls - a.open_pulls || byName(a, b),
  };
  const sorted = [...out].sort(cmp[f.sort]);
  if (f.tab === "visited") sorted.sort((a, b) => f.visited.indexOf(rowName(a)) - f.visited.indexOf(rowName(b)));
  return sorted;
}

export function distinct(rows: RepoRow[], pick: (r: RepoRow) => string | undefined): string[] {
  return [...new Set(rows.map(pick).filter((x): x is string => !!x))].sort((a, b) => a.localeCompare(b));
}

// ---- what the person opened lately: kept in this browser only ----

const VISITED = "launchway.repositories.visited";

export function readVisited(): string[] {
  try { const v = JSON.parse(localStorage.getItem(VISITED) ?? "[]"); return Array.isArray(v) ? v.filter((x) => typeof x === "string") : []; } catch { return []; }
}

/** Remember a repository was opened: the newest first, at most twenty. */
export function recordVisit(name: string): void {
  if (!name) return;
  try { localStorage.setItem(VISITED, JSON.stringify([name, ...readVisited().filter((x) => x !== name)].slice(0, 20))); } catch { /* private window: the tab is simply empty */ }
}
