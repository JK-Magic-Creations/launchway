import { useCallback, useEffect, useRef, useState } from "react";
import { useLivePoll } from "../homeLive";
import { launchApi, type LaunchLineView } from "../api/launch";
import { api } from "../api";
import type { Project } from "../api";

const recent = new Map<string, { at: number; p: Promise<LaunchLineView[]> }>();

/** One read of the lines for several cards: a second card asking for the same number within three seconds shares the first's call. */
function linesOnce(limit: number, background: boolean): Promise<LaunchLineView[]> {
  const key = String(limit);
  const hit = recent.get(key);
  if (hit && Date.now() - hit.at < 3000) return hit.p;
  const p = launchApi.lines(limit, background);
  recent.set(key, { at: Date.now(), p });
  p.catch(() => recent.delete(key));
  return p;
}

/** The launch lines of the latest runs, kept fresh. null until the first answer. */
export function useLaunchLines(limit = 12, every = 15000): LaunchLineView[] | null {
  const [lines, setLines] = useState<LaunchLineView[] | null>(null);
  const alive = useRef(true);
  const load = useCallback((bg: boolean) => linesOnce(limit, bg).then((l) => { if (alive.current) setLines(l); }).catch(() => { if (alive.current) setLines((p) => p ?? []); }), [limit]);
  useEffect(() => {
    alive.current = true;
    load(false);
    return () => { alive.current = false; };
  }, [load]);
  // The moment a Flight or a Launch changes; every `every` ms only while the live channel is not to be had.
  useLivePoll(["run", "launch", "clearance"], useCallback(() => { load(true); }, [load]), every);
  return lines;
}

/** How many different images the projects' runs built, or null while it is not known. Looks at the
 * first ten projects, newest images first; "10+" is never claimed, the count is of what was found. */
export function useImageCount(projects: Project[]): number | null {
  const [n, setN] = useState<number | null>(null);
  const key = projects.map((p) => p.name).join("\n");
  useEffect(() => {
    let alive = true;
    Promise.all(projects.slice(0, 10).map((p) => api.images({ project: p.name, limit: 100 }).then((d) => d.hits ?? []).catch(() => [])))
      .then((all) => {
        if (!alive) return;
        const digests = new Set(all.flat().filter((h) => h.kind !== "platform").map((h) => h.digest));
        setN(digests.size);
      });
    return () => { alive = false; };
  }, [key]); // eslint-disable-line react-hooks/exhaustive-deps
  return n;
}
