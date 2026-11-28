// What a repository's page works out from its Flights and pull requests: plain functions, tested on their own.

import type { RunSummary } from "../../api";
import type { Pull } from "../../pullsApi";

export function median(xs: number[]): number {
  if (xs.length === 0) return 0;
  const s = [...xs].sort((a, b) => a - b);
  const m = s.length >> 1;
  return s.length % 2 ? s[m] : (s[m - 1] + s[m]) / 2;
}

const done = (r: RunSummary) => r.status === "succeeded" || r.status === "failed";
const seconds = (r: RunSummary) => (r.finished_at > 0 && r.started_at > 0 ? Math.max(0, (r.finished_at - r.started_at) / 1000) : 0);

export interface FlightStats {
  /** The newest Flight on the branch, whatever its state. */
  latest: RunSummary | null;
  /** Share of the finished Flights that passed, 0 to 1; null when none has finished. */
  rate: number | null;
  /** Median duration in seconds of the finished Flights; 0 when none. */
  medianSeconds: number;
  finished: number;
}

/** The Flights of one branch (newest first, as the server lists them): the newest, how many passed and how long they take. */
export function flightStats(runs: RunSummary[], branch: string): FlightStats {
  const on = runs.filter((r) => r.branch === branch && r.event !== "pull_request" && r.event !== "draft");
  const fin = on.filter(done);
  return {
    latest: on[0] ?? null,
    rate: fin.length ? fin.filter((r) => r.status === "succeeded").length / fin.length : null,
    medianSeconds: median(fin.map(seconds).filter((s) => s > 0)),
    finished: fin.length,
  };
}

/** The hours a pull request took from opening to merging, as a median over those merged; 0 when none was. */
export function pullCycleHours(pulls: Pull[]): number {
  return median(pulls.filter((p) => p.state === "merged" && p.merged_at).map((p) => (Date.parse(p.merged_at!) - Date.parse(p.created_at)) / 3600000).filter((h) => h >= 0));
}

/** "4m 12s", "1h 05m", "38s". */
export function span(seconds: number): string {
  const s = Math.round(seconds);
  if (s < 60) return `${s}s`;
  if (s < 3600) return `${Math.floor(s / 60)}m ${String(s % 60).padStart(2, "0")}s`;
  return `${Math.floor(s / 3600)}h ${String(Math.floor((s % 3600) / 60)).padStart(2, "0")}m`;
}

export type SecurityGroup = "code" | "secrets" | "dependencies" | "image" | "iac" | "other";

/** Which kind of check a finding came from, by the tool's name and whether it is about a secret. The server keeps
 * no category, so a tool nobody recognizes is counted as "other" rather than guessed. */
export function groupOf(f: { tool: string; secret?: boolean }): SecurityGroup {
  const t = f.tool.toLowerCase();
  if (f.secret || /gitleaks|trufflehog|secret/.test(t)) return "secrets";
  if (/checkov|tfsec|kics|terrascan|iac|terraform|kube-?linter|kubesec/.test(t)) return "iac";
  if (/image|container|docker/.test(t)) return "image";
  if (/osv|govulncheck|dependency|dep-?check|npm-?audit|pip-?audit|cargo-?audit|safety|sca|grype|trivy|snyk/.test(t)) return "dependencies";
  if (/semgrep|codeql|sast|gosec|bandit|eslint|sonar|staticcheck|brakeman|spotbugs|lint/.test(t)) return "code";
  return "other";
}
