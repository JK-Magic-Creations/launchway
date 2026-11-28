// What the Pipelines pages read: one row for each pipeline file of each repository, with the latest Flight of that
// file. There is no server list of pipelines: the files come from GET /projects/{name}/pipelines, the Flights from
// GET /runs (which names each Flight's pipeline_file), so the rows are put together here.

import { useCallback, useEffect, useState } from "react";
import { call, type RunSummary } from "../api";
import { elapsed } from "../format";
import { pipelinePath } from "../pipelineFiles";
import { tickOf, type Tick } from "../guided/decide";

/** The key in the address for the default pipeline file, which has an empty key (no file name can start with _). */
export const DEFAULT_KEY = "_default";
export const keyToPath = (key: string): string => (key === DEFAULT_KEY ? "" : key);
export const pathKey = (key: string): string => key || DEFAULT_KEY;
export const pipelineHref = (repo: string, key: string): string => `/projects/${encodeURIComponent(repo)}/pipelines/${encodeURIComponent(pathKey(key))}`;

export type StartKind = "push" | "tag" | "by hand" | "webhook" | "schedule" | "pull request" | "draft";

/** How a Flight was started: a push to a branch, a tag, a person (the form, the API, the command line or an agent
 * all start a manual Flight), a webhook, a schedule. The server marks no other kinds. */
export function startKind(r: Pick<RunSummary, "event" | "tag">): StartKind {
  if (r.event === "push") return r.tag ? "tag" : "push";
  if (r.event === "pull_request") return "pull request";
  if (r.event === "schedule" || r.event === "webhook" || r.event === "draft") return r.event;
  return "by hand";
}

export interface PRow {
  id: string;
  repo: string;
  key: string;
  name: string;
  path: string;
  triggers: string[];
  problem?: string;
  /** The Flights of this file seen in the window loaded, newest first. */
  runs: RunSummary[];
  latest: RunSummary | null;
}

export type PState = "running" | "waiting" | "passed" | "failed" | "canceled" | "never";

export function stateOfRow(r: RunSummary | null): PState {
  if (!r) return "never";
  if (r.status === "succeeded") return "passed";
  if (r.status === "failed") return "failed";
  if (r.status === "canceled") return "canceled";
  return r.waiting?.length ? "waiting" : "running";
}
export const stateWord: Record<PState, string> = { running: "running", waiting: "waiting", passed: "passed", failed: "failed", canceled: "canceled", never: "never run" };
export const tickClass = (t: Tick | string): string => (t === "ok" ? "ok" : t === "bad" ? "bad" : t === "run" ? "run" : t === "wait" ? "warn" : "idle");
export const stepClass = (s: string): string => (s === "succeeded" ? "ok" : s === "failed" ? "bad" : s === "running" || s === "leased" ? "run" : s === "waiting" ? "warn" : "idle");
export const runTone = (r: RunSummary): string => tickClass(tickOf(r));

/** A Flight's duration: how long it took, or has taken so far. */
export const took = (r: RunSummary | null, now: number): string => (r ? elapsed(r.started_at || r.created_at, r.finished_at, now) : "");

/** The rows of a page of GET /api/v1/pipelines: one for each pipeline file with its newest Flight. */
export function rowsOfPage(page: PipelineHeadRow[]): PRow[] {
  return page.map((h) => ({ id: `${h.project}/${pathKey(h.pipeline_file)}`, repo: h.project, key: h.pipeline_file, name: h.pipeline_file || "pipeline", path: pipelinePath(h.pipeline_file),
    triggers: [], runs: h.latest ? [h.latest] : [], latest: h.latest }));
}

export interface PipelineHeadRow { project: string; pipeline_file: string; latest: RunSummary | null }
export interface PipelineData { rows: PRow[]; loaded: boolean; capped: boolean; reload: () => void }

const PAGE = 200;
const MAX_PAGES = 25;

/** Every pipeline the caller may see (of a Project or a Repository when given), read a page at a time from the server's one
 * summary call, and read again every 30 seconds while the page is in view. */
export function usePipelineRows(scope: { project: string; repository: string }, enabled: boolean): PipelineData {
  const [state, setState] = useState<{ rows: PRow[]; loaded: boolean; capped: boolean }>({ rows: [], loaded: false, capped: false });
  const [tick, setTick] = useState(0);
  const reload = useCallback(() => setTick((n) => n + 1), []);
  const { project, repository } = scope;
  useEffect(() => {
    if (!enabled) return;
    let alive = true;
    (async () => {
      const all: PipelineHeadRow[] = [];
      let cursor = "";
      let capped = false;
      for (let n = 0; ; n++) {
        const q = new URLSearchParams({ limit: String(PAGE) });
        if (project) q.set("project", project);
        if (repository) q.set("repository", repository);
        if (cursor) q.set("cursor", cursor);
        const page = await call<{ pipelines: PipelineHeadRow[]; next_cursor?: string }>("GET", `/api/v1/pipelines?${q}`, undefined, { background: tick > 0 }).catch(() => null);
        if (!alive) return;
        if (!page) break;
        all.push(...(page.pipelines ?? []));
        cursor = page.next_cursor ?? "";
        if (!cursor) break;
        if (n + 1 >= MAX_PAGES) { capped = true; break; }
      }
      if (alive) setState({ rows: rowsOfPage(all), loaded: true, capped });
    })();
    return () => { alive = false; };
  }, [project, repository, enabled, tick]);
  useEffect(() => { const t = setInterval(() => { if (!document.hidden) reload(); }, 30000); return () => clearInterval(t); }, [reload]);
  return { ...state, reload };
}

// Stars are kept in this browser: the server stores favourites of repositories only, not of one pipeline.
const STARS = "lw-starred-pipelines";
export function readStars(): Set<string> {
  try { return new Set(JSON.parse(localStorage.getItem(STARS) ?? "[]") as string[]); } catch { return new Set(); }
}
export function toggleStar(id: string): Set<string> {
  const s = readStars();
  if (s.has(id)) s.delete(id); else s.add(id);
  try { localStorage.setItem(STARS, JSON.stringify([...s])); } catch { /* storage may be blocked */ }
  return s;
}
export function useStars(): [Set<string>, (id: string) => void] {
  const [stars, set] = useState(readStars);
  return [stars, (id) => set(toggleStar(id))];
}

/** The median of numbers, or null. */
export function median(xs: number[]): number | null {
  if (!xs.length) return null;
  const s = [...xs].sort((a, b) => a - b);
  return s[Math.floor((s.length - 1) / 2)];
}
export function percentile(xs: number[], p: number): number | null {
  if (!xs.length) return null;
  const s = [...xs].sort((a, b) => a - b);
  return s[Math.min(s.length - 1, Math.ceil(p * s.length) - 1)];
}
