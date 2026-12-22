import { fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { beforeEach, describe, expect, it, vi } from "vitest";
import { memberSession } from "../../access/memberSession.ts";
import { fakeServer, problem, type Reply } from "../../api/testing.server.ts";
import { App } from "../../app/App.tsx";
import { fakeAuthenticator } from "../../webauthn/testing.passkeys.ts";
import { asMember, invitationLink, member, memberMe } from "../testing.member.ts";

type Routes = Readonly<Record<string, Reply | readonly Reply[]>>;

const list = "GET /v1/organizations/acme/invitations";
const invite = "POST /v1/organizations/acme/invitations";
const id = "0190a1b2-c3d4-7e5f-8a9b-0c1d2e3f4c01";
const other = "0190a1b2-c3d4-7e5f-8a9b-0c1d2e3f4c02";
const one = `/v1/organizations/acme/invitations/${id}`;

function invitation(of: string, name: string, expires = "2099-01-05T03:04:05Z") {
  return {
    id: of,
    name,
    role: "viewer",
    invited_by: memberMe.member,
    created_at: "2026-01-02T03:04:05Z",
    expires_at: expires,
  };
}

const invitations = (...items: readonly unknown[]): Reply => ({ status: 200, body: { invitations: items } });
const issued = (given: object = { link: invitationLink.link }): Reply => ({
  status: 201,
  body: { invitation: invitation(id, "Sam Example"), ...given },
});

function openMembers(routes: Routes = {}, me: object = memberMe) {
  window.history.replaceState(null, "", "/o/acme/members");
  const sent = fakeServer({
    ...asMember,
    "GET /v1/organizations/acme/members?limit=50": {
      status: 200,
      body: { items: [{ ...member(memberMe.member, "owner"), name: "Alex Example" }] },
    },
    ...routes,
    "GET /v1/access/member/me": { status: 200, body: me },
  });
  render(<App />);
  return sent;
}

async function fillIn(name: string, role = "viewer"): Promise<void> {
  fireEvent.click(await screen.findByRole("button", { name: "Invite someone" }));
  fireEvent.change(screen.getByLabelText("Name"), { target: { value: name } });
  fireEvent.change(screen.getByLabelText("Role"), { target: { value: role } });
  fireEvent.click(screen.getByRole("button", { name: "Make the invitation" }));
}

beforeEach(() => {
  memberSession.forget();
  fakeAuthenticator();
});

describe("inviting a person", () => {
  it("names them, gives a role, and hands over the link once", async () => {
    const writeText = vi.fn(() => Promise.resolve());
    Object.defineProperty(navigator, "clipboard", { value: { writeText }, configurable: true });
    const sent = openMembers({
      [list]: [invitations(), invitations(invitation(id, "Sam Example"))],
      [invite]: issued(),
    });
    expect(await screen.findByText("No invitation is waiting for an answer.")).toBeTruthy();
    await fillIn("  Sam Example ", "owner");
    expect(await screen.findByRole("heading", { name: "Give the link to Sam Example" })).toBeTruthy();
    const post = sent.find((s) => s.route === invite);
    expect(post?.body).toEqual({ name: "Sam Example", role: "owner" });
    expect(post?.headers.get("X-Launchway-CSRF")).toBe("1");
    fireEvent.click(screen.getByRole("button", { name: "Copy the link" }));
    await waitFor(() => expect(writeText).toHaveBeenCalledWith(invitationLink.link));
    expect(await screen.findByRole("list", { name: "Invitations" })).toBeTruthy();
    fireEvent.click(screen.getByRole("button", { name: "Done" }));
    expect(document.documentElement.outerHTML).not.toContain(invitationLink.link);
    expect(screen.getByRole("button", { name: "Invite someone" })).toBeTruthy();
  });

  it("says what became of the link when the answer is to a retry, which holds neither link nor name", async () => {
    const { name: _, ...unnamed } = invitation(id, "Sam Example");
    openMembers({
      [list]: invitations(),
      [invite]: { status: 201, body: { invitation: unnamed, note: "The link is shown once." } },
    });
    await fillIn("Sam Example");
    expect(await screen.findByRole("heading", { name: "Give the link to them" })).toBeTruthy();
    expect(screen.getByText("The link is shown once.")).toBeTruthy();
  });

  it("asks for a name before sending anything, and is put away on request", async () => {
    const sent = openMembers();
    await fillIn("  ");
    expect(screen.getByText("Enter the name.")).toBeTruthy();
    expect(sent.some((s) => s.route === invite)).toBe(false);
    fireEvent.click(screen.getByRole("button", { name: "Cancel" }));
    expect(screen.queryByLabelText("Name")).toBeNull();
  });

  it("says why the server refused, and what a retry's answer holds in place of the link", async () => {
    openMembers({
      [invite]: [problem(403, "organization_suspended"), issued({ note: "The link was in the first answer only." })],
    });
    await fillIn("Sam Example");
    expect((await screen.findByRole("alert")).textContent).toContain("The Organization is suspended");
    fireEvent.click(screen.getByRole("button", { name: "Make the invitation" }));
    expect(await screen.findByText("The link was in the first answer only.")).toBeTruthy();
    expect(screen.queryByRole("button", { name: "Copy the link" })).toBeNull();
  });
});

describe("the open invitations", () => {
  it("shows which ended, makes a new link, and withdraws one after asking", async () => {
    const sent = openMembers({
      [list]: [
        invitations(invitation(id, "Sam Example"), invitation(other, "Kim Example", "2026-01-03T03:04:05Z")),
        invitations(invitation(id, "Sam Example")),
        invitations(),
      ],
      [`POST ${one}/reissue`]: issued(),
      [`DELETE ${one}`]: { status: 204 },
    });
    const kim = (await screen.findByRole("heading", { level: 3, name: "Kim Example" })).closest("li") as HTMLElement;
    expect(within(kim).getByText("Ended", { selector: ".pill" })).toBeTruthy();
    fireEvent.click(screen.getByRole("button", { name: "Make a new link for Sam Example" }));
    expect(await screen.findByText(invitationLink.link)).toBeTruthy();
    fireEvent.click(await screen.findByRole("button", { name: "Withdraw the invitation of Sam Example" }));
    expect(sent.some((s) => s.route === `DELETE ${one}`)).toBe(false);
    fireEvent.click(screen.getByRole("button", { name: "Withdraw the invitation of Sam Example" }));
    expect(await screen.findByText(/The invitation of Sam Example is withdrawn/)).toBeTruthy();
    expect(screen.queryByText(invitationLink.link)).toBeNull();
  });

  it("says an invitation that is gone is gone, and reads a list that failed again", async () => {
    openMembers({
      [list]: [problem(503, "unavailable"), invitations(invitation(id, "Sam Example"))],
      [`POST ${one}/reissue`]: problem(404, "not_found"),
    });
    fireEvent.click(await screen.findByRole("button", { name: "Try again" }));
    fireEvent.click(await screen.findByRole("button", { name: "Make a new link for Sam Example" }));
    expect((await screen.findByRole("alert")).textContent).toContain("This invitation is gone");
  });

  it("are neither shown to a Viewer nor asked for", async () => {
    const sent = openMembers({}, { ...memberMe, role: "viewer" });
    expect(await screen.findByRole("heading", { level: 3, name: "Alex Example" })).toBeTruthy();
    expect(screen.queryByRole("button", { name: "Invite someone" })).toBeNull();
    expect(sent.some((s) => s.route === list)).toBe(false);
  });
});

describe("the person's own name", () => {
  it("is changed by them, on their account", async () => {
    window.history.replaceState(null, "", "/account");
    const route = "PUT /v1/access/member/name";
    const sent = fakeServer({
      ...asMember,
      "GET /v1/access/member/me": { status: 200, body: { ...memberMe, name: "Alex Example" } },
      [route]: [problem(422, "unprocessable"), { status: 204 }],
    });
    render(<App />);
    const box = (await screen.findByLabelText("Name")) as HTMLInputElement;
    const save = screen.getByRole("button", { name: "Change your name" }) as HTMLButtonElement;
    expect(box.value).toBe("Alex Example");
    expect(save.disabled).toBe(true);
    fireEvent.change(box, { target: { value: " Alexis Example " } });
    fireEvent.click(save);
    expect((await screen.findByRole("alert")).textContent).toContain("The server refused the request");
    fireEvent.click(save);
    expect(await screen.findByText("Your name is changed.")).toBeTruthy();
    expect(sent.filter((s) => s.route === route).at(-1)?.body).toEqual({ name: "Alexis Example" });
    fireEvent.click(screen.getByRole("button", { name: "Dismiss this notice" }));
    expect(screen.queryByText("Your name is changed.")).toBeNull();
  });
});
