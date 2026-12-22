// For tests only: answers of the server for the pages of Organizations and of the people in them, in the contract's shapes.
import { problem, type Reply } from "../api/testing.server.ts";
import { creation, passkeys, requestOptions, sessions } from "./testing.operator.ts";

export const memberMe = {
  member: "0190a1b2-c3d4-7e5f-8a9b-0c1d2e3f4a64",
  organization: { id: "0190a1b2-c3d4-7e5f-8a9b-0c1d2e3f4a5b", slug: "acme" },
  role: "owner",
  session: "0190a1b2-c3d4-7e5f-8a9b-0c1d2e3f4a61",
  authenticated_at: "2026-01-02T03:04:05Z",
  proved_by: "passkey",
  passkeys: 2,
};

export const orgId = "0190a1b2-c3d4-7e5f-8a9b-0c1d2e3f4a5b";

/** organization is an Organization as the operator sees it. */
export function organization(state = "active", slug = "acme", id = orgId) {
  return { id, slug, state, created_at: "2026-01-02T03:04:05Z" };
}

export const invitationText = `lwi_${"A".repeat(86)}`;

export const invitationLink = {
  link: `https://launchway.example.com/join#${invitationText}`,
  expires_at: "2026-01-05T03:04:05Z",
};

const ceremony = "0190a1b2-c3d4-7e5f-8a9b-0c1d2e3f4a62";

/** member is a member of an Organization. */
export function member(id: string, role = "viewer") {
  return { id, role, state: "active", origin: "first_owner", joined_at: "2026-01-02T03:04:05Z" };
}

/** The answers of a browser with no session of either kind. */
export const nobody: Readonly<Record<string, Reply>> = {
  "GET /v1/access/me": problem(401, "unauthenticated"),
  "GET /v1/access/member/me": problem(401, "unauthenticated"),
};

/** The answers of a person signed in to an Organization, and nothing else. */
export const asMember: Readonly<Record<string, Reply>> = {
  "GET /v1/access/me": problem(401, "unauthenticated"),
  "GET /v1/access/member/me": { status: 200, body: memberMe },
  "GET /v1/access/member/passkeys": passkeys(2),
  "GET /v1/access/member/sessions": sessions(1),
  "GET /v1/access/member/identities": { status: 200, body: { identities: [] } },
  "GET /v1/access/member/sign-in/providers?organization=acme": { status: 200, body: { providers: [] } },
  "GET /v1/organizations/acme/invitations": { status: 200, body: { invitations: [] } },
  "GET /v1/organizations/acme/former-members?limit=20": { status: 200, body: { items: [] } },
};

export const memberStepUp: Readonly<Record<string, Reply>> = {
  "POST /v1/access/member/step-up/start": { status: 200, body: { ceremony, options: requestOptions } },
  "POST /v1/access/member/step-up/finish": { status: 204 },
};

export const addMemberPasskey: Readonly<Record<string, Reply>> = {
  "POST /v1/access/member/passkeys/start": { status: 200, body: { ceremony, options: creation } },
  "POST /v1/access/member/passkeys/finish": { status: 204 },
};

/** openInvitation is what an invitation's link is for, as the server says it. */
export const openInvitation = {
  organization: "acme",
  role: "viewer",
  name: "Sam Example",
  expires_at: "2026-01-05T03:04:05Z",
  providers: [] as readonly { readonly connection: string; readonly name: string }[],
};

export const accept: Readonly<Record<string, Reply>> = {
  "POST /v1/access/invitations/read": { status: 200, body: openInvitation },
  "POST /v1/access/invitations/start": { status: 200, body: creation },
  "POST /v1/access/invitations/finish": { status: 204 },
};

/** Another person, in another Organization: what "who am I" answers after the browser's session changed under an open page. */
export const otherMe = {
  ...memberMe,
  member: "0190a1b2-c3d4-7e5f-8a9b-0c1d2e3f4ab0",
  organization: { id: "0190a1b2-c3d4-7e5f-8a9b-0c1d2e3f4ab1", slug: "globex" },
};
