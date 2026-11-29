import type { AnyWidget } from "./contract";

// The catalog the server holds, written from the definitions of src/dash/widgets (the web is the one source of truth; see
// catalog.test.ts, which writes internal/api/widgets.json and fails when it is out of date). Only what the server needs is
// in it: to check a layout (which widgets exist, which sizes, which levels, which settings) and to answer
// GET /api/v1/dashboard/widgets, the CLI and MCP.

export interface CatalogEntry {
  id: string; title: string; description: string; sizes: string[]; levels: string[];
  viewing: string[]; views?: string[]; filters?: string[]; multiple?: boolean; who?: string; hide_when_empty?: boolean;
  settings: { type: "object"; properties: Record<string, { type: "string"; title: string; format: string; maxLength: number }> };
}

/** The machine key under which a Repository is kept in an item's settings and in the server's own words. */
const MACHINE: Record<string, string> = { repository: "project" };

export function entryOf(w: AnyWidget): CatalogEntry {
  const c = w.controls ?? {};
  return {
    id: w.id, title: w.title, description: w.question, sizes: w.sizes, levels: w.levels,
    viewing: c.viewing ? ["mine", "team", "all"] : [],
    ...(c.asNumber ? { views: ["list", "number"] } : {}),
    ...(c.filters?.length ? { filters: c.filters.map((f) => MACHINE[f] ?? f) } : {}),
    ...(w.multiple ? { multiple: true } : {}),
    ...(w.who && w.who !== "anyone" ? { who: w.who } : {}),
    ...(w.hideWhenEmpty ? { hide_when_empty: true } : {}),
    settings: { type: "object", properties: Object.fromEntries(Object.entries(w.settings ?? {}).map(([k, s]) => [k, { type: "string" as const, title: s.title, format: s.format, maxLength: s.max }])) },
  };
}

/** The whole file, widgets in the order of their ids. */
export function catalogOf(widgets: Iterable<AnyWidget>): string {
  const list = [...widgets].map(entryOf).sort((a, b) => (a.id < b.id ? -1 : a.id > b.id ? 1 : 0)) // code points, as Go's strings.Compare;
  return JSON.stringify({ widgets: list }, null, 2) + "\n";
}
