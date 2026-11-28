import { call, type RunSummary } from "./api";

/** An archived run's index row: a run that was pruned and kept as a bundle (docs/guide/history.md). */
export interface ArchivedRun {
  run_id: string; project: string; number: number; pipeline_file?: string; branch?: string; tag?: string; sha?: string; actor?: string;
  event?: string; status: string; created_at: number; started_at: number; finished_at: number; bundle_digest: string; bundle_bytes: number;
}

export interface RunSearch {
  project?: string; status?: string; lane?: string; branch?: string; tag?: string; actor?: string; commit?: string;
  pipeline_file?: string; from?: string; to?: string; limit?: number;
}

function params(q: RunSearch): string {
  const p = new URLSearchParams();
  for (const [k, v] of Object.entries(q)) if (v) p.set(k, String(v));
  return p.toString();
}

export const historyApi = {
  runs: (q: RunSearch, background = false) => call<RunSummary[]>("GET", "/api/v1/runs?" + params(q), undefined, { background }),
  keep: (id: string, kept: boolean) => call<{ kept: boolean }>("PUT", `/api/v1/runs/${encodeURIComponent(id)}/keep`, { kept }),
};
