import { fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";
import { fakeServer, problem, type Reply } from "../../api/testing.server.ts";
import { App } from "../../app/App.tsx";
import { fakeAuthenticator } from "../../webauthn/testing.passkeys.ts";
import { accept, invitationLink, invitationText, memberMe, organization, orgId } from "../testing.member.ts";
import { me } from "../testing.operator.ts";

const asOperator: Readonly<Record<string, Reply>> = {
  "GET /v1/access/me": { status: 200, body: me },
  "GET /v1/access/member/me": problem(401, "unauthenticated"),
};

function open(path: string, routes: Readonly<Record<string, Reply | readonly Reply[]>>) {
  window.history.replaceState(null, "", path);
  fakeAuthenticator();
  const sent = fakeServer({ ...asOperator, ...routes });
  render(<App />);
  return sent;
}

function section(name: string): HTMLElement {
  const s = screen.getByRole("heading", { level: 2, name }).closest("section");
  if (s === null) {
    throw new Error(`no section ${name}`);
  }
  return s;
}

const list = (items: readonly unknown[], next?: string): Reply => ({
  status: 200,
  body: next === undefined ? { items } : { items, next },
});

const second = "0190a1b2-c3d4-7e5f-8a9b-0c1d2e3f4a77";

describe("the Organizations page", () => {
  it("lists each Organization with its state, linked to its page, a page at a time", async () => {
    const sent = open("/operator/organizations", {
      "GET /v1/operator/organizations?limit=50": list([organization("active")], orgId),
      [`GET /v1/operator/organizations?after=${orgId}&limit=50`]: list([organization("suspended", "beta", second)]),
    });
    const row = (await screen.findByRole("link", { name: "acme" })).closest("li") as HTMLElement;
    expect(row.querySelector("a")?.getAttribute("href")).toBe(`/operator/organizations/${orgId}`);
    expect(within(row).getByText("Active", { selector: ".pill" })).toBeTruthy();
    expect(row.querySelector("details")?.open).toBe(false);
    expect(screen.getByText("1 shown, and more after them.")).toBeTruthy();
    fireEvent.click(screen.getByRole("button", { name: "Show more" }));
    const beta = (await screen.findByRole("link", { name: "beta" })).closest("li") as HTMLElement;
    expect(within(beta).getByText("Suspended", { selector: ".pill" })).toBeTruthy();
    expect(screen.getByText("2 shown: the whole list.")).toBeTruthy();
    expect(sent.filter((s) => s.route.includes("/v1/operator/organizations")).map((s) => s.route)).toEqual([
      "GET /v1/operator/organizations?limit=50",
      `GET /v1/operator/organizations?after=${orgId}&limit=50`,
    ]);
    expect(screen.getByRole("link", { name: "Settings" }).getAttribute("aria-current")).toBe("page");
  });

  it("shows only the state chosen, and says when none is in it", async () => {
    const sent = open("/operator/organizations", {
      "GET /v1/operator/organizations?limit=50": list([organization("active")]),
      "GET /v1/operator/organizations?state=deleting&limit=50": list([]),
    });
    await screen.findByRole("link", { name: "acme" });
    fireEvent.change(screen.getByLabelText("Show"), { target: { value: "deleting" } });
    expect(await screen.findByRole("heading", { name: "No Organization is in this state" })).toBeTruthy();
    expect(sent.at(-1)?.route).toBe("GET /v1/operator/organizations?state=deleting&limit=50");
    expect(window.location.search).toBe("?state=deleting");
  });

  it("shows the state the address names, so that Back comes back to it", async () => {
    const sent = open("/operator/organizations?state=suspended", {
      "GET /v1/operator/organizations?state=suspended&limit=50": list([organization("suspended")]),
    });
    expect((await screen.findByRole("link", { name: "acme" })).closest("li")?.textContent).toContain("Suspended");
    expect((screen.getByLabelText("Show") as HTMLSelectElement).value).toBe("suspended");
    expect(sent.some((s) => s.route === "GET /v1/operator/organizations?limit=50")).toBe(false);
  });

  it("says when there is none yet, and offers to create one", async () => {
    open("/operator/organizations", { "GET /v1/operator/organizations?limit=50": list([]) });
    expect(await screen.findByRole("heading", { name: "No Organization yet" })).toBeTruthy();
    expect(screen.getByRole("link", { name: "Create an Organization" }).getAttribute("href")).toBe(
      "/operator/organizations/new",
    );
  });

  it("shows why the list could not be read, and why a next page could not", async () => {
    open("/operator/organizations", { "GET /v1/operator/organizations?limit=50": problem(503, "unavailable") });
    expect((await screen.findByRole("alert")).textContent).toContain("req-unavailable");
  });

  it("keeps the rows read when the next page fails", async () => {
    open("/operator/organizations", {
      "GET /v1/operator/organizations?limit=50": list([organization("active")], orgId),
      [`GET /v1/operator/organizations?after=${orgId}&limit=50`]: problem(503, "unavailable"),
    });
    await screen.findByRole("link", { name: "acme" });
    fireEvent.click(screen.getByRole("button", { name: "Show more" }));
    expect((await screen.findByRole("alert")).textContent).toContain("req-unavailable");
    expect(screen.getByRole("link", { name: "acme" })).toBeTruthy();
  });
});

const created = (withInvitation: boolean): Reply => ({
  status: 201,
  body: withInvitation
    ? { organization: organization("active"), invitation: invitationLink }
    : { organization: organization() },
});

function fill(name: string, slug?: string): void {
  fireEvent.change(screen.getByLabelText("Name"), { target: { value: name } });
  if (slug !== undefined) {
    fireEvent.change(screen.getByLabelText("Slug"), { target: { value: slug } });
  }
  fireEvent.click(screen.getByRole("button", { name: "Create the Organization" }));
}

describe("the page that creates an Organization", () => {
  it("suggests the slug from the name, creates it with the safety header and a key, and hands over the invitation", async () => {
    const sent = open("/operator/organizations/new", { "POST /v1/operator/organizations": created(true) });
    await screen.findByRole("heading", { level: 1, name: "Create an Organization" });
    fireEvent.change(await screen.findByLabelText("Name"), { target: { value: "Acme" } });
    expect((screen.getByLabelText("Slug") as HTMLInputElement).value).toBe("acme");
    fill("Acme");
    expect(await screen.findByRole("heading", { name: "acme is created" })).toBeTruthy();
    const post = sent.find((s) => s.route === "POST /v1/operator/organizations");
    expect(post?.body).toEqual({ name: "Acme", slug: "acme", key: expect.stringMatching(/^web-[0-9a-f-]{36}$/) });
    expect(post?.headers.get("X-Launchway-CSRF")).toBe("1");
    expect(screen.getByRole("link", { name: "Open its page" }).getAttribute("href")).toBe(
      `/operator/organizations/${orgId}`,
    );
    expect(document.body.textContent).not.toContain(invitationText);
  });

  it.each([
    ["  Acme Widgets, Inc. ", "acme-widgets-inc"],
    ["Café Ünïon", "cafe-union"],
    ["2024 Team", "team"],
    [`${"a".repeat(39)} b`, "a".repeat(39)],
    ["!!!", ""],
  ])(
    "suggests a slug of lower-case words joined by dashes, starting with a letter, at most 40 long (%s)",
    async (name, slug) => {
      open("/operator/organizations/new", {});
      await screen.findByRole("heading", { level: 1, name: "Create an Organization" });
      fireEvent.change(screen.getByLabelText("Name"), { target: { value: name } });
      expect((screen.getByLabelText("Slug") as HTMLInputElement).value).toBe(slug);
    },
  );

  it("asks for a name and a valid slug before sending anything", async () => {
    const sent = open("/operator/organizations/new", {});
    await screen.findByRole("heading", { level: 1, name: "Create an Organization" });
    fill("", "");
    expect(screen.getByText("Enter the name.")).toBeTruthy();
    expect(screen.getByText("Enter the slug.")).toBeTruthy();
    fill("Acme", "Bad Slug");
    expect(screen.getByText(/^A slug is lower-case letters/)).toBeTruthy();
    expect(sent.some((s) => s.route === "POST /v1/operator/organizations")).toBe(false);
  });

  it("keeps the slug typed, and sends a retry of the same slug with the same key", async () => {
    const sent = open("/operator/organizations/new", {
      "POST /v1/operator/organizations": [problem(503, "unavailable"), created(true)],
    });
    await screen.findByRole("heading", { level: 1, name: "Create an Organization" });
    fill("Acme Corp", "acme");
    await screen.findByRole("alert");
    fireEvent.change(screen.getByLabelText("Name"), { target: { value: "Acme Corporation" } });
    expect((screen.getByLabelText("Slug") as HTMLInputElement).value).toBe("acme");
    fireEvent.click(screen.getByRole("button", { name: "Create the Organization" }));
    await screen.findByRole("heading", { name: "acme is created" });
    const keys = sent
      .filter((s) => s.route === "POST /v1/operator/organizations")
      .map((s) => (s.body as { key: string }).key);
    expect(keys).toHaveLength(2);
    expect(keys[0]).toBe(keys[1]);
  });

  it("says a slug is taken, or cannot be used", async () => {
    open("/operator/organizations/new", {
      "POST /v1/operator/organizations": [problem(409, "already_exists"), problem(400, "invalid_request")],
    });
    await screen.findByRole("heading", { level: 1, name: "Create an Organization" });
    fill("Acme");
    expect((await screen.findByRole("alert")).textContent).toContain("This slug is taken");
    fireEvent.click(screen.getByRole("button", { name: "Create the Organization" }));
    await waitFor(() => expect(screen.getByRole("alert").textContent).toContain("The slug or the name cannot be used"));
  });

  it("says when no invitation was issued", async () => {
    open("/operator/organizations/new", { "POST /v1/operator/organizations": created(false) });
    await screen.findByRole("heading", { level: 1, name: "Create an Organization" });
    fill("Acme");
    expect(await screen.findByText(/It has a member already, so no invitation was issued/)).toBeTruthy();
    expect(screen.queryByRole("button", { name: "Become its Owner yourself" })).toBeNull();
  });

  it("shows a field the server refused on the field itself, until it is changed", async () => {
    open("/operator/organizations/new", {
      "POST /v1/operator/organizations": {
        status: 400,
        body: {
          type: "urn:launchway:problem:invalid_request",
          title: "invalid_request",
          status: 400,
          code: "invalid_request",
          request_id: "req-invalid",
          violations: [{ pointer: "/slug", message: "This slug is kept for the installation." }],
        },
      },
    });
    await screen.findByRole("heading", { level: 1, name: "Create an Organization" });
    fill("Admin");
    await screen.findByRole("alert");
    const slug = screen.getByLabelText("Slug");
    expect(slug.getAttribute("aria-invalid")).toBe("true");
    const said = (slug.getAttribute("aria-describedby") ?? "")
      .split(" ")
      .map((id) => document.getElementById(id)?.textContent);
    expect(said).toContain("This slug is kept for the installation.");
    expect(screen.getByLabelText("Name").hasAttribute("aria-invalid")).toBe(false);
    fireEvent.change(slug, { target: { value: "admins" } });
    expect(screen.getByLabelText("Slug").hasAttribute("aria-invalid")).toBe(false);
  });

  it("offers the link first, and becoming its Owner only behind a question that says what it costs", async () => {
    open("/operator/organizations/new", { "POST /v1/operator/organizations": created(true) });
    await screen.findByRole("heading", { level: 1, name: "Create an Organization" });
    fill("Acme");
    const show = await screen.findByRole("button", { name: "Show the link" });
    const yourself = screen.getByRole("button", { name: "Become its Owner yourself" });
    expect(show.className).toContain("primary");
    expect(yourself.className).not.toContain("primary");
    expect(show.compareDocumentPosition(yourself) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
    fireEvent.click(yourself);
    const question = screen.getByRole("group", { name: "Become its Owner yourself?" });
    expect(document.activeElement).toBe(question);
    expect(question.textContent).toContain("The invitation is used: the link stops working, for anyone you gave it to");
    expect(question.textContent).toContain("Nobody else can join it");
    fireEvent.click(within(question).getByRole("button", { name: "Keep it for someone else" }));
    expect(screen.queryByRole("group", { name: "Become its Owner yourself?" })).toBeNull();
    fireEvent.click(screen.getByRole("button", { name: "Show the link" }));
    expect(screen.queryByRole("button", { name: "Become its Owner yourself" })).toBeNull();
  });

  it("shows the link only on request, once, and copies it", async () => {
    const writeText = vi.fn(() => Promise.resolve());
    open("/operator/organizations/new", { "POST /v1/operator/organizations": created(true) });
    Object.defineProperty(navigator, "clipboard", { value: { writeText }, configurable: true });
    await screen.findByRole("heading", { level: 1, name: "Create an Organization" });
    fill("Acme");
    fireEvent.click(await screen.findByRole("button", { name: "Show the link" }));
    expect(screen.getByText(invitationLink.link)).toBeTruthy();
    fireEvent.click(screen.getByRole("button", { name: "Copy the link" }));
    expect(await screen.findByText("Copied. Clear it from the clipboard once it is sent.")).toBeTruthy();
    expect(writeText).toHaveBeenCalledWith(invitationLink.link);
  });

  it("says a copy that failed did not copy", async () => {
    open("/operator/organizations/new", { "POST /v1/operator/organizations": created(true) });
    Object.defineProperty(navigator, "clipboard", { value: undefined, configurable: true });
    await screen.findByRole("heading", { level: 1, name: "Create an Organization" });
    fill("Acme");
    fireEvent.click(await screen.findByRole("button", { name: "Show the link" }));
    fireEvent.click(screen.getByRole("button", { name: "Copy the link" }));
    expect(await screen.findByText("Not copied: select the link and copy it.")).toBeTruthy();
  });

  it("makes the operator its Owner with a second passkey, and opens its members", async () => {
    window.localStorage.clear();
    const sent = open("/operator/organizations/new", {
      "POST /v1/operator/organizations": created(true),
      ...accept,
      "GET /v1/access/member/me": [problem(401, "unauthenticated"), { status: 200, body: memberMe }],
      "GET /v1/organizations/acme/members?limit=50": list([]),
    });
    await screen.findByRole("heading", { level: 1, name: "Create an Organization" });
    fill("Acme");
    fireEvent.click(await screen.findByRole("button", { name: "Become its Owner yourself" }));
    expect(screen.getByRole("group", { name: "Become its Owner yourself?" }).textContent).not.toContain(
      "that session ends",
    );
    fireEvent.click(screen.getByRole("button", { name: "Use the invitation myself" }));
    await waitFor(() => expect(window.location.pathname).toBe("/o/acme/members"));
    expect(window.localStorage.getItem("launchway.last-organization")).toBe("acme");
    expect(sent.find((s) => s.route === "POST /v1/access/invitations/start")?.body).toEqual({
      invitation: invitationText,
    });
  });

  it("says an invitation that cannot be used cannot, and a session the browser did not keep", async () => {
    open("/operator/organizations/new", {
      "POST /v1/operator/organizations": created(true),
      "POST /v1/access/invitations/start": [
        problem(401, "unauthenticated"),
        accept["POST /v1/access/invitations/start"] as Reply,
      ],
      "POST /v1/access/invitations/finish": { status: 204 },
    });
    await screen.findByRole("heading", { level: 1, name: "Create an Organization" });
    fill("Acme");
    fireEvent.click(await screen.findByRole("button", { name: "Become its Owner yourself" }));
    fireEvent.click(screen.getByRole("button", { name: "Use the invitation myself" }));
    expect((await screen.findByRole("alert")).textContent).toContain("This invitation cannot be used");
    fireEvent.click(screen.getByRole("button", { name: "Use the invitation myself" }));
    expect(await screen.findByRole("heading", { name: "This browser did not keep the session" })).toBeTruthy();
  });
});

const detail = (state: string): Record<string, Reply> => ({
  [`GET /v1/operator/organizations/${orgId}`]: { status: 200, body: organization(state) },
});

describe("the page of an Organization", () => {
  it("shows its slug, state and times, and keeps its id a step away", async () => {
    open(`/operator/organizations/${orgId}`, detail("active"));
    expect(await screen.findByRole("heading", { level: 1, name: "acme" })).toBeTruthy();
    const summary = screen.getByRole("region", { name: "Summary" });
    expect(within(summary).getByText("Active", { selector: ".pill" })).toBeTruthy();
    expect(summary.querySelector("details")?.open).toBe(false);
    expect(summary.textContent).toContain(orgId);
  });

  it("says an address with no Organization's id names none, and asks the server nothing", async () => {
    const sent = open("/operator/organizations/not-an-id", {});
    expect(await screen.findByRole("heading", { name: "No Organization has this id" })).toBeTruthy();
    expect(sent.some((s) => s.route.startsWith("GET /v1/organizations"))).toBe(false);
  });

  it("says when the server has no Organization with the id", async () => {
    open(`/operator/organizations/${orgId}`, {
      [`GET /v1/operator/organizations/${orgId}`]: problem(404, "not_found"),
    });
    expect((await screen.findByRole("alert")).textContent).toContain("No Organization has this id");
  });

  it("suspends it for a reason, then resumes it", async () => {
    const sent = open(`/operator/organizations/${orgId}`, {
      ...detail("active"),
      [`POST /v1/operator/organizations/${orgId}/suspend`]: { status: 200, body: organization("suspended") },
      [`POST /v1/operator/organizations/${orgId}/resume`]: { status: 200, body: organization("active") },
    });
    await screen.findByRole("heading", { level: 1, name: "acme" });
    fireEvent.change(within(section("Suspend")).getByLabelText("Reason"), { target: { value: "abuse" } });
    fireEvent.click(screen.getByRole("button", { name: "Suspend the Organization" }));
    expect(await screen.findByText("The Organization is suspended.")).toBeTruthy();
    expect(within(screen.getByRole("region", { name: "Summary" })).getByText("Suspended")).toBeTruthy();
    expect((within(section("Resume")).getByLabelText("Reason") as HTMLSelectElement).value).toBe("resolved");
    fireEvent.click(screen.getByRole("button", { name: "Resume the Organization" }));
    expect(await screen.findByText("The Organization is active again.")).toBeTruthy();
    const steps = sent.filter((s) => /suspend|resume/.test(s.route));
    expect(steps.map((s) => [s.route, s.body, s.headers.get("X-Launchway-CSRF")])).toEqual([
      [`POST /v1/operator/organizations/${orgId}/suspend`, { reason: "abuse" }, "1"],
      [`POST /v1/operator/organizations/${orgId}/resume`, { reason: "resolved" }, "1"],
    ]);
  });

  it("says a state that changed meanwhile does not allow the step", async () => {
    open(`/operator/organizations/${orgId}`, {
      ...detail("active"),
      [`POST /v1/operator/organizations/${orgId}/suspend`]: problem(409, "conflict"),
    });
    await screen.findByRole("heading", { level: 1, name: "acme" });
    fireEvent.click(screen.getByRole("button", { name: "Suspend the Organization" }));
    expect((await screen.findByRole("alert")).textContent).toContain("Its state does not allow this now");
  });

  it("issues a new first Owner's invitation, and says when it has a member already", async () => {
    const route = `POST /v1/operator/organizations/${orgId}/invitation`;
    const sent = open(`/operator/organizations/${orgId}`, {
      ...detail("active"),
      [route]: [problem(409, "has_members"), { status: 201, body: invitationLink }],
    });
    await screen.findByRole("heading", { level: 1, name: "acme" });
    fireEvent.click(screen.getByRole("button", { name: "Issue a new invitation" }));
    expect((await within(section("First Owner's invitation")).findByRole("alert")).textContent).toContain(
      "It has a member already",
    );
    fireEvent.click(screen.getByRole("button", { name: "Issue a new invitation" }));
    expect(await screen.findByRole("button", { name: "Show the link" })).toBeTruthy();
    expect(sent.filter((s) => s.route === route).map((s) => s.body)).toEqual([{}, {}]);
  });

  it("shows its Owners' member ids only on request, each with the host's command", async () => {
    const route = `POST /v1/operator/organizations/${orgId}/owners`;
    open(`/operator/organizations/${orgId}`, {
      ...detail("active"),
      [route]: { status: 200, body: { owners: [memberMe.member] } },
    });
    await screen.findByRole("heading", { level: 1, name: "acme" });
    expect(document.body.textContent).not.toContain(memberMe.member);
    fireEvent.click(screen.getByRole("button", { name: "Show the Owners' member ids" }));
    expect(
      await screen.findByText(
        `server recovery-code -organization acme -member ${memberMe.member} -reason lost_passkeys`,
      ),
    ).toBeTruthy();
  });

  it("says when it has no Owner yet", async () => {
    open(`/operator/organizations/${orgId}`, {
      ...detail("active"),
      [`POST /v1/operator/organizations/${orgId}/owners`]: { status: 200, body: { owners: [] } },
    });
    await screen.findByRole("heading", { level: 1, name: "acme" });
    fireEvent.click(screen.getByRole("button", { name: "Show the Owners' member ids" }));
    expect(await screen.findByText(/It has no Owner yet/)).toBeTruthy();
  });

  it("asks for the slug again, sends what was typed, and lets the server decide", async () => {
    const begin = `POST /v1/operator/organizations/${orgId}/deletion`;
    const sent = open(`/operator/organizations/${orgId}`, {
      ...detail("active"),
      [begin]: [
        problem(400, "invalid_request"),
        { status: 202, body: { organization: organization("deleting"), done: false } },
      ],
      [`GET /v1/operator/organizations/${orgId}/deletion`]: [
        { status: 200, body: { organization: organization("deleting"), done: false } },
        { status: 200, body: { organization: organization("deleting"), done: true } },
      ],
    });
    await screen.findByRole("heading", { level: 1, name: "acme" });
    fireEvent.click(screen.getByRole("button", { name: "Begin deletion" }));
    expect(document.activeElement).toBe(screen.getByLabelText("Type acme to confirm"));
    const confirm = screen.getByRole("button", { name: "Delete the Organization" }) as HTMLButtonElement;
    expect(confirm.disabled).toBe(true);
    fireEvent.submit(confirm.closest("form") as HTMLFormElement);
    expect(sent.some((s) => s.route === begin)).toBe(false);
    fireEvent.change(screen.getByLabelText("Type acme to confirm"), { target: { value: " acm " } });
    expect(screen.getByText("This is not its slug.")).toBeTruthy();
    fireEvent.click(confirm);
    const refused = await screen.findByRole("alert");
    expect(refused.textContent).toContain("The slug did not match");
    await waitFor(() => expect(refused.closest(".focus-here")).toBe(document.activeElement));
    fireEvent.change(screen.getByLabelText("Type acme to confirm"), { target: { value: " acme " } });
    fireEvent.click(confirm);
    const notice = await screen.findByText("The deletion has begun. Nobody can sign in to it any more.");
    await waitFor(() => expect(notice.closest(".notice")).toBe(document.activeElement));
    expect(sent.filter((s) => s.route === begin).map((s) => s.body)).toEqual([{ slug: "acm" }, { slug: "acme" }]);
    expect(await screen.findByText(/^Under way/)).toBeTruthy();
    fireEvent.click(screen.getByRole("button", { name: "Check again" }));
    expect(await screen.findByText(/^Deleted: every part erased/)).toBeTruthy();
  });

  it("moves the focus to what an action showed: the new invitation, the Owners, a notice", async () => {
    open(`/operator/organizations/${orgId}`, {
      ...detail("active"),
      [`POST /v1/operator/organizations/${orgId}/invitation`]: { status: 201, body: invitationLink },
      [`POST /v1/operator/organizations/${orgId}/owners`]: { status: 200, body: { owners: [memberMe.member] } },
      [`POST /v1/operator/organizations/${orgId}/suspend`]: { status: 200, body: organization("suspended") },
    });
    await screen.findByRole("heading", { level: 1, name: "acme" });
    fireEvent.click(screen.getByRole("button", { name: "Issue a new invitation" }));
    await waitFor(() => expect(document.activeElement).toBe(screen.getByRole("group", { name: "The new invitation" })));
    fireEvent.click(screen.getByRole("button", { name: "Show the Owners' member ids" }));
    await waitFor(() =>
      expect(document.activeElement).toBe(screen.getByRole("group", { name: "The Owners' member ids" })),
    );
    fireEvent.click(screen.getByRole("button", { name: "Suspend the Organization" }));
    const notice = await screen.findByText("The Organization is suspended.");
    await waitFor(() => expect(notice.closest(".notice")).toBe(document.activeElement));
  });

  it("offers to read it again when it changed since the page read it", async () => {
    const read = `GET /v1/operator/organizations/${orgId}`;
    const sent = open(`/operator/organizations/${orgId}`, {
      [read]: [
        { status: 200, body: organization("active") },
        { status: 200, body: organization("suspended") },
      ],
      [`POST /v1/operator/organizations/${orgId}/suspend`]: problem(409, "conflict"),
    });
    await screen.findByRole("heading", { level: 1, name: "acme" });
    fireEvent.click(screen.getByRole("button", { name: "Suspend the Organization" }));
    const alert = await screen.findByRole("alert");
    await waitFor(() => expect(alert.closest(".focus-here")).toBe(document.activeElement));
    fireEvent.click(within(alert).getByRole("button", { name: "Read it again" }));
    expect(await screen.findByRole("button", { name: "Resume the Organization" })).toBeTruthy();
    expect(sent.filter((s) => s.route === read)).toHaveLength(2);
  });

  it("says a refused deletion was refused, and puts the question away on request", async () => {
    open(`/operator/organizations/${orgId}`, {
      ...detail("active"),
      [`POST /v1/operator/organizations/${orgId}/deletion`]: problem(409, "deletion_refused"),
    });
    await screen.findByRole("heading", { level: 1, name: "acme" });
    fireEvent.click(screen.getByRole("button", { name: "Begin deletion" }));
    fireEvent.change(screen.getByLabelText("Type acme to confirm"), { target: { value: "acme" } });
    fireEvent.click(screen.getByRole("button", { name: "Delete the Organization" }));
    expect((await screen.findByRole("alert")).textContent).toContain("The deletion was refused");
    fireEvent.click(screen.getByRole("button", { name: "Keep it" }));
    expect(screen.queryByLabelText("Type acme to confirm")).toBeNull();
    expect(document.activeElement).toBe(screen.getByRole("button", { name: "Begin deletion" }));
  });

  it("offers no step to an Organization being deleted, only how far it is, and checks again after a failure", async () => {
    open(`/operator/organizations/${orgId}`, {
      ...detail("deleting"),
      [`GET /v1/operator/organizations/${orgId}/deletion`]: [
        problem(503, "unavailable"),
        { status: 200, body: { organization: organization("deleted"), done: true } },
      ],
    });
    await screen.findByRole("heading", { level: 1, name: "acme" });
    expect((await screen.findByRole("alert")).textContent).toContain("req-unavailable");
    expect(screen.queryByRole("button", { name: "Begin deletion" })).toBeNull();
    fireEvent.click(screen.getByRole("button", { name: "Check again" }));
    expect(await screen.findByText(/^Deleted: every part erased/)).toBeTruthy();
    expect(screen.queryByRole("button", { name: "Check again" })).toBeNull();
  });
});
