import { useCallback } from "react";
import { home } from "../../dash/api";
import { clearances } from "../../dash/clearances";
import type { Context } from "../../dash/contract";
import type { Topic } from "../../homeLive";
import { useLoad, type Loaded } from "../../guided/useLoad";
import { terms } from "../../terms";

const TOPICS: Topic[] = ["run", "clearance", "launch"];

/** What the header sentence of Home counts, both from the server: the things the Needs you card lists under the page's
 * viewing, and the Clearances that wait on this person (the ones they may approve, whatever the viewing). */
export function useHomeCounts(ctx: Context | null): Loaded<{ needs: number; waiting: number; projects: number }> {
  const fn = useCallback(async (bg: boolean) => {
    if (!ctx) return new Promise<never>(() => undefined);
    const [h, mine] = await Promise.all([home(ctx, bg), clearances({ ...ctx, viewing: "all", project: undefined, repository: undefined }, bg)]);
    return { needs: h.needs.filter((n) => n.kind !== "decision").length + h.setup.length, waiting: mine.filter((a) => a.waits_on_me).length, projects: h.counts.projects ?? 0 }; // the server says which wait on this person
  }, [ctx]);
  return useLoad(fn, 10000, TOPICS);
}

/** "2 things need you · 1 Clearance waits on you": a part that is zero is left out; with neither, a calm sentence. */
export function homeSentence(needs: number, waiting: number): string {
  const parts: string[] = [];
  if (needs > 0) parts.push(`${needs} ${needs === 1 ? "thing needs" : "things need"} you`);
  if (waiting > 0) parts.push(`${waiting} ${terms().say(waiting === 1 ? "{Clearance}" : "{Clearances}")} ${waiting === 1 ? "waits" : "wait"} on you`);
  return parts.length ? parts.join(" · ") : "Nothing needs you.";
}
