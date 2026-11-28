import { useCallback } from "react";
import type { Me } from "../../api";
import type { WidgetScope } from "../../api/dashboard";
import type { Topic } from "../../homeLive";
import { useLoad, type Loaded } from "../../guided/useLoad";
import { organizeApi, type HomeAnswer } from "../../organizeApi";

// What the widgets read. Every list is already filtered by what the person may see; a scope only narrows it further.

const HOME_TOPICS: Topic[] = ["run", "clearance", "launch"];

const recent = new Map<string, { at: number; p: Promise<HomeAnswer> }>();

/** One read of the Home answer for several widgets: a second widget asking within three seconds shares the first's call. */
function homeOnce(view: "mine" | "all", background: boolean): Promise<HomeAnswer> {
  const hit = recent.get(view);
  if (hit && Date.now() - hit.at < 3000) return hit.p;
  const p = organizeApi.home(view, background);
  recent.set(view, { at: Date.now(), p });
  p.catch(() => recent.delete(view));
  return p;
}

/** The server's Home answer for a scope: "mine" asks for the person's own work; "team" and "all" for everything they can see (team is narrowed by inTeam). */
/** With enabled false nothing is asked (the page does not yet know which scope it wants). */
export function useHomeAnswer(scope: WidgetScope, enabled = true): Loaded<HomeAnswer> {
  const view = scope === "mine" ? "mine" : "all";
  const fn = useCallback((bg: boolean) => (enabled ? homeOnce(view, bg) : new Promise<HomeAnswer>(() => undefined)), [view, enabled]);
  return useLoad<HomeAnswer>(fn, 10000, HOME_TOPICS);
}

/** Whether a project is one of the person's own places: they are a member of it at any role, a viewer included. An administrator's are all of them. */
export function inTeam(me: Me, project: string): boolean {
  return me.admin || !!me.roles?.[project];
}

/** Keeps what a scope allows: for "team" only what is in the person's own projects. */
export function byScope<T>(scope: WidgetScope, me: Me, list: T[], project: (t: T) => string): T[] {
  return scope === "team" ? list.filter((t) => inTeam(me, project(t))) : list;
}

/** Forgets the shared answers, so the next read asks the server (after the person changed something). */
export function forgetHome(): void { recent.clear(); }

/** What a person narrowed a shipped widget to (its settings view, filter_project and filter_branch), and how they want it drawn. */
export function customization(item: { settings?: Record<string, unknown> }): { view: string; project: string; branch: string } {
  const t = (k: string) => (typeof item.settings?.[k] === "string" ? (item.settings[k] as string) : "");
  return { view: t("view"), project: t("filter_project"), branch: t("filter_branch") };
}

/** Keeps the rows that match the filters of the person's customization. */
export function narrow<T>(c: { project: string; branch: string }, list: T[], project: (t: T) => string, branch?: (t: T) => string | undefined): T[] {
  return list.filter((t) => (!c.project || project(t) === c.project) && (!c.branch || !branch || branch(t) === c.branch));
}
