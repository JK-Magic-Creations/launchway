// The session of a person signed in to an Organization, as this page knows it (sessionStore.ts): the answer of getMemberMe, kept
// in memory only. The answer names the Organization the session is for, by id and slug, so no page asks the person
// which Organization it is: the routes of an Organization take its slug, and the session has it.
import { call } from "../api/http.ts";
import { sessionStore } from "./sessionStore.ts";

/** The session of the person signed in to an Organization in this browser. */
export const memberSession = sessionStore(
  async (signal?: AbortSignal) => (await call("getMemberMe", {}, signal)).data,
  "launchway.member-session",
  (me) => `${me.member} ${me.organization.id}`,
);

/** useOrganizationSlug follows the slug of the Organization the person is signed in to, or null when no person is. */
export function useOrganizationSlug(): string | null {
  const s = memberSession.useSession();
  return s.state === "signed-in" ? s.me.organization.slug : null;
}

/** useMemberId follows who is signed in to an Organization, as the member's id, or null when no person is. */
export function useMemberId(): string | null {
  const s = memberSession.useSession();
  return s.state === "signed-in" ? s.me.member : null;
}

/** trailAddress is the address of the audit trail of the Organization the person is signed in to. */
export function trailAddress(slug: string | null): string {
  return slug === null ? "/" : `/o/${slug}/trail`;
}

/** membersAddress is the address of the members of the Organization the person is signed in to. */
export function membersAddress(slug: string | null): string {
  return slug === null ? "/" : `/o/${slug}/members`;
}
