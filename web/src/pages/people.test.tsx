import { act, fireEvent, render, renderHook, screen, waitFor, within } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";
import { memberSession, useOrganizationSlug } from "../access/memberSession.ts";
import { fakeServer, problem, type Reply } from "../api/testing.server.ts";
import { App } from "../app/App.tsx";
import { fakeAuthenticator, refuse } from "../webauthn/testing.passkeys.ts";
import { Join } from "./Join.tsx";
import { OrganizationSignIn } from "./OrganizationSignIn.tsx";
import { Account } from "./organization/Account.tsx";
import { Recover } from "./Recover.tsx";
import { Setup } from "./Setup.tsx";
import {
  accept,
  addMemberPasskey,
  asMember,
  invitationLink,
  invitationText,
  member,
  memberMe,
  nobody,
  openInvitation,
  organization,
} from "./testing.member.ts";
import { creation, me, requestOptions } from "./testing.operator.ts";

const people = "0190a1b2-c3d4-7e5f-8a9b-0c1d2e3f4a90";

type Routes = Readonly<Record<string, Reply | readonly Reply[]>>;

/** learn signs a person in to the example's Organization: the session itself names it. */
async function learn(me: typeof memberMe = memberMe): Promise<void> {
  fakeServer({ "GET /v1/access/member/me": { status: 200, body: me } });
  await memberSession.read();
}

async function signedOutPerson(path: string, routes: Routes = {}, authenticator = true) {
  window.localStorage.clear();
  memberSession.signedOut();
  window.history.replaceState(null, "", path);
  if (authenticator) {
    fakeAuthenticator();
  }
  const sent = fakeServer({ ...nobody, ...routes });
  await memberSession.read();
  return sent;
}

const signIn: Routes = {
  "POST /v1/access/member/sign-in/start": { status: 200, body: requestOptions },
  "POST /v1/access/member/sign-in/finish": { status: 204 },
  "GET /v1/access/member/me": { status: 200, body: memberMe },
};

describe("signing in to an Organization", () => {
  it("names the Organization by its slug, uses the passkey, and opens Home", async () => {
    const sent = await signedOutPerson("/organization/sign-in");
    fakeServer(signIn);
    render(<OrganizationSignIn />);
    fireEvent.change(screen.getByLabelText("Organization"), { target: { value: " Acme " } });
    fireEvent.click(screen.getByRole("button", { name: "Sign in with a passkey" }));
    await waitFor(() => expect(window.location.pathname).toBe("/"));
    expect(sent).toHaveLength(1);
  });

  it("offers the slug last signed in with on this device, the one place a slug is typed", async () => {
    await signedOutPerson("/organization/sign-in");
    fakeServer(signIn);
    const { unmount } = render(<OrganizationSignIn />);
    expect((screen.getByLabelText("Organization") as HTMLInputElement).value).toBe("");
    fireEvent.change(screen.getByLabelText("Organization"), { target: { value: "acme" } });
    fireEvent.click(screen.getByRole("button", { name: "Sign in with a passkey" }));
    await waitFor(() => expect(window.location.pathname).toBe("/"));
    unmount();
    window.history.replaceState(null, "", "/organization/sign-in");
    render(<OrganizationSignIn />);
    expect((screen.getByLabelText("Organization") as HTMLInputElement).value).toBe("acme");
  });

  it("takes the slug from the page that sent the browser here, and goes back to it", async () => {
    await signedOutPerson("/organization/sign-in?next=%2Fo%2Fbeta%2Fmembers");
    const sent = fakeServer(signIn);
    render(<OrganizationSignIn />);
    expect((screen.getByLabelText("Organization") as HTMLInputElement).value).toBe("beta");
    fireEvent.click(screen.getByRole("button", { name: "Sign in with a passkey" }));
    await waitFor(() => expect(window.location.pathname).toBe("/o/beta/members"));
    expect(sent[0]?.body).toEqual({ organization: "beta" });
  });

  it("goes back to another page of the person that sent the browser here", async () => {
    await signedOutPerson("/organization/sign-in?next=%2Faccount");
    fakeServer(signIn);
    render(<OrganizationSignIn />);
    expect((screen.getByLabelText("Organization") as HTMLInputElement).value).toBe("");
    fireEvent.change(screen.getByLabelText("Organization"), { target: { value: "acme" } });
    fireEvent.click(screen.getByRole("button", { name: "Sign in with a passkey" }));
    await waitFor(() => expect(window.location.pathname).toBe("/account"));
  });

  it("goes back to a page named with a slash after it", async () => {
    await signedOutPerson(`/organization/sign-in?${new URLSearchParams({ next: "/account/?from=link" }).toString()}`);
    fakeServer(signIn);
    render(<OrganizationSignIn />);
    fireEvent.change(screen.getByLabelText("Organization"), { target: { value: "acme" } });
    fireEvent.click(screen.getByRole("button", { name: "Sign in with a passkey" }));
    await waitFor(() => expect(window.location.pathname).toBe("/account"));
    expect(window.location.search).toBe("?from=link");
  });

  it.each([
    ["another Organization's page", "/o/beta/members"],
    ["an operator's page", "/operator/account"],
  ])("goes Home, not to %s", async (_, next) => {
    await signedOutPerson(`/organization/sign-in?${new URLSearchParams({ next }).toString()}`);
    fakeServer(signIn);
    render(<OrganizationSignIn />);
    fireEvent.change(screen.getByLabelText("Organization"), { target: { value: "acme" } });
    fireEvent.click(screen.getByRole("button", { name: "Sign in with a passkey" }));
    await waitFor(() => expect(window.location.pathname).toBe("/"));
  });

  it("asks for a valid slug before sending anything", async () => {
    await signedOutPerson("/organization/sign-in");
    const sent = fakeServer(signIn);
    render(<OrganizationSignIn />);
    fireEvent.click(screen.getByRole("button", { name: "Sign in with a passkey" }));
    expect(screen.getByText("Enter the slug.")).toBeTruthy();
    fireEvent.change(screen.getByLabelText("Organization"), { target: { value: "9lives" } });
    expect(screen.getByText(/^A slug is lower-case letters/)).toBeTruthy();
    expect(sent).toHaveLength(0);
  });

  it("refuses the same way whether the Organization, the member or the passkey is wrong", async () => {
    await signedOutPerson("/organization/sign-in");
    fakeServer({ ...signIn, "POST /v1/access/member/sign-in/finish": problem(401, "unauthenticated") });
    render(<OrganizationSignIn />);
    fireEvent.change(screen.getByLabelText("Organization"), { target: { value: "acme" } });
    fireEvent.click(screen.getByRole("button", { name: "Sign in with a passkey" }));
    const alert = await screen.findByRole("alert");
    expect(alert.textContent).toContain("That passkey was not accepted here");
    expect(alert.textContent).toContain("are all refused the same way");
  });

  it.each([
    ["POST /v1/access/member/sign-in/start", "Too many sign-ins from this address"],
    ["POST /v1/access/member/sign-in/finish", "Too many refused sign-ins from this address"],
  ])("says slowed tries are slowed (%s)", async (route, words) => {
    await signedOutPerson("/organization/sign-in");
    fakeServer({ ...signIn, [route]: problem(429, "rate_limited", 5) });
    render(<OrganizationSignIn />);
    fireEvent.change(screen.getByLabelText("Organization"), { target: { value: "acme" } });
    fireEvent.click(screen.getByRole("button", { name: "Sign in with a passkey" }));
    expect((await screen.findByRole("alert")).textContent).toContain(words);
  });

  it("stays, and says so, when the browser did not keep the session", async () => {
    await signedOutPerson("/organization/sign-in");
    fakeServer({ ...signIn, "GET /v1/access/member/me": problem(401, "unauthenticated") });
    render(<OrganizationSignIn />);
    fireEvent.change(screen.getByLabelText("Organization"), { target: { value: "acme" } });
    fireEvent.click(screen.getByRole("button", { name: "Sign in with a passkey" }));
    expect(await screen.findByRole("heading", { name: "This browser did not keep the session" })).toBeTruthy();
    expect(window.location.pathname).toBe("/organization/sign-in");
  });

  it("says why it is signed out, that signing in again ends a session, and when passkeys cannot be used", async () => {
    await signedOutPerson("/organization/sign-in", {}, false);
    memberSession.ended();
    const { unmount } = render(<OrganizationSignIn />);
    expect(screen.getByText(/Your session ended/)).toBeTruthy();
    expect(screen.getByText("This browser cannot use passkeys here")).toBeTruthy();
    expect(screen.queryByRole("button", { name: "Sign in with a passkey" })).toBeNull();
    expect(screen.getByRole("button", { name: "Use an identity provider" })).toBeTruthy();
    unmount();
    fakeServer({ "GET /v1/access/member/me": { status: 200, body: memberMe } });
    await memberSession.read();
    render(<OrganizationSignIn />);
    expect(screen.getByText(/You are signed in to an Organization already/)).toBeTruthy();
  });

  it("shows a session that could not be checked", async () => {
    await signedOutPerson("/organization/sign-in");
    fakeServer({ "GET /v1/access/member/me": problem(503, "unavailable") });
    await memberSession.read();
    render(<OrganizationSignIn />);
    expect(screen.getByRole("alert").textContent).toContain("req-unavailable");
  });
});

const join = `/join#${invitationText}`;

describe("joining an Organization", () => {
  it("takes the invitation out of the address, registers a passkey with it, and lands signed in", async () => {
    await signedOutPerson(join);
    const sent = fakeServer({ ...accept, "GET /v1/access/member/me": { status: 200, body: memberMe } });
    render(<Join />);
    expect(window.location.hash).toBe("");
    expect(window.location.href).not.toContain(invitationText);
    expect(document.documentElement.outerHTML).not.toContain(invitationText);
    fireEvent.click(await screen.findByRole("button", { name: "Accept and register a passkey" }));
    await waitFor(() => expect(window.location.pathname).toBe("/account"));
    expect(window.localStorage.getItem("launchway.last-organization")).toBe("acme");
    expect(sent[0]?.route).toBe("POST /v1/access/invitations/read");
    expect(sent[0]?.body).toEqual({ invitation: invitationText });
    expect(JSON.stringify({ ...window.localStorage, ...window.sessionStorage })).not.toContain(invitationText);
  });

  it("says an address with no invitation holds none, and sends nothing", async () => {
    const sent = await signedOutPerson("/join#lwi_short");
    render(<Join />);
    expect(screen.getByRole("heading", { name: "This address holds no invitation" })).toBeTruthy();
    expect(screen.queryByRole("button")).toBeNull();
    expect(sent).toHaveLength(1);
  });

  it.each([
    [{ "POST /v1/access/invitations/start": problem(401, "unauthenticated") }, "This invitation cannot be used"],
    [{ "POST /v1/access/invitations/start": problem(429, "rate_limited", 10) }, "Waiting does not void the invitation"],
    [{ "POST /v1/access/invitations/finish": problem(401, "unauthenticated") }, "The registration was not accepted"],
    [{ "POST /v1/access/invitations/finish": problem(409, "conflict") }, "This passkey is registered already"],
  ])("says what a refusal means, without saying whether anything exists (%#)", async (refusal, words) => {
    await signedOutPerson(join);
    fakeServer({ ...accept, ...refusal });
    render(<Join />);
    fireEvent.click(await screen.findByRole("button", { name: "Accept and register a passkey" }));
    const alert = await screen.findByRole("alert");
    expect(alert.textContent).toContain(words);
    expect(alert.textContent).not.toMatch(/does not exist|no such|not found/i);
  });

  it("says a closed passkey prompt changed nothing, and a session the browser did not keep", async () => {
    await signedOutPerson(join);
    fakeAuthenticator({ create: refuse("NotAllowedError") });
    fakeServer({ ...accept, "GET /v1/access/member/me": problem(401, "unauthenticated") });
    render(<Join />);
    fireEvent.click(await screen.findByRole("button", { name: "Accept and register a passkey" }));
    expect((await screen.findByRole("alert")).textContent).toContain("closed or refused");
    fakeAuthenticator();
    fireEvent.click(screen.getByRole("button", { name: "Accept and register a passkey" }));
    expect(await screen.findByRole("heading", { name: "This browser did not keep the session" })).toBeTruthy();
  });

  it("explains when this browser cannot use passkeys", async () => {
    await signedOutPerson(join, accept, false);
    render(<Join />);
    expect(await screen.findByText("This browser cannot use passkeys here")).toBeTruthy();
  });

  it("says which Organization it is, as what, under which name and until when, before anything is accepted", async () => {
    await signedOutPerson(join, accept);
    render(<Join />);
    const said = (await screen.findByText(/You are invited to be/)).textContent;
    expect(said).toContain("a Viewer of acme, as Sam Example");
    expect(said).toContain("until");
    expect(document.documentElement.outerHTML).not.toContain(invitationText);
  });

  it("offers no way to accept an invitation the server refuses", async () => {
    await signedOutPerson(join, { ...accept, "POST /v1/access/invitations/read": problem(401, "unauthenticated") });
    render(<Join />);
    expect((await screen.findByRole("alert")).textContent).toContain("This invitation cannot be used");
    expect(screen.queryByRole("button")).toBeNull();
  });

  it("reads the invitation again when the server could not answer", async () => {
    await signedOutPerson(join, {
      ...accept,
      "POST /v1/access/invitations/read": [
        problem(503, "unavailable"),
        accept["POST /v1/access/invitations/read"] as Reply,
      ],
    });
    render(<Join />);
    fireEvent.click(await screen.findByRole("button", { name: "Try again" }));
    expect(await screen.findByRole("button", { name: "Accept and register a passkey" })).toBeTruthy();
  });

  it("accepts with a passkey the person has", async () => {
    await signedOutPerson(join);
    const sent = fakeServer({
      ...accept,
      "POST /v1/access/invitations/passkey/start": { status: 200, body: requestOptions },
      "POST /v1/access/invitations/passkey/finish": { status: 204 },
      "GET /v1/access/member/me": { status: 200, body: memberMe },
    });
    render(<Join />);
    fireEvent.click(await screen.findByRole("button", { name: "Use a passkey I have here" }));
    await waitFor(() => expect(window.location.pathname).toBe("/account"));
    expect(sent.find((s) => s.route.endsWith("/passkey/start"))?.body).toEqual({ invitation: invitationText });
  });

  it("says a passkey of a member already is one, and that the invitation is still open", async () => {
    await signedOutPerson(join);
    fakeServer({
      ...accept,
      "POST /v1/access/invitations/passkey/start": { status: 200, body: requestOptions },
      "POST /v1/access/invitations/passkey/finish": problem(409, "conflict"),
    });
    render(<Join />);
    fireEvent.click(await screen.findByRole("button", { name: "Use a passkey I have here" }));
    expect((await screen.findByRole("alert")).textContent).toContain("You are a member already");
  });

  it("goes to a provider of the Organization to accept, with the invitation in the body only", async () => {
    const left = vi.spyOn(window.location, "assign").mockImplementation(() => undefined);
    await signedOutPerson(join);
    const route = "POST /v1/access/invitations/provider/start";
    const provider = { connection: people, name: "Example ID" };
    const sent = fakeServer({
      ...accept,
      "POST /v1/access/invitations/read": { status: 200, body: { ...openInvitation, providers: [provider] } },
      [route]: [
        problem(401, "unauthenticated"),
        { status: 200, body: { address: "https://id.example.com/authorize?state=s" } },
      ],
    });
    render(<Join />);
    fireEvent.click(await screen.findByRole("button", { name: "Continue with Example ID" }));
    expect((await screen.findByRole("alert")).textContent).toContain("This invitation cannot be used");
    fireEvent.click(screen.getByRole("button", { name: "Continue with Example ID" }));
    await waitFor(() => expect(left).toHaveBeenCalledWith("https://id.example.com/authorize?state=s"));
    expect(sent.find((s) => s.route === route)?.body).toEqual({
      invitation: invitationText,
      connection: people,
      return_to: "/account",
    });
  });
});

const recovery: Routes = {
  "POST /v1/access/member/recovery/start": { status: 200, body: creation },
  "POST /v1/access/member/recovery/finish": { status: 204 },
  "GET /v1/access/member/me": { status: 200, body: memberMe },
};

function typeCode(code: string): void {
  fireEvent.change(screen.getByLabelText("Recovery code"), { target: { value: code } });
  fireEvent.click(screen.getByRole("button", { name: "Register a new passkey" }));
}

describe("recovering access with a host code", () => {
  it("registers a new passkey with the code, forgets the code, and lands signed in", async () => {
    await signedOutPerson("/recover");
    const sent = fakeServer(recovery);
    render(<Recover />);
    typeCode("  lwc_abcd-efgh ");
    await waitFor(() => expect(window.location.pathname).toBe("/account"));
    expect(sent[0]?.body).toEqual({ code: "lwc_abcd-efgh" });
    expect(window.localStorage.getItem("launchway.last-organization")).toBe("acme");
  });

  it("asks for a code before sending anything, and moves the focus to the box", async () => {
    await signedOutPerson("/recover");
    const sent = fakeServer(recovery);
    render(<Recover />);
    typeCode("  ");
    expect(screen.getByText("Enter the code the host printed.")).toBeTruthy();
    expect(document.activeElement).toBe(screen.getByLabelText("Recovery code"));
    expect(sent).toHaveLength(0);
  });

  it("keeps a code refused at the start to correct, and empties the box once it is spent", async () => {
    await signedOutPerson("/recover");
    fakeServer({
      ...recovery,
      "POST /v1/access/member/recovery/start": [problem(401, "unauthenticated"), { status: 200, body: creation }],
      "POST /v1/access/member/recovery/finish": problem(401, "unauthenticated"),
    });
    render(<Recover />);
    typeCode("lwc_wrong");
    expect((await screen.findByRole("alert")).textContent).toContain("The code was not accepted");
    expect((screen.getByLabelText("Recovery code") as HTMLInputElement).value).toBe("lwc_wrong");
    fireEvent.click(screen.getByRole("button", { name: "Register a new passkey" }));
    await waitFor(() => expect(screen.getByRole("alert").textContent).toContain("The registration was not accepted"));
    expect((screen.getByLabelText("Recovery code") as HTMLInputElement).value).toBe("");
    expect(document.documentElement.outerHTML).not.toContain("lwc_wrong");
  });

  it("says slowed tries are slowed, and that waiting does not void the code", async () => {
    await signedOutPerson("/recover");
    fakeServer({ "POST /v1/access/member/recovery/start": problem(429, "rate_limited", 10) });
    render(<Recover />);
    typeCode("lwc_x");
    expect((await screen.findByRole("alert")).textContent).toContain("Waiting does not void the code");
  });

  it("stays, and says so, when the browser did not keep the session", async () => {
    await signedOutPerson("/recover");
    fakeServer({ ...recovery, "GET /v1/access/member/me": problem(401, "unauthenticated") });
    render(<Recover />);
    typeCode("lwc_x");
    expect(await screen.findByRole("heading", { name: "This browser did not keep the session" })).toBeTruthy();
    expect((screen.getByLabelText("Recovery code") as HTMLInputElement).value).toBe("");
  });

  it("explains where a code comes from, a step away, and when passkeys cannot be used", async () => {
    await signedOutPerson("/recover", {}, false);
    render(<Recover />);
    const where = screen.getByText("Where do I get a code?").closest("details");
    expect(where?.open).toBe(false);
    expect(where?.textContent).toContain("server recovery-code -organization SLUG -member MEMBER_ID");
    expect(screen.getByText("This browser cannot use passkeys here")).toBeTruthy();
  });
});

function asPerson(path: string, routes: Routes = {}) {
  window.history.replaceState(null, "", path);
  fakeAuthenticator();
  const sent = fakeServer({ ...asMember, ...routes });
  render(<App />);
  return sent;
}

const orgId2 = "0190a1b2-c3d4-7e5f-8a9b-0c1d2e3f4a91";
const members = (items: readonly unknown[], next?: string): Reply => ({
  status: 200,
  body: next === undefined ? { items } : { items, next_cursor: next },
});

describe("the members of an Organization", () => {
  it("lists them with their roles, marks the person, and keeps the rest a step away", async () => {
    const sent = asPerson("/o/acme/members", {
      "GET /v1/organizations/acme/members?limit=50": members([member(memberMe.member, "owner")], "c1"),
      "GET /v1/organizations/acme/members?cursor=c1&limit=50": members([member(people)]),
    });
    expect(await screen.findByRole("heading", { level: 1, name: "Members" })).toBeTruthy();
    const you = (await screen.findByRole("heading", { level: 3, name: "You" })).closest("li") as HTMLElement;
    expect(within(you).getByText("Owner", { selector: ".pill" })).toBeTruthy();
    expect(you.querySelector("details")?.open).toBe(false);
    expect(you.querySelector("details")?.textContent).toContain("Accepted the first Owner's invitation");
    fireEvent.click(screen.getByRole("button", { name: "Show more" }));
    const other = (await screen.findByRole("heading", { level: 3, name: "A member" })).closest("li") as HTMLElement;
    expect(within(other).getByText("Viewer", { selector: ".pill" })).toBeTruthy();
    expect(
      sent.filter((s) => s.route.includes("/members") && s.route.includes("limit=50")).map((s) => s.route),
    ).toEqual(["GET /v1/organizations/acme/members?limit=50", "GET /v1/organizations/acme/members?cursor=c1&limit=50"]);
    const nav = screen.getByRole("navigation", { name: "Main" });
    expect(within(nav).getByRole("link", { name: "Settings" }).getAttribute("aria-current")).toBe("page");
    expect(screen.getByText("Owner of acme")).toBeTruthy();
  });

  it("lets an Owner give a member another role, then reads the list again", async () => {
    const route = `PUT /v1/organizations/acme/members/${people}/role`;
    const sent = asPerson("/o/acme/members", {
      "GET /v1/organizations/acme/members?limit=50": [
        members([member(memberMe.member, "owner"), member(people)]),
        members([member(memberMe.member, "owner"), member(people, "owner")]),
      ],
      [route]: { status: 204 },
    });
    fireEvent.click(await screen.findByRole("button", { name: `Change role of member ${people}` }));
    const question = screen.getByRole("group", { name: `Role of member ${people}` });
    expect(document.activeElement).toBe(within(question).getByLabelText("Role"));
    expect((within(question).getByRole("button", { name: "Give this role" }) as HTMLButtonElement).disabled).toBe(true);
    fireEvent.change(within(question).getByLabelText("Role"), { target: { value: "owner" } });
    fireEvent.click(within(question).getByRole("button", { name: "Give this role" }));
    const notice = await screen.findByText("The member is Owner now.");
    await waitFor(() => expect(notice.closest(".notice")).toBe(document.activeElement));
    const put = sent.find((s) => s.route === route);
    expect(put?.body).toEqual({ role: "owner" });
    expect(put?.headers.get("X-Launchway-CSRF")).toBe("1");
    await waitFor(() => expect(screen.getAllByText("Owner", { selector: ".pill" })).toHaveLength(2));
  });

  it.each([
    [problem(409, "conflict"), "The last Owner keeps the role"],
    [problem(403, "organization_suspended"), "The Organization is suspended"],
  ])("says why a role was not given (%#), and puts the question away on request", async (reply, words) => {
    asPerson("/o/acme/members", {
      "GET /v1/organizations/acme/members?limit=50": members([member(memberMe.member, "owner")]),
      [`PUT /v1/organizations/acme/members/${memberMe.member}/role`]: reply,
    });
    const opener = await screen.findByRole("button", { name: `Change role of member ${memberMe.member}` });
    fireEvent.click(opener);
    fireEvent.change(screen.getByLabelText("Role"), { target: { value: "viewer" } });
    fireEvent.click(screen.getByRole("button", { name: "Give this role" }));
    const alert = await screen.findByRole("alert");
    expect(alert.textContent).toContain(words);
    await waitFor(() => expect(alert.closest(".focus-here")).toBe(document.activeElement));
    fireEvent.click(screen.getByRole("button", { name: "Keep it" }));
    expect(screen.queryByLabelText("Role")).toBeNull();
    expect(document.activeElement?.textContent).toBe("Change role");
  });

  it("offers a Viewer no role to give", async () => {
    window.history.replaceState(null, "", "/o/acme/members");
    fakeAuthenticator();
    fakeServer({
      ...asMember,
      "GET /v1/access/member/me": { status: 200, body: { ...memberMe, role: "viewer" } },
      "GET /v1/organizations/acme/members?limit=50": members([member(memberMe.member)]),
    });
    render(<App />);
    await screen.findByRole("heading", { level: 3, name: "You" });
    expect(screen.queryByRole("button", { name: /^Change role of/ })).toBeNull();
  });

  it("says an address of another Organization is not the person's, and sends nothing to it", async () => {
    const sent = asPerson("/o/other/members");
    expect(await screen.findByRole("heading", { name: "This is not your Organization" })).toBeTruthy();
    expect(within(screen.getByRole("main")).getByRole("link", { name: "Open its members" }).getAttribute("href")).toBe(
      "/o/acme/members",
    );
    expect(sent.some((s) => s.route.includes("/organizations/other"))).toBe(false);
  });

  it("shows a failure that is not about the slug as it is", async () => {
    asPerson("/o/acme/members", { "GET /v1/organizations/acme/members?limit=50": problem(503, "unavailable") });
    const alert = await screen.findByRole("alert");
    expect(alert.textContent).toContain("req-unavailable");
  });
});

describe("the Organization of a signed-in person", () => {
  it("is known from the session on every page, so Settings leads straight to its members", async () => {
    asPerson("/", { "GET /v1/organizations/acme/members?limit=50": members([member(memberMe.member, "owner")]) });
    await screen.findByText("Here is acme right now.");
    const nav = screen.getByRole("navigation", { name: "Main" });
    fireEvent.click(within(nav).getByRole("link", { name: "Settings" }));
    const link = await screen.findByRole("link", { name: /^Members/ });
    expect(link.getAttribute("href")).toBe("/o/acme/members");
    fireEvent.click(link);
    await screen.findByRole("heading", { level: 3, name: "You" });
    expect(window.location.pathname).toBe("/o/acme/members");
  });

  it("has no page of its own to open: the old address is not found", async () => {
    asPerson("/organization");
    expect(await screen.findByRole("heading", { name: "Page not found" })).toBeTruthy();
  });
});

describe("the person's account", () => {
  it("draws nothing for a browser with no person's session", () => {
    memberSession.signedOut();
    const { container } = render(<Account />);
    expect(container.textContent).toBe("");
  });

  it("shows their passkeys and sessions, and the way back in with their member id and slug", async () => {
    await learn();
    asPerson("/account");
    expect(await screen.findByRole("heading", { level: 1, name: "Your account" })).toBeTruthy();
    expect(await screen.findAllByRole("button", { name: /^Remove the passkey added/ })).toHaveLength(2);
    const lost = screen.getByText("Lost every passkey?").closest("details");
    expect(lost?.open).toBe(false);
    expect(lost?.textContent).toContain(
      `server recovery-code -organization acme -member ${memberMe.member} -reason lost_passkeys`,
    );
    const details = screen.getByText("Account details").closest("details");
    expect(details?.textContent).toContain(memberMe.organization.id);
    expect(details?.textContent).toContain("Owner of acme");
  });

  it("adds a passkey of the person, and ends another session of theirs", async () => {
    const sent = asPerson("/account", { ...addMemberPasskey, "DELETE /v1/access/member/sessions/s2": { status: 204 } });
    fireEvent.click(await screen.findByRole("button", { name: "Add a passkey" }));
    expect(await screen.findByText("The passkey is added. You can sign in with it now.")).toBeTruthy();
    fireEvent.click(await screen.findByRole("button", { name: /^End the session started/ }));
    expect(await screen.findByText(/The session is ended/)).toBeTruthy();
    expect(sent.map((s) => s.route)).toEqual(
      expect.arrayContaining([
        "POST /v1/access/member/passkeys/start",
        "POST /v1/access/member/passkeys/finish",
        "DELETE /v1/access/member/sessions/s2",
      ]),
    );
    expect(sent.some((s) => s.route.startsWith("POST /v1/access/passkeys"))).toBe(false);
  });

  it("signs the person out, and only the person, to the Organization's sign-in, with no Organization after", async () => {
    await learn();
    window.history.replaceState(null, "", "/account");
    fakeAuthenticator();
    const sent = fakeServer({
      ...asMember,
      "GET /v1/access/me": { status: 200, body: me },
      "POST /v1/access/member/sign-out": { status: 204 },
    });
    render(<App />);
    fireEvent.click(await screen.findByRole("button", { name: "Sign out of acme" }));
    await waitFor(() => expect(window.location.pathname).toBe("/organization/sign-in"));
    const { result } = renderHook(() => useOrganizationSlug());
    expect(result.current).toBeNull();
    expect(sent.find((s) => s.route === "POST /v1/access/member/sign-out")?.headers.get("X-Launchway-CSRF")).toBe("1");
    expect(sent.some((s) => s.route === "POST /v1/access/sign-out")).toBe(false);
  });
});

describe("both sessions in one browser", () => {
  const both: Routes = {
    ...asMember,
    "GET /v1/access/me": { status: 200, body: me },
    "POST /v1/access/sign-out": { status: 204 },
    "POST /v1/access/member/sign-out": { status: 204 },
  };

  it("names what each sign-out ends, and signs out of both first", async () => {
    await learn();
    window.history.replaceState(null, "", "/account");
    fakeAuthenticator();
    const sent = fakeServer(both);
    render(<App />);
    const foot = await screen.findByRole("button", { name: "Sign out of both" });
    const names = screen.getAllByRole("button", { name: /^Sign out/ }).map((b) => b.textContent);
    expect(names).toEqual(["Sign out of both", "Sign out as the operator", "Sign out of acme"]);
    fireEvent.click(within(screen.getByRole("navigation", { name: "Main" })).getByRole("link", { name: "Settings" }));
    expect(await screen.findByRole("link", { name: /^Your operator account/ })).toBeTruthy();
    expect(screen.getByRole("link", { name: /^Your account/ })).toBeTruthy();
    fireEvent.click(foot);
    await waitFor(() => expect(window.location.pathname).toBe("/sign-in"));
    expect(sent.filter((s) => s.route.endsWith("/sign-out")).map((s) => s.route)).toEqual([
      "POST /v1/access/sign-out",
      "POST /v1/access/member/sign-out",
    ]);
    expect(memberSession.now().state).toBe("signed-out");
  });

  it("signs out as the operator only, and keeps the person signed in", async () => {
    await learn();
    window.history.replaceState(null, "", "/account");
    fakeAuthenticator();
    const sent = fakeServer(both);
    render(<App />);
    fireEvent.click(await screen.findByRole("button", { name: "Sign out as the operator" }));
    await waitFor(() => expect(window.location.pathname).toBe("/sign-in"));
    expect(sent.some((s) => s.route === "POST /v1/access/member/sign-out")).toBe(false);
    expect(memberSession.now().state).toBe("signed-in");
  });

  it("stops at a sign-out that did not end, and says why", async () => {
    await learn();
    window.history.replaceState(null, "", "/account");
    fakeAuthenticator();
    const sent = fakeServer({ ...both, "POST /v1/access/sign-out": problem(503, "unavailable") });
    render(<App />);
    fireEvent.click(await screen.findByRole("button", { name: "Sign out of both" }));
    expect((await screen.findByRole("alert")).textContent).toContain("Not signed out");
    expect(sent.some((s) => s.route === "POST /v1/access/member/sign-out")).toBe(false);
  });
});

describe("the slug of the session", () => {
  it("is never shown for a session that is now another Organization's", async () => {
    await learn();
    const { result } = renderHook(() => useOrganizationSlug());
    expect(result.current).toBe("acme");
    fakeServer({
      "GET /v1/access/member/me": {
        status: 200,
        body: { ...memberMe, organization: { id: orgId2, slug: "beta" } },
      },
    });
    await act(() => memberSession.read());
    expect(result.current).toBe("beta");
  });

  it("is none for a browser with no person's session", async () => {
    memberSession.signedOut();
    const { result } = renderHook(() => useOrganizationSlug());
    expect(result.current).toBeNull();
  });
});

describe("replacing a person's session", () => {
  it.each([
    ["joining", `/join#${invitationText}`, Join, "Accepting ends that session here."],
    ["recovering", "/recover", Recover, "Recovering ends that session here."],
  ])("says so before %s", async (_, path, Page, words) => {
    await learn();
    window.history.replaceState(null, "", path);
    fakeAuthenticator();
    fakeServer(accept);
    render(<Page />);
    expect(await screen.findByText(new RegExp(words))).toBeTruthy();
  });

  it("says nothing of it for a browser with no person's session", async () => {
    await signedOutPerson("/recover");
    render(<Recover />);
    expect(screen.queryByText(/ends that session here/)).toBeNull();
  });
});

describe("the first run's second half", () => {
  const setup: Routes = {
    "POST /v1/access/setup/start": { status: 200, body: creation },
    "POST /v1/access/setup/finish": { status: 204 },
    "GET /v1/access/me": { status: 200, body: me },
  };

  async function registered(routes: Routes) {
    await signedOutPerson("/setup");
    fakeServer({ "GET /v1/access/me": problem(401, "unauthenticated") });
    const { readSession } = await import("../access/session.ts");
    await readSession();
    const sent = fakeServer({ ...setup, ...routes });
    render(<Setup />);
    fireEvent.change(screen.getByLabelText("Code from the host"), { target: { value: "lwc_code" } });
    fireEvent.click(screen.getByRole("button", { name: "Register a passkey" }));
    return sent;
  }

  it("goes on to create the first Organization on an installation that has none, and hands it over", async () => {
    await registered({
      "GET /v1/operator/organizations?limit=1": { status: 200, body: { items: [] } },
      "POST /v1/operator/organizations": {
        status: 201,
        body: { organization: organization(), invitation: invitationLink },
      },
    });
    expect(await screen.findByRole("heading", { level: 1, name: "Create the first Organization" })).toBeTruthy();
    expect(screen.getByRole("link", { name: "Go to your account" })).toBeTruthy();
    fireEvent.change(screen.getByLabelText("Name"), { target: { value: "Acme" } });
    fireEvent.click(screen.getByRole("button", { name: "Create the Organization" }));
    expect(await screen.findByRole("button", { name: "Show the link" })).toBeTruthy();
    expect(screen.getByRole("button", { name: "Accept it now" })).toBeTruthy();
  });

  it("goes to the account on an installation that has an Organization", async () => {
    await registered({
      "GET /v1/operator/organizations?limit=1": { status: 200, body: { items: [organization()] } },
    });
    await waitFor(() => expect(window.location.pathname).toBe("/operator/account"));
  });

  it("goes to the account when it cannot tell", async () => {
    await registered({ "GET /v1/operator/organizations?limit=1": problem(503, "unavailable") });
    await waitFor(() => expect(window.location.pathname).toBe("/operator/account"));
  });
});
