import { act, cleanup, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";
import { memberSession } from "../../access/memberSession.ts";
import { fakeServer, problem, type Reply } from "../../api/testing.server.ts";
import { App } from "../../app/App.tsx";
import { memberMe, otherMe } from "../testing.member.ts";
import { me } from "../testing.operator.ts";
import { readReference } from "./reference.ts";
import { served } from "./testing.contract.ts";

type Routes = Readonly<Record<string, Reply | readonly Reply[]>>;

const contract: Routes = { "GET /v1/openapi.json": { status: 200, body: served() } };
const signedOut: Routes = {
  "GET /v1/access/me": problem(401, "unauthenticated"),
  "GET /v1/access/member/me": problem(401, "unauthenticated"),
};
const asOperator: Routes = { ...signedOut, "GET /v1/access/me": { status: 200, body: me } };
const asPerson: Routes = { ...signedOut, "GET /v1/access/member/me": { status: 200, body: memberMe } };

function open(path: string, routes: Routes) {
  cleanup();
  window.history.replaceState(null, "", path);
  const sent = fakeServer({ ...contract, ...routes });
  render(<App />);
  return sent;
}

async function heading(name: string | RegExp) {
  return screen.findByRole("heading", { level: 1, name });
}

function back(): void {
  act(() => {
    window.history.back();
  });
}

describe("the API explorer, its list", () => {
  it("lists every operation of the served contract, by part, each linked to its own address", async () => {
    open("/api-explorer", asPerson);
    await heading("API explorer");
    const all = readReference(served()).operations;
    const operations = () =>
      screen
        .getAllByRole("link", { name: /./ })
        .filter((a) => (a.getAttribute("href") ?? "").startsWith("/api-explorer/"));
    await waitFor(() => expect(operations()).toHaveLength(all.length));
    const toOperations = operations();
    expect(toOperations.map((a) => a.getAttribute("href"))).toContain("/api-explorer/createOrganization");
    for (const part of ["Platform", "Access", "Organizations", "Audit"]) {
      expect(screen.getByRole("heading", { level: 2, name: part })).toBeTruthy();
    }
    expect(screen.getByText(`${all.length} of ${all.length} operations`)).toBeTruthy();
  });

  it("finds operations by their words, keeps the search in the address, and says when none matches", async () => {
    open("/api-explorer", asPerson);
    await heading("API explorer");
    fireEvent.change(await screen.findByLabelText("Find an operation"), { target: { value: "create organization" } });
    expect(window.location.search).toBe("?q=create+organization");
    expect(screen.getByRole("link", { name: "Create an Organization" })).toBeTruthy();
    expect(screen.queryByRole("link", { name: "Tell whether the server is running" })).toBeNull();
    // Every word is looked for in the operation's id, summary, method, address, part and permission, so a Git operation (its id has "create",
    // its address "organization") is found as well: the count is that of the operations holding both words.
    const found = readReference(served()).operations.filter((op) => {
      const text =
        `${op.id} ${op.summary} ${op.method} ${op.path} ${op.part} ${op.permission?.name ?? ""}`.toLowerCase();
      return text.includes("create") && text.includes("organization");
    });
    expect(found.map((op) => op.id)).toContain("createOrganization");
    expect(screen.getByText(new RegExp(`^${found.length} of \\d+ operations$`))).toBeTruthy();
    fireEvent.change(screen.getByLabelText("Find an operation"), { target: { value: "no such thing at all" } });
    expect(screen.getByRole("heading", { level: 2, name: "No operation matches" })).toBeTruthy();
    fireEvent.change(screen.getByLabelText("Find an operation"), { target: { value: "" } });
    expect(window.location.search).toBe("");
  });

  it("marks what each operation needs: a read or a change, whose session, a passkey check, reference only", async () => {
    open("/api-explorer", asPerson);
    await heading("API explorer");
    const row = (name: string) => {
      const item = screen.getByRole("link", { name }).closest("li");
      if (item === null) {
        throw new Error(`no row for ${name}`);
      }
      return within(item);
    };
    expect(row("Create an Organization").getByText("Changes")).toBeTruthy();
    expect(row("Create an Organization").getByText("Operator")).toBeTruthy();
    expect(row("Create an Organization").getByText("Passkey check")).toBeTruthy();
    expect(row("List the members of an Organization").getByText("Member")).toBeTruthy();
    expect(row("List the members of an Organization").getByText("Reads")).toBeTruthy();
    expect(row("Tell whether the server is running").getByText("No sign-in")).toBeTruthy();
    expect(row("Open a stream that says hello and counts").getByText("Reference only")).toBeTruthy();
  });

  it("shows the server's refusal of the contract with its request id", async () => {
    open("/api-explorer", { ...asPerson, "GET /v1/openapi.json": problem(503, "unavailable") });
    expect(await screen.findByRole("alert")).toBeTruthy();
    expect(screen.getByText("req-unavailable")).toBeTruthy();
  });
});

describe("the API explorer, an operation", () => {
  it("opens from its link with everything it takes, answers and needs, and Back returns to the search", async () => {
    open("/api-explorer?q=organization", asPerson);
    fireEvent.click(await screen.findByRole("link", { name: "Create an Organization" }));
    await heading("Create an Organization");
    expect(window.location.pathname).toBe("/api-explorer/createOrganization");
    expect(screen.getByText("POST /v1/operator/organizations")).toBeTruthy();
    expect(screen.getByText("createOrganization")).toBeTruthy();
    expect(screen.getByText("organization.manage")).toBeTruthy();
    expect(screen.getByText(/passkey check within the last 5 minutes/i)).toBeTruthy();
    expect(screen.getByRole("heading", { level: 2, name: "Request body" })).toBeTruthy();
    expect(screen.getByText("NewOrganization")).toBeTruthy();
    expect(screen.getByRole("heading", { level: 3, name: /^201/ })).toBeTruthy();
    expect(screen.getByRole("heading", { level: 3, name: /^403/ })).toBeTruthy();
    expect(screen.getAllByText(/Example: example/).length).toBeGreaterThan(0);
    back();
    await heading("API explorer");
    expect(window.location.search).toBe("?q=organization");
    expect((screen.getByLabelText("Find an operation") as HTMLInputElement).value).toBe("organization");
  });

  it("opens from its own address, as after a reload", async () => {
    open("/api-explorer/listOrganizations", asPerson);
    await heading("List the Organizations");
    expect(screen.getByRole("heading", { level: 2, name: "Parameters" })).toBeTruthy();
    const params = screen.getByRole("table", { name: "Parameters of listOrganizations" });
    expect(within(params).getByText("state")).toBeTruthy();
    expect(within(params).getByText(/one of active, suspended, deleting, deleted/)).toBeTruthy();
    expect(screen.getAllByText(/Example: default/).length).toBeGreaterThan(0);
    expect(screen.getByText(/An installation with no Organization yet/)).toBeTruthy();
  });

  it("says when the served contract has no such operation", async () => {
    open("/api-explorer/noSuchOperation", asPerson);
    await heading("No such operation");
    expect(screen.getByText(/has no operation noSuchOperation/)).toBeTruthy();
    expect(screen.getByRole("link", { name: "All operations" }).getAttribute("href")).toBe("/api-explorer");
  });

  it("shows a stream and a passkey ceremony as reference only, with why", async () => {
    open("/api-explorer/watch", asPerson);
    await heading("Open a stream that says hello and counts");
    expect(screen.getByText(/It is a stream/)).toBeTruthy();
    expect(screen.queryByRole("button", { name: "Send the request" })).toBeNull();
    open("/api-explorer/signOutOperator", asOperator);
    await screen.findByText(/step of a passkey ceremony, or it starts or ends this browser's session/);
  });
});

describe("the API explorer, try it", () => {
  it("without the session an operation needs, still shows the form and the command, and asks to sign in to send", async () => {
    open("/api-explorer/listOrganizations", asPerson);
    await heading("List the Organizations");
    const signIn = await screen.findByRole("link", { name: "Sign in as the operator" });
    expect(signIn.getAttribute("href")).toBe("/sign-in?next=%2Fapi-explorer%2FlistOrganizations");
    expect(screen.queryByRole("button", { name: "Send the request" })).toBeNull();
    fireEvent.change(screen.getByLabelText("limit"), { target: { value: "5" } });
    expect(screen.getByText(/\/v1\/operator\/organizations\?limit=5/)).toBeTruthy();
    open("/api-explorer/listMembers", asOperator);
    const person = await screen.findByRole("link", { name: "Sign in as a member of an Organization" });
    expect(person.getAttribute("href")).toBe("/organization/sign-in?next=%2Fapi-explorer%2FlistMembers");
  });

  it("sends a read and shows the status, the request id, the headers, the body and the command, with no credential", async () => {
    const sent = open("/api-explorer/getHealth", {
      ...asPerson,
      "GET /v1/health": { status: 200, body: { status: "ok" } },
    });
    await heading("Tell whether the server is running");
    expect(await screen.findByText("No sign-in is needed.")).toBeTruthy();
    fireEvent.click(screen.getByRole("button", { name: "Send the request" }));
    const answer = await screen.findByRole("group", { name: "The answer" });
    // The answer takes the focus in an effect after it is drawn: wait for the focus, not for the drawing.
    await waitFor(() => expect(document.activeElement).toBe(answer));
    expect(within(answer).getByText(/^200/)).toBeTruthy();
    expect(within(answer).getAllByText("req-ok")[0]?.closest("dd")?.previousElementSibling?.textContent).toBe(
      "Request id",
    );
    expect(within(answer).getByText("x-request-id")).toBeTruthy();
    expect(within(answer).getByText(/"status": "ok"/)).toBeTruthy();
    expect(sent.filter((s) => s.route === "GET /v1/health")).toHaveLength(1);
    const command = screen.getByText(/^curl -X GET/).textContent ?? "";
    expect(command).toContain(`'${window.location.origin}/v1/health'`);
    expect(command).not.toMatch(/cookie|-b |__Host/i);
  });

  it("asks before a change, naming the operation; closing sends nothing; confirming sends it with the page's header", async () => {
    const sent = open("/api-explorer/createOrganization", {
      ...asOperator,
      "POST /v1/operator/organizations": { status: 201, body: { id: "x" } },
    });
    await heading("Create an Organization");
    expect(await screen.findByText("Sent with your operator session.")).toBeTruthy();
    expect((screen.getByLabelText("slug (required)") as HTMLInputElement).value).toBe("acme");
    fireEvent.click(screen.getByRole("button", { name: "Send the request" }));
    const dialog = screen.getByRole("dialog", { name: "Send createOrganization?" });
    expect(within(dialog).getByText("POST")).toBeTruthy();
    expect(within(dialog).getByText(`${window.location.origin}/v1/operator/organizations`)).toBeTruthy();
    expect(within(dialog).getByText(/asks for your passkey/)).toBeTruthy();
    fireEvent.click(within(dialog).getByRole("button", { name: "Cancel" }));
    expect(screen.queryByRole("dialog")).toBeNull();
    expect(sent.some((s) => s.route.startsWith("POST"))).toBe(false);
    fireEvent.click(screen.getByRole("button", { name: "Send the request" }));
    fireEvent.click(screen.getByRole("button", { name: "Send createOrganization" }));
    const answer = await screen.findByRole("group", { name: "The answer" });
    expect(within(answer).getByText(/^201/)).toBeTruthy();
    const post = sent.find((s) => s.route === "POST /v1/operator/organizations");
    expect(post?.headers.get("X-Launchway-CSRF")).toBe("1");
    expect(post?.body).toMatchObject({ slug: "acme" });
  });

  it("shows in the question exactly what will be sent, marks what is still the example's, and starts on Cancel", async () => {
    const sent = open("/api-explorer/createOrganization", asOperator);
    await screen.findByText("Sent with your operator session.");
    fireEvent.change(screen.getByLabelText("name (required)"), { target: { value: "Mine" } });
    const form = screen.getByRole("button", { name: "Send the request" }).closest("form");
    if (form === null) {
      throw new Error("no form");
    }
    // Enter in a field submits the form: for a change it asks, and sends nothing.
    fireEvent.submit(form);
    const dialog = screen.getByRole("dialog", { name: "Send createOrganization?" });
    await waitFor(() => expect(document.activeElement).toBe(within(dialog).getByRole("button", { name: "Cancel" })));
    expect(sent.some((s) => s.route.startsWith("POST"))).toBe(false);
    expect(within(dialog).getByText("POST").textContent).toBe("POST");
    expect(within(dialog).getByText(`${window.location.origin}/v1/operator/organizations`)).toBeTruthy();
    const body = within(dialog).getByLabelText("The body it sends") as HTMLTextAreaElement;
    expect(body.readOnly).toBe(true);
    expect(JSON.parse(body.value)).toEqual({ name: "Mine", key: "7f3c2a90-create-acme", slug: "acme" });
    expect(within(dialog).getByText("X-Launchway-CSRF: 1")).toBeTruthy();
    expect(within(dialog).getByText(/Still the contract's example: key, slug\./)).toBeTruthy();
  });

  it("shows the whole address in the question, the query and the values of its parts as they are sent", async () => {
    const globex = {
      ...asPerson,
      "GET /v1/access/member/me": {
        status: 200,
        body: { ...memberMe, organization: { ...memberMe.organization, slug: "globex" } },
      },
    };
    fakeServer({ ...contract, ...globex });
    await memberSession.read();
    open("/api-explorer/changeMemberRole", globex);
    await screen.findByText(/Sent with your session in the Organization/);
    await waitFor(() =>
      expect((screen.getByLabelText("organization (required)") as HTMLInputElement).value).toBe("globex"),
    );
    fireEvent.change(screen.getByLabelText("member (required)"), { target: { value: "a/b" } });
    fireEvent.click(screen.getByRole("button", { name: "Send the request" }));
    const dialog = screen.getByRole("dialog", { name: "Send changeMemberRole?" });
    expect(
      within(dialog).getByText(`${window.location.origin}/v1/organizations/globex/members/a%2Fb/role`),
    ).toBeTruthy();
    expect(within(dialog).getByText(/Still the contract's example/).textContent).not.toMatch(/organization|member/);
  });

  it("withdraws the question when the session becomes another Organization's, rather than aim it there", async () => {
    await act(async () => {
      fakeServer({ ...contract, ...asPerson });
      await memberSession.read();
    });
    open("/api-explorer/changeMemberRole", asPerson);
    await screen.findByText(/Sent with your session in the Organization/);
    fireEvent.change(screen.getByLabelText("member (required)"), { target: { value: "m1" } });
    fireEvent.click(screen.getByRole("button", { name: "Send the request" }));
    expect(screen.getByRole("dialog", { name: "Send changeMemberRole?" })).toBeTruthy();
    const sent = fakeServer({ ...contract, ...asPerson, "GET /v1/access/member/me": { status: 200, body: otherMe } });
    await act(async () => {
      await memberSession.recheck();
    });
    expect(screen.queryByRole("dialog")).toBeNull();
    expect((screen.getByLabelText("organization (required)") as HTMLInputElement).value).toBe("globex");
    expect(sent.filter((s) => !s.route.startsWith("GET "))).toEqual([]);
  });

  it("does not send a removal, and names the page that does", async () => {
    open("/api-explorer/removeOperatorPasskey", asOperator);
    await heading(/passkey/i);
    expect(await screen.findByText(/removes something for good/)).toBeTruthy();
    expect(screen.queryByRole("button", { name: "Send the request" })).toBeNull();
    expect(screen.getByRole("link", { name: "Go to the page that sends it" }).getAttribute("href")).toBe(
      "/operator/account",
    );
    open("/api-explorer/beginOrganizationDeletion", asOperator);
    expect(await screen.findByText(/acts on typed again/)).toBeTruthy();
    expect(screen.getByRole("link", { name: "Go to the page that sends it" }).getAttribute("href")).toBe(
      "/operator/organizations",
    );
  });

  it("puts a refusal's violations on the fields they name, and lists the rest", async () => {
    open("/api-explorer/createOrganization", {
      ...asOperator,
      "POST /v1/operator/organizations": {
        status: 422,
        body: {
          type: "t",
          title: "t",
          status: 422,
          code: "unprocessable",
          request_id: "req-422",
          violations: [
            { pointer: "/slug", message: "is kept for the installation" },
            { pointer: "/elsewhere", message: "is not known" },
          ],
        },
      },
    });
    await screen.findByText("Sent with your operator session.");
    fireEvent.click(screen.getByRole("button", { name: "Send the request" }));
    fireEvent.click(screen.getByRole("button", { name: "Send createOrganization" }));
    await screen.findByRole("group", { name: "The answer" });
    const slug = screen.getByLabelText("slug (required)");
    expect(slug.getAttribute("aria-invalid")).toBe("true");
    expect(screen.getAllByText("is kept for the installation").length).toBeGreaterThan(0);
    expect(screen.getAllByText("req-422").length).toBeGreaterThan(0);
    expect(screen.getAllByText(/is not known/).length).toBeGreaterThan(0);
  });

  it("says which permission a refusal of 403 needed", async () => {
    open("/api-explorer/listOrganizations", {
      ...asOperator,
      "GET /v1/operator/organizations": problem(403, "forbidden"),
    });
    await screen.findByText("Sent with your operator session.");
    fireEvent.click(screen.getByRole("button", { name: "Send the request" }));
    const alert = await screen.findByRole("alert");
    expect(alert.textContent).toContain("You may not do this");
    expect(alert.textContent).toContain("It needs the permission organization.read");
  });

  it("says the server did not answer, with no status to show", async () => {
    open("/api-explorer/getReadiness", asPerson);
    await screen.findByText("No sign-in is needed.");
    fireEvent.click(screen.getByRole("button", { name: "Send the request" }));
    const alert = await screen.findByRole("alert");
    expect(alert.textContent).toContain("The server did not answer");
    expect(screen.queryByText(/^Status$/)).toBeNull();
  });

  it("shows the start of a large answer and offers the whole of it to download", async () => {
    const made = vi.spyOn(URL, "createObjectURL").mockReturnValue("blob:answer");
    const revoked = vi.spyOn(URL, "revokeObjectURL").mockReturnValue(undefined);
    open("/api-explorer/getContract", asPerson);
    await screen.findByText("No sign-in is needed.");
    fireEvent.click(screen.getByRole("button", { name: "Send the request" }));
    const answer = await screen.findByRole("group", { name: "The answer" });
    expect(within(answer).getByText(/^Showing the first 65536 of \d+ characters\./)).toBeTruthy();
    const shown = answer.querySelector("pre")?.textContent ?? "";
    expect(shown.length).toBeGreaterThan(60_000);
    expect(shown.length).toBeLessThanOrEqual(65_536);
    const download = await within(answer).findByRole("link", { name: "Download the whole answer" });
    expect(download.getAttribute("href")).toBe("blob:answer");
    expect(download.getAttribute("download")).toBe("getContract-answer.json");
    expect(made).toHaveBeenCalledTimes(1);
    open("/api-explorer", asPerson);
    await waitFor(() => expect(revoked).toHaveBeenCalledWith("blob:answer"));
  });

  it("refuses a form that cannot be sent before sending it", async () => {
    const sent = open("/api-explorer/echo", asPerson);
    await screen.findByText(/Sent with your session in the Organization/);
    const organization = screen.getByLabelText("organization (required)") as HTMLInputElement;
    await waitFor(() => expect(organization.value).toBe("acme"));
    fireEvent.change(organization, { target: { value: "" } });
    fireEvent.click(screen.getByRole("button", { name: "Send the request" }));
    expect(screen.getByText("Fill this in: it is part of the address.")).toBeTruthy();
    expect(screen.queryByRole("dialog")).toBeNull();
    expect(sent.some((s) => s.route.includes("/echo"))).toBe(false);
  });

  it("fills the Organization of the address from the one this browser is signed in to, and warns of a role without the permission", async () => {
    fakeServer({ ...contract, ...asPerson });
    await memberSession.read();
    open("/api-explorer/changeMemberRole", {
      ...signedOut,
      "GET /v1/access/member/me": { status: 200, body: { ...memberMe, role: "viewer" } },
    });
    await screen.findByText(/Sent with your session in the Organization/);
    expect(screen.getByText(/Your role, viewer, does not hold member.manage/)).toBeTruthy();
    await waitFor(() =>
      expect((screen.getByLabelText("organization (required)") as HTMLInputElement).value).toBe("acme"),
    );
  });

  it("fills the body from the example chosen", async () => {
    open("/api-explorer/suspendOrganization", asOperator);
    await screen.findByText("Sent with your operator session.");
    const reason = screen.getByLabelText("reason (required)") as HTMLSelectElement;
    expect(reason.value).not.toBe("");
    fireEvent.change(reason, { target: { value: "legal" } });
    expect(reason.value).toBe("legal");
    expect((screen.getByLabelText("Example") as HTMLSelectElement).value).toBe("example");
    fireEvent.click(screen.getByRole("button", { name: "Fill in the example" }));
    expect(reason.value).not.toBe("legal");
  });

  it("copies the command, and says so when the browser does not let it", async () => {
    const write = vi.fn().mockResolvedValueOnce(undefined).mockRejectedValueOnce(new Error("no"));
    vi.stubGlobal("navigator", { ...navigator, clipboard: { writeText: write } });
    open("/api-explorer/getHealth", asPerson);
    await screen.findByText("No sign-in is needed.");
    fireEvent.click(screen.getByRole("button", { name: "Copy the command" }));
    expect(await screen.findByText("Copied.")).toBeTruthy();
    expect(write).toHaveBeenCalledWith(expect.stringMatching(/^curl -X GET/));
    fireEvent.click(screen.getByRole("button", { name: "Copy the command" }));
    expect(await screen.findByText(/did not let the page copy it/)).toBeTruthy();
  });

  it("sends when who is signed in could not be read, and lets the server judge", async () => {
    open("/api-explorer/listOrganizations", {
      ...asPerson,
      "GET /v1/access/me": problem(503, "unavailable"),
      "GET /v1/operator/organizations": { status: 200, body: { items: [] } },
    });
    expect(await screen.findByText(/could not be read/)).toBeTruthy();
    fireEvent.click(screen.getByRole("button", { name: "Send the request" }));
    expect(await screen.findByRole("group", { name: "The answer" })).toBeTruthy();
  });
});
