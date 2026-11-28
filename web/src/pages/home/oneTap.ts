import type { Approval, Me, RunSummary } from "../../api";
import type { ApprovalSettings } from "../../api/v2b";
import { canOperate } from "../../auth";
import { approvalRefusal } from "../../guided/decide";

// Whether the one-tap buttons of a Clearance on Home are on, worked out from the same rules the server applies when
// the answer is given (who may decide, not the person who started the Flight, not twice, not after the deadline). The
// server still decides in the end; this only says why a button would be refused before the person taps it.

export interface Taps {
  /** Why Clear is off, or "" when it is on. */
  clear: string;
  /** Why Hold is off, or "". */
  hold: string;
  /** How far the quorum is, or "" when one approval is enough. */
  quorum: string;
}

export function tapsFor(a: Approval, me: Me | null, settings: ApprovalSettings | null, now: number): Taps {
  const quorum = (a.approvals_needed ?? 1) > 1 ? `${(a.approvals ?? []).length} of ${a.approvals_needed} approved` : "";
  if (a.deadline > 0 && a.deadline <= now) return { clear: "It expired before anyone decided.", hold: "It expired before anyone decided.", quorum };
  const refusal = approvalRefusal(a, me, settings);
  if (refusal && !refusal.mayReject) return { clear: refusal.text, hold: refusal.text, quorum };
  const named = a.approvers;
  const listed = !named || (!named.users?.length && !named.groups?.length);
  const among = listed || (!!me && ((named?.users ?? []).includes(me.user) || (named?.groups ?? []).some((g) => me.groups.includes(g))));
  if (!among) {
    const why = "You are not among the people named to decide this.";
    return { clear: why, hold: why, quorum };
  }
  if (!!me && (a.approvals ?? []).some((x) => x.actor === me.user)) return { clear: "You already gave your approval; another person must.", hold: "", quorum };
  if (!!me && !canOperate(me, a.project) && !me.admin) return { clear: "You need the operator role here.", hold: "You need the operator role here.", quorum };
  return { clear: refusal?.text ?? "", hold: "", quorum };
}

/** The evidence a Flight already holds, in a few words: tests and findings. */
export function evidenceOf(r: Pick<RunSummary, "tests" | "findings"> | undefined): string[] {
  if (!r) return [];
  const out: string[] = [];
  if (r.tests) out.push(`tests ${r.tests.passed} passed, ${r.tests.failed + r.tests.errored} failed${r.tests.flaky ? `, ${r.tests.flaky} flaky` : ""}`);
  if (r.findings) {
    const bad = r.findings.critical + r.findings.high;
    out.push(bad > 0 ? `${bad} critical or high ${bad === 1 ? "finding" : "findings"}` : "no critical or high findings");
  }
  return out;
}
