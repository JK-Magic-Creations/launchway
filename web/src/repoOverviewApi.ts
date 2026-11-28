// The calls the repository Overview makes beyond the code browser: recent activity, languages by share, contributors
// (internal/api/forge_overview.go).

import { call } from "./api";

export interface ActivityItem {
  id: string; kind: string; at: number; actor?: string; repository: string; title?: string; ref?: string; number?: number; project?: string; status?: string; version?: string;
}
export interface Language { name: string; bytes: number; files: number; share: number }
export interface Contributor { name: string; email: string; commits: number; first: string; last: string }
export interface ContributorsAnswer { state: "done" | "computing" | "failed"; period: string; commit: string; contributors?: Contributor[]; walked?: number; at_least?: boolean; stale?: boolean; error?: string }

const base = (path: string) => `/api/v1/repositories/${path.split("/").map(encodeURIComponent).join("/")}`;

export const repoOverviewApi = {
  activity: (path: string, limit = 8) => call<{ items: ActivityItem[] }>("GET", `${base(path)}/activity?limit=${limit}`).then((r) => r.items),
  languages: (path: string) => call<{ languages: Language[] }>("GET", `${base(path)}/languages`).then((r) => r.languages),
  contributors: (path: string, period = "90d") => call<ContributorsAnswer>("GET", `${base(path)}/contributors?period=${period}`),
};
