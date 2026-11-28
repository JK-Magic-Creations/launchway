// The pure part of the Home dashboard: which role a person has, and the edits of a layout (move, resize, remove,
// add). Plain functions, tested without a browser. The server checks every layout again before it keeps it.

import type { Me } from "../../api";
import type { DashboardItem, DashboardLayout, WidgetSize } from "../../api/dashboard";

/** What a layout needs to know of a widget to add it: the registry's definition, or a custom one. */
export interface Addable { id: string; sizes: WidgetSize[]; multiple?: boolean; controls?: { viewing?: boolean } }

export const ROLES = ["developer", "team-lead", "approver", "administrator"] as const;
export type RoleId = (typeof ROLES)[number];

/** The role whose default a person starts from, worked out from facts that do not change from one minute to the next:
 * an administrator is one; a group whose name says lead or manager makes a team lead; a group whose name says approver,
 * for a person who may not run anything, makes an approver; everyone else is a developer. What waits in a queue never
 * moves a person to another role. */
export function dashboardRole(me: Me): RoleId {
  if (me.admin) return "administrator";
  if (me.groups.some((g) => /(^|[-_ ])(lead|leads|manager|managers)($|[-_ ])/i.test(g))) return "team-lead";
  const roles = Object.values(me.roles ?? {});
  const canRun = roles.some((r) => r === "operator" || r === "admin");
  if (!canRun && me.groups.some((g) => /(^|[-_ ])(approver|approvers)($|[-_ ])/i.test(g))) return "approver";
  return "developer";
}

/** A move of one widget to a place in the order. */
export function moveTo(l: DashboardLayout, id: string, to: number): DashboardLayout {
  const from = l.widgets.findIndex((w) => w.id === id);
  if (from < 0) return l;
  const at = Math.max(0, Math.min(l.widgets.length - 1, to));
  if (at === from) return l;
  const widgets = [...l.widgets];
  const [it] = widgets.splice(from, 1);
  widgets.splice(at, 0, it);
  return { widgets };
}

/** One step earlier (-1) or later (1) in the reading order. */
export function moveBy(l: DashboardLayout, id: string, step: -1 | 1): DashboardLayout {
  return moveTo(l, id, l.widgets.findIndex((w) => w.id === id) + step);
}

export function resize(l: DashboardLayout, id: string, size: WidgetSize): DashboardLayout {
  return { widgets: l.widgets.map((w) => (w.id === id ? { ...w, size } : w)) };
}

export function setScope(l: DashboardLayout, id: string, scope: DashboardItem["scope"]): DashboardLayout {
  return { widgets: l.widgets.map((w) => (w.id === id ? { ...w, scope } : w)) };
}

export function remove(l: DashboardLayout, id: string): DashboardLayout {
  return { widgets: l.widgets.filter((w) => w.id !== id) };
}

/** A widget added at the end, in its first size and, where it has a scope switch, the first scope it supports. */
export function add(l: DashboardLayout, d: Addable, max: number): DashboardLayout {
  if ((l.widgets.some((w) => w.id === d.id) && !d.multiple) || l.widgets.length >= max) return l;
  let id = d.id;
  for (let n = 2; l.widgets.some((w) => w.id === id); n++) id = `${d.id}-${n}`;
  return { widgets: [...l.widgets, { id, size: d.sizes[d.sizes.length > 1 ? 1 : 0], ...(d.controls?.viewing ? { scope: "mine" as const } : {}) }] };
}

/** The widgets of the catalog that are not on the layout yet. */
export function notOnLayout<T extends Addable>(l: DashboardLayout, catalog: T[]): T[] {
  const on = new Set(l.widgets.map((w) => w.id));
  return catalog.filter((d) => d.multiple || !on.has(d.id));
}

/** Changes the settings of one widget of the layout. */
export function setSettings(l: DashboardLayout, id: string, settings: Record<string, unknown>): DashboardLayout {
  return { widgets: l.widgets.map((w) => (w.id === id ? { ...w, settings } : w)) };
}
