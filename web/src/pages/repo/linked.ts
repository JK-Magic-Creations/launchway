import { useCallback, useEffect, useState } from "react";
import { repoListApi, type RepoRow } from "../../repoListApi";
import { api, type Project, type RunSummary } from "../../api";
import { useLoad } from "../../guided/useLoad";
import { pullsApi, type Pull } from "../../pullsApi";

/** What the server knows about a hosted repository beyond Git: the Repository (its Flight project) that reads a
 * pipeline from it, the Project it is filed in, its last Flight and whether the person follows it. */
export interface Linked {
  row: RepoRow | null;
  /** The name of the Repository whose Flights run for this one; "" when nothing runs for it yet. */
  project: string;
  loaded: boolean;
  setStarred: (on: boolean) => void;
}

export function useLinked(path: string): Linked {
  const [state, setState] = useState<{ path: string; row: RepoRow | null } | null>(null);
  useEffect(() => {
    let live = true;
    repoListApi.one(path).then((row) => { if (live) setState({ path, row }); }).catch(() => { if (live) setState({ path, row: null }); });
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

const pullsCache = new Map<string, { at: number; p: Promise<Pull[]> }>();

/** The open pull requests of a repository: the one source both the tab's count and the Overview's card read, shared for
 * a few seconds between whatever on the page asks. null until known. */
export function useOpenPulls(path: string): Pull[] | null {
  const [got, setGot] = useState<{ path: string; list: Pull[] } | null>(null);
  useEffect(() => {
    let live = true;
    let hit = pullsCache.get(path);
    if (!hit || Date.now() - hit.at > 5000) {
      hit = { at: Date.now(), p: pullsApi.list(path, { state: "open" }).then((r) => r.items).catch(() => [] as Pull[]) };
      pullsCache.set(path, hit);
    }
    hit.p.then((list) => { if (live) setGot({ path, list }); });
    return () => { live = false; };
  }, [path]);
  return got?.path === path ? got.list : null;
}
