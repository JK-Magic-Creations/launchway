import { api } from "../../api";
import { count } from "../../format";
import { terms } from "../../terms";
import { defineWidget } from "../contract";
import { shared } from "../api";

interface Data { waiting: number; online: number; total: number }

export default defineWidget<Data>({
  id: "queue",
  title: "{Queue} and {runners}",
  question: "Is work waiting for {runners}, and are {runners} answering?",
  sizes: ["s", "m"],
  levels: ["home"],
  who: "runners",
  live: ["run"],
  every: 15000,
  load: async (_ctx, o) => {
    const [runs, runners] = await Promise.all([shared("runs:50", () => api.runs({ limit: 50 }, o.background), o.background), shared("runners", () => api.runners(o.background), o.background)]);
    return { waiting: runs.filter((r) => r.status === "queued").length, online: runners.filter((r) => r.online).length, total: runners.length };
  },
  show: {
    kind: "number",
    value: (d) => ({
      n: d.waiting, unit: "waiting",
      detail: `${d.online} of ${count(d.total, terms().say("{runner}"), terms().say("{runners}"))} answering`,
      bar: { value: d.online, of: d.total, label: `${terms().say("{Runners}")} answering` },
    }),
  },
  count: () => null,
  viewAll: () => "/settings/runners",
  empty: "Nothing is waiting.",
});
