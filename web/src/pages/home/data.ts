import { useCallback } from "react";
import type { WidgetScope } from "../../api/dashboard";
import type { Topic } from "../../homeLive";
import { useLoad, type Loaded } from "../../guided/useLoad";
import { forget, home } from "../../dash/api";
import type { HomeAnswer } from "../../organizeApi";

// What the widgets read. Every list is already filtered by what the person may see; a scope only narrows it further.

const HOME_TOPICS: Topic[] = ["run", "clearance", "launch"];

/** The server's Home answer for a scope: "mine" asks for the person's own work; "team" and "all" for everything they can see (team is narrowed by inTeam). */
/** With enabled false nothing is asked (the page does not yet know which scope it wants). */
export function useHomeAnswer(scope: WidgetScope, enabled = true): Loaded<HomeAnswer> {
  const view = scope === "mine" ? "mine" : "all";
  const fn = useCallback((bg: boolean) => (enabled ? home(view, bg) : new Promise<HomeAnswer>(() => undefined)), [view, enabled]);
  return useLoad<HomeAnswer>(fn, 10000, HOME_TOPICS);
}

/** Forgets the shared answers, so the next read asks the server (after the person changed something). */
export const forgetHome = forget;

export { byScope, customization, inTeam, narrow } from "../../dash/legacy";
