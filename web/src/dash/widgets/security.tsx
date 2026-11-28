import { api, type Project } from "../../api";
import { terms } from "../../terms";
import { defineWidget } from "../contract";
import { shared } from "../api";
import { latestRuns } from "../legacy";

interface Sums { critical: number; high: number; medium: number; total: number }

export default defineWidget<Sums>({
  id: "security",
  title: "Security findings",
  question: "How many serious findings are in the latest Flights?",
  sizes: ["s", "m"],
  levels: ["home"],
  controls: { viewing: true },
  live: ["run"],
  every: 30000,
  load: async (ctx, o) => {
    const projects: Project[] = await shared("projects", () => api.projects(o.background), o.background);
    const runs = latestRuns(ctx.viewing, ctx.viewer, projects);
    const sum = (k: "critical" | "high" | "medium") => runs.reduce((n, r) => n + (r.findings?.[k] ?? 0), 0);
    return { critical: sum("critical"), high: sum("high"), medium: sum("medium"), total: runs.reduce((n, r) => n + (r.findings?.total ?? 0), 0) };
  },
  count: (d) => d.total,
  show: {
    kind: "number",
    value: (d) => ({
      n: d.critical + d.high, tone: d.critical + d.high > 0 ? "bad" : undefined,
      detail: terms().say("critical or high, in the latest {runs}"),
      chips: [
        ...(d.critical > 0 ? [{ text: `Critical ${d.critical}`, tone: "bad" as const }] : []),
        ...(d.high > 0 ? [{ text: `High ${d.high}`, tone: "bad" as const }] : []),
        ...(d.medium > 0 ? [{ text: `Medium ${d.medium}`, tone: "warn" as const }] : []),
        ...(d.total === 0 ? [{ text: "No findings", tone: "ok" as const }] : []),
      ],
    }),
  },
  empty: "No findings.",
});
