import { terms } from "../../terms";
import { defineWidget } from "../contract";
import { read } from "../api";

interface Sums { critical: number; high: number; medium: number; total: number; truncated?: boolean }

export default defineWidget<Sums>({
  id: "security",
  title: "Security findings",
  question: "How many serious findings are in the latest {runs}?",
  sizes: ["s", "m"],
  levels: ["home"],
  controls: { viewing: true },
  live: ["run"],
  every: 30000,
  load: (ctx, o) => read<Sums>("/api/v1/findings/summary", ctx, o.background),
  count: (d) => d.total,
  show: {
    kind: "number",
    value: (d) => ({
      n: d.critical + d.high, tone: d.critical + d.high > 0 ? "bad" : undefined,
      detail: terms().say("critical or high, in the latest {runs}") + (d.truncated ? ". Showing the newest 500 pipelines." : ""),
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
