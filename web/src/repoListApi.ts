// The Repositories list in one answer (internal/api/repo_list.go): each Repository the person may see with its
// Project, its last Flight on the default branch and its open pull requests.

import { call } from "./api";

export interface RepoRowLast { id: string; number: number; status: string; created_at: number; finished_at?: number; actor?: string }

export interface RepoRow {
  name?: string; path?: string; url?: string; host: string; default_branch?: string; visibility?: string; archived?: boolean;
  language?: string; project?: string; project_name?: string; last?: RepoRowLast; history: string[]; running: number; needs: number;
  open_pulls: number; updated_at: number; mine: boolean; starred: boolean; error?: string;
}

/** The word a row is known by: its Repository name, or its hosted path when no Flight runs for it yet. */
export const rowName = (r: RepoRow) => r.name || r.path || "";

/** Where a row opens: a hosted repository's own pages, else the page of the connected Repository. */
export const rowHref = (r: RepoRow) => (r.path ? `/repositories/${r.path.split("/").map(encodeURIComponent).join("/")}` : `/projects/${encodeURIComponent(r.name ?? "")}`);

/** The item a person follows or stops following (POST /api/v1/me/favorites). */
export const rowFavorite = (r: RepoRow) => (r.path ? `repository:${r.path}` : `project:${r.name}`);

export const repoListApi = {
  list: (background = false) => call<{ items: RepoRow[] }>("GET", "/api/v1/repository-list", undefined, { background }).then((r) => r.items),
  star: (item: string, on: boolean) => call<{ favorites: string[] }>("POST", "/api/v1/me/favorites", { item, on }),
  create: (b: { owner: string; name: string; visibility: string; default_branch?: string }) => call<{ path: string }>("POST", "/api/v1/repositories", b),
};
