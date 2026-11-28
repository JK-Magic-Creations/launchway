// What the Project pages share: the addresses, the words for a health, and the little stores a browser keeps for a
// person (starred and last visited), which are conveniences of this browser and not the server's records.

import type { ProjectRow } from "../../projectsApi";

export const projectHref = (name: string) => `/units/${encodeURIComponent(name)}`;
export const projectSettingsHref = (name: string) => `/units/${encodeURIComponent(name)}/settings`;

export const HEALTH_WORD: Record<ProjectRow["health"], string> = { healthy: "Healthy", failing: "Failing", running: "Running", none: "No results yet" };

const STARS = "launchway.projects.starred";
const VISITS = "launchway.projects.visited";

function read(key: string): string[] {
  try {
    const v = JSON.parse(localStorage.getItem(key) ?? "[]");
    return Array.isArray(v) ? v.filter((x) => typeof x === "string") : [];
  } catch { return []; }
}
function write(key: string, v: string[]) {
  try { localStorage.setItem(key, JSON.stringify(v)); } catch { /* a private window keeps nothing: the lists still work for this visit */ }
}

export const starred = (): string[] => read(STARS);
export function toggleStar(name: string): string[] {
  const now = starred();
  const next = now.includes(name) ? now.filter((n) => n !== name) : [...now, name];
  write(STARS, next);
  return next;
}
export const visited = (): string[] => read(VISITS);
/** Remembers that a Project was opened: the newest first, the last twenty. */
export function noteVisit(name: string) {
  write(VISITS, [name, ...visited().filter((n) => n !== name)].slice(0, 20));
}
