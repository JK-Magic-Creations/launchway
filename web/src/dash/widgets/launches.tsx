import type { DeploymentView } from "../../api";
import { terms } from "../../terms";
import type { State } from "../../kit/Status";
import { defineWidget } from "../contract";
import { mayOperate, rollbackActions } from "../actions";
import { read } from "../api";

const stateOf = (d: DeploymentView): State => (d.verdict === "failed" || ["sync_failed", "degraded", "rollout_aborted", "source_error"].includes(d.phase) ? "bad" : d.closed_at ? "ok" : "run");

export default defineWidget<DeploymentView[]>({
  id: "launches",
  title: "Latest {Deploys}",
  question: "What launched lately, and did it work?",
  sizes: ["m", "l"],
  levels: ["home", "project", "application", "environment"],
  controls: { viewing: true, filters: ["repository"], asNumber: () => terms().say("latest {deploys}") },
  live: ["launch", "run"],
  every: 30000,
  load: async (ctx, o) => {
    return read<DeploymentView[]>("/api/v1/deployments", ctx, o.background, { limit: 12 });
  },
  show: {
    kind: "list",
    rows: (list, ctx) => list.map((d) => ({
      key: d.id, status: stateOf(d), title: `${d.project} → ${d.environment}`, href: `/runs/${d.run_id}`,
      detail: `${d.version || "no version"} · ${d.phase}`, time: { at: d.opened_at, word: "ago" as const },
      more: mayOperate(ctx, d.project) ? rollbackActions(d) : [],
    })),
  },
  viewAll: () => "/deployments",
  empty: terms().say("No {deploys} yet."),
});
