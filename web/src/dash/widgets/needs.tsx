import { defineWidget, type Context, type RowView } from "../contract";
import { bringBack, mayOperate, rerunFailed, seeWhy, setAside, snooze } from "../actions";
import { home } from "../api";
import { extraNeeds, narrowNeeds } from "../../pages/home/needs";
import type { AttentionItem } from "../../organizeApi";
import { terms } from "../../terms";

const KIND_WORD: Record<AttentionItem["kind"], () => string> = {
  failed: () => "Failed", decision: () => terms().say("{Clearance}"), deployment: () => "Needs a look", stuck: () => "Stuck",
};

/** The title of an entry as the person reads it: the server prefixes a Clearance with "Waiting for a decision: ", but the row's own
 * line already says it is a Clearance, so the title is the thing itself. */
export const needTitle = (n: Pick<AttentionItem, "title" | "kind">): string => (n.kind === "decision" ? n.title.replace(/^Waiting for a decision: /, "") : n.title);

interface Data { list: AttentionItem[]; setAside: AttentionItem[] }

const extra = (ctx: Context) => (ctx.local ? extraNeeds(ctx.local.installation, ctx.local.lines, ctx.viewing, ctx.viewer, ctx.now) : []);

const row = (n: AttentionItem): RowView => ({
  key: n.key, status: n.tone === "bad" ? "bad" : "wait", title: needTitle(n), href: n.href,
  detail: `${KIND_WORD[n.kind]()} · ${n.why}`, time: { at: n.since, word: "ago" },
});

export default defineWidget<Data>({
  id: "needs",
  title: "Needs you",
  question: "What has failed or is stuck, and what do I do about it?",
  sizes: ["l", "m"],
  levels: ["home"],
  controls: { viewing: true, filters: ["repository", "branch"], asNumber: (n) => (n === 1 ? "thing needs you" : "things need you") },
  live: ["run", "clearance", "launch"],
  every: 10000,
  load: async (ctx, o) => {
    const { list, setAside } = narrowNeeds(await home(ctx.viewing === "mine" ? "mine" : "all", o.background), ctx.viewing, { settings: o.settings }, ctx.viewer);
    return { list, setAside };
  },
  count: (d, ctx) => d.list.length + extra(ctx).length,
  show: {
    kind: "list",
    rows: (d, ctx) => [
      ...extra(ctx).map((n): RowView => ({ key: n.key, status: n.tone === "bad" ? "bad" : "warn", title: n.title, detail: n.detail, primary: { label: n.button, href: n.href } })),
      ...d.list.map((n): RowView => {
        const re = n.kind === "failed" && n.run_id && mayOperate(ctx, n.project) ? rerunFailed({ id: n.run_id, project: n.project, number: n.run_number ?? 0 }) : null;
        return { ...row(n), primary: re ?? { label: n.kind === "decision" ? "Review" : "See why", href: n.href }, more: [...(re ? [seeWhy(n.href)] : []), snooze(n.key), setAside(n.key)] };
      }),
    ],
    // Set aside and snooze are personal: nothing changes for anyone else, and a newer failure brings the entry back by itself.
    aside: (d) => d.setAside.map((n) => ({ ...row(n), primary: bringBack(n.key) })),
  },
  viewAll: () => "/activity?attention=needs",
  empty: "Nothing needs you.",
});
