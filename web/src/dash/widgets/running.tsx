import { defineWidget } from "../contract";
import { cancelFlight, mayOperate } from "../actions";
import { home } from "../api";
import type { HomeRunning } from "../../organizeApi";
import { terms } from "../../terms";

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
    return (await home(ctx, o.background)).running;
  },
  show: {
    kind: "list",
    rows: (runs, ctx) => {
      return runs.map((r) => {
        const queued = r.status === "queued";
        return {
          key: r.id, status: r.waiting ? "wait" : queued ? "hold" : "run", title: `${r.project} #${r.number}`, href: `/runs/${r.id}`,
          detail: r.waiting ? terms().say("waiting for a {clearance}") : queued ? terms().say("waiting for a {runner}") : r.step ? `step ${r.step}` : "starting",
          time: { at: r.started_at || r.created_at, word: "for" as const },
          progress: queued ? undefined : r.progress,
          more: mayOperate(ctx, r.project) ? [cancelFlight(r)] : [],
        };
      });
    },
  },
  viewAll: () => "/activity?attention=running",
  empty: "Nothing is in the air.",
});
