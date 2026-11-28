import { statusLabel } from "../../components/ui";
import { stateOf } from "../../kit/Status";
import type { RunSummary } from "../../api";
import type { HomeRecent } from "../../organizeApi";
import { terms } from "../../terms";
import { defineWidget } from "../contract";
import { home } from "../api";

export default defineWidget<HomeRecent[]>({
  id: "finished",
  title: "Finished {Runs}",
  question: "What finished lately, and how did it end?",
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
    rows: (list) => list.map((r) => ({
      key: r.id, status: stateOf(r.status as RunSummary["status"]), title: `${r.project} #${r.number}`, href: `/runs/${r.id}`,
      detail: `${statusLabel(r.status).toLowerCase()}${r.branch ? ` on ${r.branch}` : ""}`, time: { at: r.finished_at, word: "ago" as const },
    })),
  },
  viewAll: () => "/activity",
  empty: "Nothing has finished lately.",
});
