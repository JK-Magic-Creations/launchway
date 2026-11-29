import type { RunSummary } from "../../api";
import { defineWidget } from "../contract";
import { cancelFlight, mayOperate } from "../actions";
import { home } from "../api";
import { byScope, narrow } from "../legacy";
import type { HomeRunning } from "../../organizeApi";
import { terms } from "../../terms";

/** How far along a Flight is: its finished or skipped steps of all. */
function progress(r: RunSummary | undefined): number {
  if (!r || r.steps.length === 0) return 0;
  return Math.round((100 * r.steps.filter((s) => s.status === "succeeded" || s.status === "skipped").length) / r.steps.length);
}

export default defineWidget<HomeRunning[]>({
  id: "running",
  title: "{Runs} in the air",
  question: "What {runs} are running or waiting right now, and how far along is it?",
  sizes: ["m", "l"],
  levels: ["home", "project", "repository", "pipeline"],
  controls: { viewing: true, filters: ["repository", "branch"], asNumber: () => terms().say("{runs} in the air") },
  live: ["run", "clearance", "launch"],
  every: 10000,
  load: async (ctx, o) => {
    const data = await home(ctx.viewing === "mine" ? "mine" : "all", o.background);
    return narrow({ project: ctx.repository ?? "", branch: ctx.branch ?? "" }, byScope(ctx.viewing, ctx.viewer, data.running, (r) => r.project), (r) => r.project, (r) => r.branch);
  },
  show: {
    kind: "list",
    rows: (runs, ctx) => {
      const byId = new Map((ctx.local?.installation.runs ?? []).map((r) => [r.id, r]));
      return runs.map((r) => {
        const queued = r.status === "queued";
        return {
          key: r.id, status: r.waiting ? "wait" : queued ? "hold" : "run", title: `${r.project} #${r.number}`, href: `/runs/${r.id}`,
          detail: r.waiting ? terms().say("waiting for a {clearance}") : queued ? terms().say("waiting for a {runner}") : r.step ? `step ${r.step}` : "starting",
          time: { at: r.started_at || r.created_at, word: "for" as const },
          progress: queued ? undefined : progress(byId.get(r.id)),
          more: mayOperate(ctx, r.project) ? [cancelFlight(r)] : [],
        };
      });
    },
  },
  viewAll: () => "/activity?attention=running",
  empty: "Nothing is in the air.",
});
