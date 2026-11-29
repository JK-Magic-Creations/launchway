import { defineWidget, type RowView } from "../contract";
import { bringBack, mayOperate, rerunFailed, seeWhy, setAside, snooze } from "../actions";
import { home } from "../api";
import type { AttentionItem, SetupRow } from "../../organizeApi";
import { terms } from "../../terms";

const KIND_WORD: Record<AttentionItem["kind"], () => string> = {
  failed: () => "Failed", decision: () => terms().say("{Clearance}"), deployment: () => "Needs a look", stuck: () => "Stuck",
};

interface Data { list: AttentionItem[]; setAside: AttentionItem[]; setup: SetupRow[] }

const row = (n: AttentionItem): RowView => ({
  key: n.key, status: n.tone === "bad" ? "bad" : "wait", title: n.title, href: n.href,
  detail: `${KIND_WORD[n.kind]()} · ${n.why}`, time: { at: n.since, word: "ago" },
});

export default defineWidget<Data>({
  id: "needs",
  title: "Needs you",
  question: "What has failed or is stuck, and what do I do about it?",
  sizes: ["l", "m"],
  levels: ["home", "project"],
  controls: { viewing: true, filters: ["repository"], asNumber: (n) => (n === 1 ? "thing needs you" : "things need you") },
  live: ["run", "clearance", "launch"],
  every: 10000,
  load: async (ctx, o) => {
    // The server has narrowed everything by the viewing; a Clearance is not listed here (the Clearances widget has them).
    const data = await home(ctx, o.background);
    return { list: data.needs.filter((n) => n.kind !== "decision"), setAside: data.dismissed.filter((n) => n.kind !== "decision"), setup: data.setup };
  },
  show: {
    kind: "list",
    rows: (d, ctx) => [
      ...d.setup.map((n): RowView => ({ key: n.key, status: n.tone === "bad" ? "bad" : "warn", title: n.title, detail: n.detail, primary: { label: n.button, href: n.href } })),
      ...d.list.map((n): RowView => {
        const re = n.kind === "failed" && n.run_id && mayOperate(ctx, n.project) ? rerunFailed({ id: n.run_id, project: n.project, number: n.run_number ?? 0 }) : null;
        return { ...row(n), primary: re ?? { label: "See why", href: n.href }, more: [...(re ? [seeWhy(n.href)] : []), snooze(n.key), setAside(n.key)] };
      }),
    ],
    // Set aside and snooze are personal: nothing changes for anyone else, and a newer failure brings the entry back by itself.
    aside: (d) => d.setAside.map((n) => ({ ...row(n), primary: bringBack(n.key) })),
  },
  viewAll: () => "/activity?attention=needs",
  empty: "Nothing needs you.",
});
