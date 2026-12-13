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
  (me) => `${me.member} ${me.organization}`,
);

/** The slug learned, with the id of the Organization the session was for when the page learned it. */
type Learned = { readonly slug: string; readonly organization: string };

let learned: Learned | null = null;
const listeners = new Set<() => void>();

function subscribe(onChange: () => void): () => void {
  listeners.add(onChange);
  return () => listeners.delete(onChange);
}

function told(): void {
  for (const l of listeners) {
    l();
  }
}

/** rememberOrganization keeps the slug of the Organization the person's session is for now, as the server last named that
 * session, or forgets it with null. A browser with no person's session learns nothing. */
export function rememberOrganization(next: string | null): void {
  const s = memberSession.now();
  const value = next === null || s.state !== "signed-in" ? null : { slug: next, organization: s.me.organization };
  if (value?.slug !== learned?.slug || value?.organization !== learned?.organization) {
    learned = value;
    told();
  }
}

/** forgetOrganization forgets the slug if it is the one named: a slug the server answered not found for is not the session's. */
export function forgetOrganization(slug: string): void {
  if (learned?.slug === slug) {
    learned = null;
    told();
  }
}

/** confirmedSlug is the slug the page learned for the Organization the session is for now, as the server last named it: a slug
 * learned for another Organization, before a recovery, an acceptance or a sign-in elsewhere changed the session, is never
 * shown. */
function confirmedSlug(s: ReturnType<typeof memberSession.now>, known: Learned | null): string | null {
  return s.state === "signed-in" && known !== null && known.organization === s.me.organization ? known.slug : null;
}

/** useOrganizationSlug follows the slug of the Organization the person is signed in to, while they are, or null when this page
 * has not learned it for that Organization. */
export function useOrganizationSlug(): string | null {
  const known = useSyncExternalStore(subscribe, () => learned);
  return confirmedSlug(memberSession.useSession(), known);
}

/** trailAddress is the address of the audit trail of the Organization the person is signed in to, or of the page that asks
 * which one it is, and then opens its trail, when this page has not learned it. */
export function trailAddress(known: string | null): string {
  return known === null ? "/organization?open=trail" : `/o/${known}/trail`;
}

/** membersAddress is the address of the members of the Organization the person is signed in to, or of the page that asks which
 * one it is when this page has not learned it. */
export function membersAddress(known: string | null): string {
  return known === null ? "/organization" : `/o/${known}/members`;
}
