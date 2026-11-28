import type { Approval, Me, Project, RunSummary } from "../api";
import type { ApprovalSettings } from "../api/v2b";
import { canOperate } from "../auth";
import { approvalRefusal } from "../guided/decide";
import type { WidgetScope } from "../api/dashboard";
import type { LaunchLineView } from "../api/launch";
import { needsYou } from "../guided/needs";
import type { Installation } from "../guided/facts";
import type { HomeAnswer } from "../organizeApi";
import { terms } from "../terms";
import { useCallback } from "react";
import type { Topic } from "../homeLive";
import { useLoad, type Loaded } from "../guided/useLoad";
import { home } from "./api";

// DELETED IN SLICE 3. What the shared shell's widgets still borrow from the first Home: the browser-side viewing and filters
// (the server will do them) and the setup rows only the browser can derive (the server will send them).

/** What a widget's scope switch says, in the words of the design: mine, my places, everything I can see. */
export function scopeWords(): Record<WidgetScope, string> {
  return { mine: "Mine", team: terms().say("My {units}"), all: "Everything I can see" };
}

/** Whether a project is one of the person's own places: they are a member of it at any role, a viewer included. An administrator's are all of them. */
export function inTeam(me: Me, project: string): boolean {
  return me.admin || !!me.roles?.[project];
}

/** Keeps what a scope allows: for "team" only what is in the person's own projects. */
export function byScope<T>(scope: WidgetScope, me: Me, list: T[], project: (t: T) => string): T[] {
  return scope === "team" ? list.filter((t) => inTeam(me, project(t))) : list;
}

/** What a person narrowed a shipped widget to (its settings view, filter_project and filter_branch), and how they want it drawn. */
export function customization(item: { settings?: Record<string, unknown> }): { view: string; project: string; branch: string } {
  const t = (k: string) => (typeof item.settings?.[k] === "string" ? (item.settings[k] as string) : "");
  return { view: t("view"), project: t("filter_project"), branch: t("filter_branch") };
}

/** Keeps the rows that match the filters. */
export function narrow<T>(c: { project: string; branch: string }, list: T[], project: (t: T) => string, branch?: (t: T) => string | undefined): T[] {
  return list.filter((t) => (!c.project || project(t) === c.project) && (!c.branch || !branch || branch(t) === c.branch));
}

/** What the Needs you card lists for a viewing and a Repository: the server's answer narrowed, and the entries set aside. A
 * Clearance is not listed here: the Clearances widget has them (the page sentence counts them apart, as `waiting`). */
export function narrowNeeds(data: HomeAnswer, scope: WidgetScope, project: string, me: Me) {
  const mine = byScope(scope, me, data.needs, (n) => n.project);
  return {
    list: narrow({ project, branch: "" }, mine.filter((n) => n.kind !== "decision"), (n) => n.project),
    waiting: narrow({ project, branch: "" }, mine.filter((n) => n.kind === "decision"), (n) => n.project).length,
    setAside: byScope(scope, me, data.dismissed, (n) => n.project).filter((n) => n.kind !== "decision"),
  };
}

/** What only the browser can read: an unhealthy application, a runner that does not answer. Under Mine only an administrator sees them. */
export function extraNeeds(inst: Pick<Installation, "projects" | "approvals" | "runners" | "applications">, lines: LaunchLineView[] | null, scope: WidgetScope, me: Me, now: number) {
  if (scope === "mine" && !me.admin) return [];
  return needsYou({ projects: inst.projects, approvals: inst.approvals, runners: inst.runners, applications: inst.applications, me }, lines ?? [], now).filter((n) => !/^(run|approval):/.test(n.key));
}

// ---- whether the one-tap buttons of a Clearance are on (until the server says, in slice 3) ----

// Worked out from the same rules the server applies when the answer is given (who may decide, not the person who started the
// Flight, not twice, not after the deadline). The server still decides in the end; this only says why a button would be
// refused before the person taps it.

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

/** The latest Flight of each pipeline that a viewing covers: Mine is the ones the person started, My Projects the ones in their own places. */
export function latestRuns(scope: WidgetScope, me: Me, projects: Project[]): RunSummary[] {
  const runs = projects.map((p) => p.last_run).filter((r): r is RunSummary => !!r);
  return scope === "mine" ? runs.filter((r) => r.actor === me.user) : scope === "team" ? runs.filter((r) => inTeam(me, r.project)) : runs;
}

const HOME_TOPICS: Topic[] = ["run", "clearance", "launch"];

/** The server's Home answer for a scope: "mine" asks for the person's own work; "team" and "all" for everything they can see (team is narrowed by inTeam).
 * With enabled false nothing is asked (the page does not yet know which scope it wants). */
export function useHomeAnswer(scope: WidgetScope, enabled = true): Loaded<HomeAnswer> {
  const view = scope === "mine" ? "mine" : "all";
  const fn = useCallback((bg: boolean) => (enabled ? home(view, bg) : new Promise<HomeAnswer>(() => undefined)), [view, enabled]);
  return useLoad<HomeAnswer>(fn, 10000, HOME_TOPICS);
}
