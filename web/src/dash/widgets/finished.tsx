import { statusLabel } from "../../components/ui";
import { stateOf } from "../../kit/Status";
import type { RunSummary } from "../../api";
import type { HomeRecent } from "../../organizeApi";
import { terms } from "../../terms";
import { defineWidget } from "../contract";
import { mayOperate, rerunFailed } from "../actions";
import { home } from "../api";

export default defineWidget<HomeRecent[]>({
  id: "finished",
  title: "Finished {Runs}",
  question: "What {runs} finished lately, and how did it end?",
  sizes: ["m", "l"],
  levels: ["home", "project", "repository", "pipeline"],
  controls: { viewing: true, filters: ["repository", "branch"], asNumber: () => terms().say("{runs} finished lately") },
  live: ["run"],
  every: 10000,
  load: async (ctx, o) => {
    return (await home(ctx, o.background)).recent;
  },
  show: {
    kind: "list",
    // The word is the status's own, so a canceled Flight reads "canceled" and never as a success.
    rows: (list, ctx) => list.map((r) => ({
      key: r.id, status: stateOf(r.status as RunSummary["status"]), title: `${r.project} #${r.number}`, href: `/runs/${r.id}`,
      detail: `${statusLabel(r.status).toLowerCase()}${r.branch ? ` on ${r.branch}` : ""}`, time: { at: r.finished_at, word: "ago" as const },
      // A Flight that failed or was canceled can be run again from what is left to do (the same plan as Re-run failed steps).
      more: (r.status === "failed" || r.status === "canceled") && mayOperate(ctx, r.project) ? [{ ...rerunFailed({ id: r.id, project: r.project, number: r.number }), label: "Run again", name: `Run again ${r.project} #${r.number}` }] : [],
    })),
  },
  viewAll: () => "/activity",
  empty: "Nothing has finished lately.",
});
