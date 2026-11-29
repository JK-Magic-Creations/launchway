import { api, type Approval } from "../../api";
import { duration } from "../../format";
import { launchApi } from "../../api/launch";
import { terms } from "../../terms";
import { defineWidget, type Action, type RowView } from "../contract";
import { shared } from "../api";
import { clearances as readClearances } from "../clearances";
import { evidenceOf } from "../evidence";

interface Data { approvals: Approval[]; evidence: Record<string, string[]> }

const key = (a: Approval) => a.run_id + "/" + a.step_id;

/** Clear (go) or Hold: the same calls as the Flight's own page, so the same rules apply. On a protected environment Clear asks
 * again, and Hold always asks (it fails the Clearance). */
const answer = (a: Approval, go: boolean, why: string): Action => {
  const name = `${a.project} #${a.run_number}`;
  return {
    label: go ? "Clear" : "Hold",
    name: go ? `Clear ${name} for launch` : `Hold ${name}`,
    removes: true,
    allowed: () => why || true,
    confirm: go && !a.protected ? undefined : {
      title: `${go ? "Clear" : "Hold"} ${name} for ${a.environment}?`, go: go ? "Clear for launch" : "Hold", danger: !go,
      body: `${a.protected ? `${a.environment} is a protected environment. ` : ""}${terms().say(go ? "Clear lets the {deploy} go ahead." : "Hold fails this {clearance} and the {run} stops here.")}`,
    },
    run: async () => {
      await (go ? api.approve : api.reject)(a.run_id, a.step_id, "");
      return terms().say(go ? `Cleared ${name}.` : `Held ${name}.`);
    },
  };
};

export default defineWidget<Data>({
  id: "clearances",
  title: "{Clearances} waiting",
  question: "What {clearances} wait for a decision?",
  sizes: ["m", "s", "l"],
  levels: ["home"],
  // What "waits on me" means is the server's: the Clearances the person may approve (see MayDecide); the rows say why Clear is off.
  controls: { viewing: true, filters: ["repository"] },
  live: ["clearance", "run"],
  every: 15000,
  load: async (ctx, o) => {
    const bg = o.background;
    // The extras (the installation's rules, what each Flight already proves) are nice to have: without them the rows still say what they are.
    const [approvals, runs, lines] = await Promise.all([
      readClearances(ctx, bg),
      shared("runs:50", () => api.runs({ limit: 50 }, bg), bg).catch(() => []),
      shared("lines:30", () => launchApi.lines(30, bg), bg).catch(() => []),
    ]);
    const byRun = new Map(runs.map((r) => [r.id, r]));
    const now = new Map(lines.map((l) => [l.run, l.now]));
    return {
      approvals,
      evidence: Object.fromEntries(approvals.map((a) => [key(a), [...evidenceOf(byRun.get(a.run_id)), ...(now.get(a.run_id) ? [now.get(a.run_id)!] : [])]])),
    };
  },
  show: {
    kind: "list",
    rows: (d, ctx) => d.approvals.map((a): RowView => {
      // Why Clear or Hold is off is the server's answer for this person (the decision's own checks), never worked out here.
      const quorum = (a.approvals_needed ?? 1) > 1 ? `${(a.approvals ?? []).length} of ${a.approvals_needed} approved` : "";
      return {
        key: key(a), status: "wait", title: `${a.project} #${a.run_number}`, href: `/runs/${a.run_id}`,
        detail: [a.message || a.commit_subject, a.started_by && `by ${a.started_by}`, a.deadline > ctx.now && `expires in ${duration(a.deadline - ctx.now)}`].filter(Boolean).join(" · "),
        note: [quorum, ...(d.evidence[key(a)] ?? [])].filter(Boolean).join(" · ") || undefined,
        primary: answer(a, true, a.approve_why ?? ""),
        more: [answer(a, false, a.reject_why ?? "")],
      };
    }),
  },
  viewAll: () => "/activity/approvals",
  empty: "Nothing waits for a decision.",
});
