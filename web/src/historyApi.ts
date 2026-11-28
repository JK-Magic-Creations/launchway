import { ApiError, call, type RunSummary } from "./api";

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

/** What the installation keeps of finished Flights and of the audit trail (internal/engine/history.go). */
export interface HistoryPolicy {
  run_days: number; archive: "auto" | "on" | "off"; archive_active: boolean; audit_days: number; pruning: boolean;
  overrides: { project: string; run_days: number }[]; updated_at?: number; updated_by?: string;
}

/** What pruning would remove now, and removes nothing. */
export interface HistoryPreview {
  pruning: boolean; blocked?: string;
  sorties: { count: number; oldest_created_at?: number; would_archive: boolean; examined: number; at_least: boolean; run_days: number };
  audit: { count: number; oldest_at?: number; audit_days: number };
}

export interface HistoryChange { run_days?: number; archive?: string; audit_days?: number; pruning?: boolean; project?: string }

/** The archived Flight as its bundle's head gives it: the Flight, its events, decisions, tests and audit entries. */
export interface ArchivedView {
  index: ArchivedRun & { archived_at: number };
  run: Record<string, unknown> | null;
  events: Record<string, unknown>[]; decisions: Record<string, unknown>[]; tests: Record<string, unknown>[]; audit: Record<string, unknown>[];
  log_lines: Record<string, Record<string, number>>;
}

export interface LogHit { run: string; project: string; number: number; step: string; attempt: number; seq: number; at: number; stream: string; text: string }
export interface LogSearchDone { runs_searched: number; matches: number; truncated: boolean }
export interface LogSearchQuery { q: string; project?: string; branch?: string; days?: number; max_runs?: number; max_matches?: number }

export interface AuditCheck {
  ok: boolean; entries: number; chained: number; pending: number;
  head?: { id: number; hash: string }; break?: { id: number; reason: string };
}

const enc = encodeURIComponent;

export const historyAdminApi = {
  archive: (q: RunSearch) => call<ArchivedRun[]>("GET", "/api/v1/archive?" + params(q)),
  archived: (id: string) => call<ArchivedView>("GET", `/api/v1/archive/${enc(id)}`),
  archivedLogs: (id: string, step: string, attempt = 0, after = 0, q = "") =>
    call<{ attempt: number; lines: { seq: number; at: number; stream: string; text: string }[] }>("GET",
      `/api/v1/archive/${enc(id)}/logs?step=${enc(step)}&attempt=${attempt}&after=${after}&limit=500${q ? `&q=${enc(q)}` : ""}`),
  policy: () => call<HistoryPolicy>("GET", "/api/v1/history/policy"),
  setPolicy: (c: HistoryChange) => call<HistoryPolicy>("PUT", "/api/v1/history/policy", c),
  preview: () => call<HistoryPreview>("GET", "/api/v1/history/preview"),
  verifyAudit: () => call<AuditCheck>("GET", "/api/v1/audit/verify"),
};

/** Searches the logs of recent Flights. The server streams one JSON line per hit and a last line with the totals; the
 * reader stops at the limit it was given, so a page never holds more than it shows. */
export async function searchLogs(q: LogSearchQuery, onHit: (h: LogHit) => void, signal?: AbortSignal): Promise<LogSearchDone> {
  const p = new URLSearchParams();
  for (const [k, v] of Object.entries(q)) if (v) p.set(k, String(v));
  const resp = await fetch("/api/v1/log-search?" + p.toString(), { credentials: "same-origin", signal });
  if (!resp.ok) {
    let msg = resp.statusText;
    try { msg = ((await resp.json()) as { error?: string }).error ?? msg; } catch { /* not JSON */ }
    throw new ApiError(resp.status, msg);
  }
  const reader = resp.body?.getReader();
  if (!reader) throw new Error("The browser cannot read the stream.");
  const dec = new TextDecoder();
  let buf = "";
  let done: LogSearchDone = { runs_searched: 0, matches: 0, truncated: false };
  const line = (s: string) => {
    if (!s.trim()) return;
    const o = JSON.parse(s) as { hit?: LogHit; done?: LogSearchDone; error?: string };
    if (o.hit) onHit(o.hit);
    else if (o.done) done = o.done;
    else if (o.error) throw new Error(o.error);
  };
  for (;;) {
    const r = await reader.read();
    if (r.done) break;
    buf += dec.decode(r.value, { stream: true });
    const parts = buf.split("\n");
    buf = parts.pop() ?? "";
    parts.forEach(line);
  }
  line(buf);
  return done;
}
