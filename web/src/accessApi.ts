// Access to running workloads from the browser: what the signed-in person may do with the pods of a Launch, the events
// and description of a pod, and a session (a shell, a debug container or a port). These mirror internal/api/workload_access.go.
// The server reaches nothing: a launch runner in the cluster's network takes each session over its outbound channel.

import { call } from "./api";

export type AccessKind = "view" | "forward" | "shell" | "debug";

export interface AccessView {
  view: boolean; forward: boolean; shell: boolean; debug: boolean;
  /** The environment counts as production: forward, shell and debug need a grant that names it exactly, and a session asks why. */
  production: boolean;
  shell_read_only?: boolean;
  reason_needed: boolean;
  /** A shell or debug session is recorded. */
  record: boolean;
  /** What the person would need, for each permission they lack (keys are access.view and so on). */
  why?: Record<string, string>;
  idle_seconds: number;
  max_seconds: number;
}

export interface PodEvent { pod: string; type: string; reason: string; message: string; count: number; last: number }

export interface SessionOut { id: string; kind: string; expires_at: number; read_only: boolean; recorded: boolean; url?: string }
export interface SessionRow { id: string; kind: string; actor: string; project: string; airfield: string; run_id: string; deployment: string; state: string; error?: string; started_at: number; ended_at?: number }

/** What a session's server-sent stream carries: "o" is output in base64, "e" a notice from the runner, "x" an exit code, "c" a debug container. */
export interface OutFrame { o?: string; e?: string; x?: number; c?: string }

export interface OpenBody { kind: "exec" | "debug" | "forward"; pod: string; container?: string; reason?: string; tty?: boolean; cols?: number; rows?: number; read_only?: boolean; port?: number; mode?: "http" | "tcp"; image?: string }

/** One grant the server was configured with: who, which environments, which permissions. */
export interface GrantRow { group?: string; user?: string; permissions: string[]; environments: string[]; projects?: string[]; read_only?: boolean; production_exact: string[] }
export interface GrantsView {
  grants: GrantRow[];
  limits: { idle_seconds: number; max_seconds: number; sessions_per_user: number; record: boolean; recording_retention_days: number; forward_window_seconds: number };
}

const base = (run: string, dep: string) => `/api/v1/runs/${encodeURIComponent(run)}/deployments/${encodeURIComponent(dep)}`;

/** The words for each permission, as a person reads them. */
export const PERMISSION_WORD: Record<string, string> = {
  "access.view": "Read logs, events and a description",
  "access.forward": "Open a pod's port",
  "access.shell": "Open a terminal in a pod",
  "access.debug": "Add a debug container",
};

export const accessApi = {
  view: (run: string, dep: string) => call<AccessView>("GET", `${base(run, dep)}/access`),
  events: (run: string, dep: string, pod?: string) =>
    call<{ events: PodEvent[]; notes?: string[] }>("GET", `${base(run, dep)}/inspect/events${pod ? "?pod=" + encodeURIComponent(pod) : ""}`),
  describe: (run: string, dep: string, pod: string) =>
    call<{ pod: string; text: string }>("GET", `${base(run, dep)}/inspect/describe?pod=${encodeURIComponent(pod)}`),
  open: (run: string, dep: string, body: OpenBody) => call<SessionOut>("POST", `${base(run, dep)}/access/sessions`, body),
  close: (sid: string) => call<void>("DELETE", `/api/v1/access/sessions/${encodeURIComponent(sid)}`),
  /** What the person typed (base64) or the terminal's new size. */
  input: (sid: string, frame: { i?: string; r?: [number, number] }) => call<void>("POST", `/api/v1/access/sessions/${encodeURIComponent(sid)}/input`, frame),
  streamUrl: (sid: string) => `/api/v1/access/sessions/${encodeURIComponent(sid)}/stream`,
  sessions: () => call<{ sessions: SessionRow[] }>("GET", "/api/v1/access/sessions"),
  recordingHref: (sid: string) => `/api/v1/access/sessions/${encodeURIComponent(sid)}/recording`,
  grants: () => call<GrantsView>("GET", "/api/v1/access/grants"),
};

/** The text for a person who lacks a permission: the server's own sentence, ended with a full stop. */
export function whyNot(v: AccessView | null, perm: string): string {
  const w = v?.why?.[perm];
  if (!w) return "";
  return (w.startsWith("access.") ? w : w[0].toUpperCase() + w.slice(1)) + (/[.!?)]$/.test(w) ? "" : ".");
}

export function minutes(seconds: number): string {
  const m = Math.round(seconds / 60);
  return m >= 120 && m % 60 === 0 ? `${m / 60} hours` : m === 60 ? "1 hour" : `${m} minutes`;
}

export const b64 = (s: string): string => {
  const bytes = new TextEncoder().encode(s);
  let bin = "";
  for (const b of bytes) bin += String.fromCharCode(b);
  return btoa(bin);
};
export const unb64 = (s: string): Uint8Array => Uint8Array.from(atob(s), (c) => c.charCodeAt(0));
