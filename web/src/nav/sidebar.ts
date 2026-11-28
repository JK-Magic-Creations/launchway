// The left sidebar: grouped, in the order of a change's journey. Plain data and pure functions, so it is tested
// without a browser. Each item opens a page that exists (the pages that are not built yet are not offered: ruling
// 21, no button that does not work). The concept words come from the terms helper, so a renamed word arrives by itself.

import type { IconName } from "../kit/Icon";
import { terms } from "../terms";
import { isLearn, locate, type Ctx, type SectionId } from "./model";

const say = (t: string) => terms().say(t);

export interface SideItem {
  id: string;
  label: string;
  href: string;
  icon: IconName;
  /** The pages that mark the item as the current one. */
  on: (path: string, section: SectionId | null) => boolean;
  show?: (c: Ctx) => boolean;
  /** The one line shown as the item's tooltip. */
  hint?: string;
}

export interface SideGroup { id: string; title?: string; items: SideItem[] }

const under = (path: string, base: string) => path === base || path.startsWith(base + "/");

/** The groups of the sidebar as the person sees them. */
export function sidebarGroups(): SideGroup[] {
  return [
    { id: "top", items: [
      { id: "home", label: say("{Home}"), href: "/", icon: "home", on: (p) => p === "/" || p === "/inbox" },
      { id: "projects", label: say("{Units}"), href: "/units", icon: "folder", on: (p) => under(p, "/units"), hint: "Folders of pipelines, with their health." },
      { id: "repositories", label: "Repositories", href: "/repositories", icon: "code", on: (_p, s) => s === "projects" },
      { id: "pipelines", label: "Pipelines", href: "/pipelines", icon: "graph", on: (_p, s) => s === "pipelines", hint: "The steps that build, test and release your software." },
      { id: "flights", label: say("{Runs}"), href: "/activity", icon: "plane", on: (p) => p === "/activity" || under(p, "/runs"), hint: say("Every {run}: one execution of a pipeline.") },
      { id: "clearances", label: say("{Clearances}"), href: "/activity/approvals", icon: "gate", on: (p) => under(p, "/activity/approvals") || under(p, "/settings/approvals"), hint: "Approvals waiting for a person to clear or hold." },
      { id: "launches", label: say("{Deploys}"), href: "/deployments", icon: "deploy", on: (_p, s) => s === "deployments", hint: "What is running, and where." },
      { id: "artifacts", label: say("{Registry}"), href: "/depot", icon: "package", on: (_p, s) => s === "images", hint: "Images, charts and files your pipelines build." },
    ] },
    { id: "plan", title: "Plan and measure", items: [
      { id: "work", label: "Work", href: "/work", icon: "list", on: (_p, s) => s === "work" },
      { id: "insights", label: "Insights", href: "/activity/insights", icon: "activity", on: (p) => under(p, "/activity/insights") || /^\/(projects|units)\/[^/]+\/insights$/.test(p) },
    ] },
    { id: "operate", title: "Operate", items: [
      { id: "activity", label: "Activity", href: "/activity/events", icon: "clock", on: (p) => under(p, "/activity/events"), hint: "Who did what." },
    ] },
    { id: "admin", title: "Admin", items: [
      { id: "library", label: "Library", href: "/library", icon: "library", on: (_p, s) => s === "library" },
      { id: "access", label: "Access", href: "/settings/access", icon: "users", on: (p) => under(p, "/settings/access") || under(p, "/settings/notifications") },
      { id: "settings", label: "Settings", href: "/settings", icon: "settings", show: (c) => c.me.admin || c.me.runners, on: (p, s) => s === "settings" && !under(p, "/settings/access") && !under(p, "/settings/notifications") && !under(p, "/settings/approvals") && !under(p, "/repositories/import") },
    ] },
  ];
}

/** The item that marks the current page, if one does: the first whose pages include it. */
export function currentItem(path: string): string | null {
  if (isLearn(path)) return null;
  const section = locate(path)?.info.section ?? null;
  for (const g of sidebarGroups()) for (const i of g.items) if (i.on(path, section)) return i.id;
  return null;
}

/** The groups for one person: the items they may use, and no group left empty. */
export function visibleGroups(c: Ctx): SideGroup[] {
  return sidebarGroups().map((g) => ({ ...g, items: g.items.filter((i) => !i.show || i.show(c)) })).filter((g) => g.items.length > 0);
}

/** What the person is called under their name: the role they hold, in the installation's words. */
export function roleLine(me: Ctx["me"]): string {
  if (me.admin) return say("{Owner}");
  const roles = Object.values(me.roles ?? {});
  if (roles.includes("operator")) return say("{Developer}");
  return say("{Viewer}");
}
