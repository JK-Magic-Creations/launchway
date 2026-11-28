import type { Me } from "../api";
import type { WidgetScope } from "../api/dashboard";
import type { LaunchLineView } from "../api/launch";
import { needsYou } from "../guided/needs";
import type { Installation } from "../guided/facts";
import type { HomeAnswer } from "../organizeApi";
import { terms } from "../terms";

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

/** What the Needs you card lists for a viewing and a Repository: the server's answer narrowed, and the entries set aside. */
export function narrowNeeds(data: HomeAnswer, scope: WidgetScope, project: string, me: Me) {
  return { list: narrow({ project, branch: "" }, byScope(scope, me, data.needs, (n) => n.project), (n) => n.project), setAside: byScope(scope, me, data.dismissed, (n) => n.project) };
}

/** What only the browser can read: an unhealthy application, a runner that does not answer. Under Mine only an administrator sees them. */
export function extraNeeds(inst: Pick<Installation, "projects" | "approvals" | "runners" | "applications">, lines: LaunchLineView[] | null, scope: WidgetScope, me: Me, now: number) {
  if (scope === "mine" && !me.admin) return [];
  return needsYou({ projects: inst.projects, approvals: inst.approvals, runners: inst.runners, applications: inst.applications, me }, lines ?? [], now).filter((n) => !/^(run|approval):/.test(n.key));
}
