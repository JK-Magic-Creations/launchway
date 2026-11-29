// The Repositories list in one answer (internal/api/repo_list.go): each Repository the person may see with its
// Project, its last Flight on the default branch and its open pull requests.

import { call } from "./api";

export interface RepoRowLast { id: string; number: number; status: string; created_at: number; finished_at?: number; actor?: string }

export interface RepoRow {
  name?: string; path?: string; url?: string; host: string; default_branch?: string; visibility?: string; archived?: boolean;
  language?: string; project?: string; project_name?: string; cmdb_id?: string; home_project?: string; projects?: string[]; last?: RepoRowLast; history: string[]; running: number; needs: number;
  open_pulls: number; updated_at: number; mine: boolean; starred: boolean; error?: string;
  /** What the Git host says it is for, when it says; how many pipelines have run for it; the step that failed first in the last Flight when that failed. */
  description?: string; pipelines: number; failed_step?: string;
}

/** The word a row is known by: its Repository name, or its hosted path when no Flight runs for it yet. */
export const rowName = (r: RepoRow) => r.name || r.path || "";

/** Where a row opens: a hosted repository's own pages, else the page of the connected Repository. */
export const rowHref = (r: RepoRow) => (r.path ? `/repositories/${r.path.split("/").map(encodeURIComponent).join("/")}` : `/projects/${encodeURIComponent(r.name ?? "")}`);

/** The item a person follows or stops following (POST /api/v1/me/favorites). */
export const rowFavorite = (r: RepoRow) => (r.path ? `repository:${r.path}` : `project:${r.name}`);

const inflight = new Map<string, { at: number; p: Promise<RepoRow | null> }>();

export const repoListApi = {
  /** Every row, read in pages of 500 until the server says there is no next one. */
  list: async (background = false) => {
    const out: RepoRow[] = [];
    for (let cursor = ""; ;) {
      const q = new URLSearchParams({ limit: "500", ...(cursor ? { cursor } : {}) });
      const r = await call<{ items: RepoRow[]; next?: string }>("GET", `/api/v1/repository-list?${q}`, undefined, { background });
      out.push(...r.items);
      if (!r.next || out.length > 20000) return out;
      cursor = r.next;
    }
  },
  /** The row of one hosted repository: one request, shared by whatever on the page asks for it at the same time. */
  one: (path: string, background = true): Promise<RepoRow | null> => {
    const hit = inflight.get(path);
    if (hit && Date.now() - hit.at < 5000) return hit.p;
    const p = call<{ items: RepoRow[] }>("GET", `/api/v1/repository-list?${new URLSearchParams({ path })}`, undefined, { background }).then((r) => r.items.find((x) => x.path === path) ?? null);
    inflight.set(path, { at: Date.now(), p });
    p.catch(() => inflight.delete(path));
    return p;
  },
  star: (item: string, on: boolean) => call<{ favorites: string[] }>("POST", "/api/v1/me/favorites", { item, on }),
  create: (b: { owner: string; name: string; visibility: string; default_branch?: string }) => call<{ path: string }>("POST", "/api/v1/repositories", b),
};
