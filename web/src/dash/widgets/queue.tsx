import { count } from "../../format";
import { terms } from "../../terms";
import { defineWidget } from "../contract";
import { read } from "../api";

interface Data { waiting: number; online: number; total: number; may_see_runners: boolean }

export default defineWidget<Data>({
  id: "queue",
  title: "{Queue} and {runners}",
  question: "Is work waiting for {runners}, and are {runners} answering?",
  sizes: ["s", "m"],
  levels: ["home"],
  who: "runners",
  live: ["run"],
  every: 15000,
  // The waiting count follows the viewing; the Runners answering are the installation's and do not.
  load: (ctx, o) => read<Data>("/api/v1/runners/summary", ctx, o.background),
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
