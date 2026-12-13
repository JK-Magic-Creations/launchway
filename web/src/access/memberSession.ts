// The session of a person signed in to an Organization, as this page knows it (sessionStore.ts): the answer of getMemberMe, kept
// in memory only. The answer names the Organization by its id, and the routes of an Organization take its slug, which no
// operation gives for a session: the page keeps, in memory too, the slug it learned where the person named it (signing in,
// opening it) or where the page made it (the operator's guided first Organization).
import { useSyncExternalStore } from "react";
import { call } from "../api/http.ts";
import { sessionStore } from "./sessionStore.ts";

/** The session of the person signed in to an Organization in this browser. */
export const memberSession = sessionStore(
  async (signal?: AbortSignal) => (await call("getMemberMe", {}, signal)).data,
  "launchway.member-session",
);

let slug: string | null = null;
const listeners = new Set<() => void>();

function subscribe(onChange: () => void): () => void {
  listeners.add(onChange);
  return () => listeners.delete(onChange);
}

/** rememberOrganization keeps the slug of the Organization the person's session is for, or forgets it with null. */
export function rememberOrganization(next: string | null): void {
  if (next !== slug) {
    slug = next;
    for (const l of listeners) {
      l();
    }
  }
}

/** useOrganizationSlug follows the slug of the Organization the person is signed in to, while they are, or null when this page
 * has not learned it. */
export function useOrganizationSlug(): string | null {
  const known = useSyncExternalStore(subscribe, () => slug);
  return memberSession.useSession().state === "signed-in" ? known : null;
}

/** membersAddress is the address of the members of the Organization the person is signed in to, or of the page that asks which
 * one it is when this page has not learned it. */
export function membersAddress(known: string | null): string {
  return known === null ? "/organization" : `/o/${known}/members`;
}
