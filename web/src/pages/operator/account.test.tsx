import { cleanup, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { describe, expect, it } from "vitest";
import { signedOut } from "../../access/session.ts";
import { answerFrom, fakeServer, problem, type Reply } from "../../api/testing.server.ts";
import { App } from "../../app/App.tsx";
import { fakeAuthenticator, refuse } from "../../webauthn/testing.passkeys.ts";
import { account, addPasskey, me, passkeys, sessions, stepUp } from "../testing.operator.ts";
import { Account } from "./Account.tsx";

function open(
  routes: Readonly<Record<string, Reply | readonly Reply[]>>,
  authenticator: Parameters<typeof fakeAuthenticator>[0] = {},
) {
  window.history.replaceState(null, "", "/operator/account");
  fakeAuthenticator(authenticator);
  const sent = fakeServer(routes);
  render(<App />);
  return sent;
}

function section(name: string): HTMLElement {
  const heading = screen.getByRole("heading", { level: 2, name });
  const s = heading.closest("section");
  if (s === null) {
    throw new Error(`no section ${name}`);
  }
  return s;
}

describe("the account page", () => {
  it("shows who is signed in, the installation, the passkeys, the sessions and the way back in", async () => {
    open(account);
    expect(await screen.findByRole("heading", { level: 1, name: "Your account" })).toBeTruthy();
    expect(await screen.findByText("1, you")).toBeTruthy();
    expect(screen.getByText("cell-1")).toBeTruthy();
    expect(screen.getAllByText(me.operator).length).toBeGreaterThan(0);
    expect(await within(section("Passkeys")).findAllByRole("listitem")).toHaveLength(2);
    expect(within(section("Passkeys")).getByText("Not stated")).toBeTruthy();
    expect(within(section("Passkeys")).getByText("EdDSA")).toBeTruthy();
    expect(await within(section("Sessions")).findByText("This browser")).toBeTruthy();
    expect(section("If you lose every passkey").textContent).toContain(`server recovery-code -operator ${me.operator}`);
    const nav = screen.getByRole("navigation", { name: "Main" });
    expect(within(nav).getByRole("list", { name: "Operator" })).toBeTruthy();
    expect(screen.getByRole("link", { name: "Your account" }).getAttribute("aria-current")).toBe("page");
  });

  it("urges a second passkey, and never offers to remove the only one", async () => {
    open({ ...account, "GET /v1/access/passkeys": passkeys(1) });
    const passkeysSection = await waitFor(() => section("Passkeys"));
    expect(await within(passkeysSection).findByRole("heading", { name: "Add a second passkey" })).toBeTruthy();
    expect(within(passkeysSection).getByText("Your only passkey cannot be removed. Add another first.")).toBeTruthy();
    expect(within(passkeysSection).queryByRole("button", { name: /^Remove/ })).toBeNull();
  });

  it("counts the operators, and shows an installation that could not be read", async () => {
    open({ ...account, "GET /v1/access/installation": { status: 200, body: { cell: "cell-1", operators: 2 } } });
    expect(await screen.findByText("2")).toBeTruthy();
    cleanup();
    open({ ...account, "GET /v1/access/installation": problem(503, "unavailable") });
    expect((await screen.findByRole("alert")).textContent).toContain("req-unavailable");
  });

  it("draws nothing for a browser that is not signed in", () => {
    signedOut();
    const { container } = render(<Account />);
    expect(container.textContent).toBe("");
  });

  it("says when no passkey is listed", async () => {
    open({ ...account, "GET /v1/access/passkeys": passkeys(0) });
    expect(await screen.findByRole("heading", { name: "No passkey is listed" })).toBeTruthy();
  });

  it("shows a read that failed, with its request id", async () => {
    open({ ...account, "GET /v1/access/sessions": problem(503, "unavailable") });
    expect((await screen.findByRole("alert")).textContent).toContain("req-unavailable");
  });

  it("removes a passkey after asking, with a step-up when the server needs one, and reads the list again", async () => {
    const sent = open({
      ...account,
      ...stepUp,
      "DELETE /v1/access/passkeys/p2": [problem(401, "step_up_required"), { status: 204 }],
    });
    const [, second] = await screen.findAllByRole("button", { name: /^Remove the passkey added/ });
    fireEvent.click(second as HTMLElement);
    answerFrom("GET /v1/access/passkeys", passkeys(1));
    const confirm = screen.getByRole("group", { name: /^Remove the passkey added/ });
    await waitFor(() => expect(document.activeElement?.textContent).toBe("Remove this passkey"));
    fireEvent.click(within(confirm).getByRole("button", { name: "Remove this passkey" }));
    const dialog = await screen.findByRole("dialog", { name: "Confirm it is you" });
    fireEvent.click(within(dialog).getByRole("button", { name: "Use your passkey" }));
    expect(await screen.findByText("The passkey is removed. It no longer signs in.")).toBeTruthy();
    expect(screen.queryByRole("dialog")).toBeNull();
    expect(sent.map((s) => s.route).filter((r) => r.startsWith("DELETE") || r.includes("step-up"))).toEqual([
      "DELETE /v1/access/passkeys/p2",
      "POST /v1/access/step-up/start",
      "POST /v1/access/step-up/finish",
      "DELETE /v1/access/passkeys/p2",
    ]);
    expect(sent.find((s) => s.route.startsWith("DELETE"))?.headers.get("X-Launchway-CSRF")).toBe("1");
    expect(await screen.findByRole("heading", { name: "Add a second passkey" })).toBeTruthy();
  });

  it("keeps the passkey when the operator changes their mind, or closes the step-up", async () => {
    const sent = open({ ...account, "DELETE /v1/access/passkeys/p1": problem(401, "step_up_required") });
    const [first] = await screen.findAllByRole("button", { name: /^Remove the passkey added/ });
    fireEvent.click(first as HTMLElement);
    fireEvent.click(screen.getByRole("button", { name: "Keep it" }));
    expect(screen.queryByRole("group", { name: /^Remove the passkey added/ })).toBeNull();
    const [again] = screen.getAllByRole("button", { name: /^Remove the passkey added/ });
    fireEvent.click(again as HTMLElement);
    fireEvent.click(screen.getByRole("button", { name: "Remove this passkey" }));
    const dialog = await screen.findByRole("dialog");
    fireEvent.click(within(dialog).getByRole("button", { name: "Cancel" }));
    expect((await screen.findByRole("alert")).textContent).toContain("Nothing was changed");
    expect(sent.filter((s) => s.route.startsWith("DELETE"))).toHaveLength(1);
  });

  it("shows the never-zero rule when the server refuses to remove the last passkey", async () => {
    open({ ...account, "DELETE /v1/access/passkeys/p1": problem(409, "conflict") });
    const [first] = await screen.findAllByRole("button", { name: /^Remove the passkey added/ });
    fireEvent.click(first as HTMLElement);
    fireEvent.click(screen.getByRole("button", { name: "Remove this passkey" }));
    expect((await screen.findByRole("alert")).textContent).toContain("An operator always keeps at least one passkey");
  });

  it("shows a step-up whose passkey failed, and lets it be tried again", async () => {
    open(
      { ...account, ...stepUp, "DELETE /v1/access/passkeys/p1": problem(401, "step_up_required") },
      { get: refuse("NotAllowedError") },
    );
    const [first] = await screen.findAllByRole("button", { name: /^Remove the passkey added/ });
    fireEvent.click(first as HTMLElement);
    fireEvent.click(screen.getByRole("button", { name: "Remove this passkey" }));
    const dialog = await screen.findByRole("dialog");
    fireEvent.click(within(dialog).getByRole("button", { name: "Use your passkey" }));
    expect((await within(dialog).findByRole("alert")).textContent).toContain("closed or refused");
    expect(within(dialog).getByRole("button", { name: "Use your passkey" })).toBeTruthy();
  });

  it("adds a passkey, marks it as added in this browser, and says so", async () => {
    const withThird = {
      status: 200,
      body: {
        passkeys: [
          ...((passkeys(2).body as { passkeys: unknown[] }).passkeys ?? []),
          {
            id: "p3",
            algorithm: -7,
            aaguid: "00000000-0000-0000-0000-000000000000",
            backup_eligible: false,
            backed_up: false,
            created_at: "2026-01-02T04:00:00Z",
          },
        ],
      },
    };
    open({ ...account, ...addPasskey });
    fireEvent.click(await screen.findByRole("button", { name: "Add a passkey" }));
    answerFrom("GET /v1/access/passkeys", withThird);
    expect(await screen.findByText("The passkey is added. You can sign in with it now.")).toBeTruthy();
    expect(await screen.findByText("Added just now, in this browser")).toBeTruthy();
    expect(screen.getByText("No, it stays on one device")).toBeTruthy();
  });

  it.each([
    [
      { ...addPasskey, "POST /v1/access/passkeys/finish": problem(409, "conflict") },
      "This passkey is registered already",
    ],
    [addPasskey, "This authenticator already holds a passkey here", "InvalidStateError"],
  ])("says why a passkey was not added (%#)", async (routes, words, thrown?: string) => {
    open({ ...account, ...routes }, thrown === undefined ? {} : { create: refuse(thrown) });
    fireEvent.click(await screen.findByRole("button", { name: "Add a passkey" }));
    expect((await screen.findByRole("alert")).textContent).toContain(words);
  });

  it("ends another session, and reads the list again", async () => {
    const sent = open({
      ...account,
      "DELETE /v1/access/sessions/s2": { status: 204 },
    });
    fireEvent.click(await screen.findByRole("button", { name: /^End the session started/ }));
    answerFrom("GET /v1/access/sessions", sessions(0));
    expect(await screen.findByText(/The session is ended/)).toBeTruthy();
    expect(await screen.findByText("No other browser or device is signed in.")).toBeTruthy();
    expect(sent.find((s) => s.route === "DELETE /v1/access/sessions/s2")?.headers.get("X-Launchway-CSRF")).toBe("1");
  });

  it("ends every other session, counting one that had ended already as ended", async () => {
    const sent = open({
      ...account,
      "GET /v1/access/sessions": sessions(2),
      "DELETE /v1/access/sessions/s2": { status: 204 },
      "DELETE /v1/access/sessions/s3": problem(404, "not_found"),
    });
    fireEvent.click(await screen.findByRole("button", { name: "End all other sessions" }));
    answerFrom("GET /v1/access/sessions", sessions(0));
    expect(await screen.findByText("2 other sessions are ended. Only this browser is signed in.")).toBeTruthy();
    expect(sent.filter((s) => s.route.startsWith("DELETE")).map((s) => s.route)).toEqual([
      "DELETE /v1/access/sessions/s2",
      "DELETE /v1/access/sessions/s3",
    ]);
  });

  it("says when one other session was ended", async () => {
    open({
      ...account,
      "DELETE /v1/access/sessions/s2": { status: 204 },
    });
    fireEvent.click(await screen.findByRole("button", { name: "End all other sessions" }));
    answerFrom("GET /v1/access/sessions", sessions(0));
    expect(await screen.findByText("1 other session is ended. Only this browser is signed in.")).toBeTruthy();
  });

  it("shows why a session could not be ended", async () => {
    open({ ...account, "DELETE /v1/access/sessions/s2": problem(503, "unavailable") });
    fireEvent.click(await screen.findByRole("button", { name: /^End the session started/ }));
    expect((await screen.findByRole("alert")).textContent).toContain("The server cannot take requests now");
  });
});

describe("the operator's pages and the session", () => {
  it("send a signed-out browser to sign in, with the way back, replacing the address in the history", async () => {
    const before = window.history.length;
    open({ "GET /v1/access/me": problem(401, "unauthenticated") });
    await waitFor(() => expect(window.location.pathname).toBe("/sign-in"));
    expect(new URLSearchParams(window.location.search).get("next")).toBe("/operator/account");
    expect(window.history.length).toBe(before);
    expect(await screen.findByRole("heading", { level: 1, name: "Sign in" })).toBeTruthy();
    expect(screen.queryByText(/Your session ended/)).toBeNull();
  });

  it("send the browser to sign in when a call finds the session ended, and say why", async () => {
    open({ ...account, "GET /v1/access/passkeys": problem(401, "unauthenticated") });
    await waitFor(() => expect(window.location.pathname).toBe("/sign-in"));
    expect(new URLSearchParams(window.location.search).get("next")).toBe("/operator/account");
    expect(await screen.findByText(/Your session ended, so you were signed out/)).toBeTruthy();
  });

  it("show a session that could not be read, and read it again on request", async () => {
    open({ "GET /v1/access/me": [problem(503, "unavailable"), { status: 200, body: me }], ...rest() });
    expect((await screen.findByRole("alert")).textContent).toContain("Your session could not be checked");
    fireEvent.click(screen.getByRole("button", { name: "Try again" }));
    expect(await screen.findByText("1, you")).toBeTruthy();
  });

  it("show that the session is being read", () => {
    window.history.replaceState(null, "", "/operator/account");
    fakeServer({});
    render(<App />);
    expect(screen.getByRole("status").textContent).toBe("Reading your session…");
  });

  it("sign out, and say so on the sign-in page", async () => {
    const sent = open({ ...account, "POST /v1/access/sign-out": { status: 204 } });
    fireEvent.click(await screen.findByRole("button", { name: "Sign out" }));
    await waitFor(() => expect(window.location.pathname).toBe("/sign-in"));
    expect(await screen.findByText("You signed out.")).toBeTruthy();
    expect(screen.queryByRole("list", { name: "Operator" })).toBeNull();
    expect(sent.find((s) => s.route === "POST /v1/access/sign-out")?.headers.get("X-Launchway-CSRF")).toBe("1");
  });

  it("count a sign-out of a session that had ended as signed out", async () => {
    open({ ...account, "POST /v1/access/sign-out": problem(401, "unauthenticated") });
    fireEvent.click(await screen.findByRole("button", { name: "Sign out" }));
    await waitFor(() => expect(window.location.pathname).toBe("/sign-in"));
  });

  it("stay signed in, and say so, when the sign-out failed", async () => {
    open({ ...account, "POST /v1/access/sign-out": problem(503, "unavailable") });
    fireEvent.click(await screen.findByRole("button", { name: "Sign out" }));
    const alert = await screen.findByText(/Not signed out: The server cannot take requests now/);
    expect(alert.textContent).toContain("req-unavailable");
    expect(window.location.pathname).toBe("/operator/account");
  });
});

function rest(): Readonly<Record<string, Reply>> {
  return Object.fromEntries(Object.entries(account).filter(([route]) => route !== "GET /v1/access/me"));
}
