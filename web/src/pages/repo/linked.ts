import { useCallback, useEffect, useState } from "react";
import { repoListApi, type RepoRow } from "../../repoListApi";
import { api, type Project, type RunSummary } from "../../api";
import { useLoad } from "../../guided/useLoad";

/** What the server knows about a hosted repository beyond Git: the Repository (its Flight project) that reads a
 * pipeline from it, the Project it is filed in, its last Flight and whether the person follows it. */
export interface Linked {
  row: RepoRow | null;
  /** The name of the Repository whose Flights run for this one; "" when nothing runs for it yet. */
  project: string;
  loaded: boolean;
  setStarred: (on: boolean) => void;
}

const cache = new Map<string, { at: number; row: RepoRow | null }>();

export function useLinked(path: string): Linked {
  const [state, setState] = useState<{ path: string; row: RepoRow | null } | null>(() => {
    const c = cache.get(path);
    return c && Date.now() - c.at < 10000 ? { path, row: c.row } : null;
  });
  useEffect(() => {
    let live = true;
    repoListApi.list(true).then((rows) => {
      const row = rows.find((r) => r.path === path) ?? null;
      cache.set(path, { at: Date.now(), row });
      if (live) setState({ path, row });
    }).catch(() => { if (live) setState({ path, row: null }); });
    return () => { live = false; };
  }, [path]);
  const row = state?.path === path ? state.row : null;
  return {
    row, project: row?.name ?? "", loaded: state?.path === path,
    setStarred: (on) => setState((s) => (s && s.row ? { ...s, row: { ...s.row, starred: on } } : s)),
  };
}

/** The Repository (Flight project) itself, for what needs its settings: the editor rights, the address, the pipeline. */
export function useProject(name: string): Project | null {
  const [p, setP] = useState<{ name: string; p: Project } | null>(null);
  useEffect(() => {
    if (!name) return;
    let live = true;
    api.project(name).then((x) => { if (live) setP({ name, p: x }); }).catch(() => { /* a Repository the person may not read: nothing to offer */ });
    return () => { live = false; };
  }, [name]);
  return p?.name === name ? p.p : null;
}

/** The Flights of a Repository, newest first (the last hundred), read again now and then; none when nothing runs for it. */
export function useProjectRuns(project: string, every = 15000) {
  const fn = useCallback((bg: boolean) => (project ? api.runs({ project, limit: 100 }, bg) : Promise.resolve([] as RunSummary[])), [project]);
  return useLoad<RunSummary[]>(fn, every);
}
