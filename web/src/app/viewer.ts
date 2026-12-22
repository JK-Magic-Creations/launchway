import { memberSession, useOrganizationSlug } from "../access/memberSession.ts";
import { operatorSession } from "../access/session.ts";

/** Who is looking: signed in as the operator of the installation, as a person in an Organization, or both; and the slug of that
 * Organization as the session names it. The sidebar, Settings and the search show only what the viewer may open. */
export type Viewer = { readonly operator: boolean; readonly member: boolean; readonly slug: string | null };

/** What is known of whether anyone is signed in: someone is; nobody is, which the server has said of both sessions (or could not
 * say); or the server has not answered yet. */
export type Presence = "signed-in" | "visitor" | "unknown";

export function usePresence(): Presence {
  const states = [operatorSession.useSession().state, memberSession.useSession().state];
  if (states.includes("signed-in")) {
    return "signed-in";
  }
  return states.includes("unknown") ? "unknown" : "visitor";
}

export function useViewer(): Viewer {
  return {
    operator: operatorSession.useSession().state === "signed-in",
    member: memberSession.useSession().state === "signed-in",
    slug: useOrganizationSlug(),
  };
}

/** useMayChange says whether the person may change what the Organization holds. A Viewer may not, and is shown no control to add, move or
 * remove anything (WD-62): the server refuses it either way, and the page does not offer it. */
export function useMayChange(): boolean {
  const session = memberSession.useSession();
  return session.state !== "signed-in" || session.me.role !== "viewer";
}

/** canOpen says whether the viewer may open a page: a page of the Organization to a person signed in to one, a page of the operator
 * to the operator, and any other page to anyone. The sidebar and the search list only what the viewer can open. */
export function canOpen(access: "operator" | "member" | undefined, viewer: Viewer): boolean {
  return access === undefined || (access === "member" ? viewer.member : viewer.operator);
}
