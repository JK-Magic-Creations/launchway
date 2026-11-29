import type { AnyWidget } from "./contract";

/** The widgets of the dashboard by id: every file in widgets/ is one, and adding a file adds a widget. */
export const registryOf = (defs: AnyWidget[]): Map<string, AnyWidget> => new Map(defs.map((d) => [d.id, d]));

const files = import.meta.glob<{ default: AnyWidget }>("./widgets/*.tsx", { eager: true });
export const registry = registryOf(Object.values(files).map((m) => m.default));
