// What the Pipelines pages read: one row for each pipeline file of each repository, with the latest Flight of that
// file. There is no server list of pipelines: the files come from GET /projects/{name}/pipelines, the Flights from
// GET /runs (which names each Flight's pipeline_file), so the rows are put together here.

import { useCallback, useEffect, useState } from "react";
import { api, type Project, type RunSummary } from "../api";
import { elapsed } from "../format";
import { pipelineList, pipelinePath, runFileKey, type PipelineInfo } from "../pipelineFiles";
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

/** Puts the rows together from repositories, the pipeline files of each and the Flights. */
export function buildRows(repos: { name: string }[], files: Record<string, PipelineInfo[]>, runs: RunSummary[]): PRow[] {
  const byKey = new Map<string, RunSummary[]>();
  for (const r of runs) {
    const k = `${r.project}\u0000${runFileKey(r)}`;
    byKey.set(k, [...(byKey.get(k) ?? []), r]);
  }
  const rows: PRow[] = [];
  const seen = new Set<string>();
  const add = (repo: string, f: PipelineInfo) => {
    const k = `${repo}\u0000${f.key}`;
    if (seen.has(k)) return;
    seen.add(k);
    const rs = (byKey.get(k) ?? []).slice().sort((a, b) => b.created_at - a.created_at);
    rows.push({ id: `${repo}/${pathKey(f.key)}`, repo, key: f.key, name: f.key || "pipeline", path: f.path || pipelinePath(f.key), triggers: f.triggers ?? [], problem: f.problem, runs: rs, latest: rs[0] ?? null });
  };
  for (const p of repos) {
    const list = files[p.name];
    if (list?.length) list.forEach((f) => add(p.name, f));
    else add(p.name, { key: "", path: pipelinePath(""), name: "pipeline", triggers: [] });
  }
  // A Flight of a file that is no longer in the repository still has its row, so its history is reachable.
  for (const k of byKey.keys()) {
    const [repo, key] = k.split("\u0000");
    if (repos.some((p) => p.name === repo)) add(repo, { key, path: pipelinePath(key), name: key || "pipeline", triggers: [] });
  }
  return rows;
}

export interface PipelineData { rows: PRow[]; loaded: boolean; reload: () => void }

/** Every pipeline of the given repositories with its Flights; refreshes every 15 seconds. */
export function usePipelineRows(repos: Project[], enabled: boolean): PipelineData {
  const [state, setState] = useState<{ rows: PRow[]; loaded: boolean }>({ rows: [], loaded: false });
  const [tick, setTick] = useState(0);
  const key = repos.map((p) => p.name).join("\n");
  const reload = useCallback(() => setTick((n) => n + 1), []);
  useEffect(() => {
    if (!enabled) return;
    let alive = true;
    const names = key ? key.split("\n") : [];
    (async () => {
      const [runs, listed] = await Promise.all([
        api.runs({ limit: 500 }, tick > 0).catch(() => [] as RunSummary[]),
        Promise.all(names.map((n) => pipelineList(n).then((l) => [n, l] as const, () => [n, [] as PipelineInfo[]] as const))),
      ]);
      if (alive) setState({ rows: buildRows(names.map((name) => ({ name })), Object.fromEntries(listed), runs), loaded: true });
    })();
    return () => { alive = false; };
  }, [key, enabled, tick]);
  useEffect(() => { const t = setInterval(reload, 15000); return () => clearInterval(t); }, [reload]);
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
