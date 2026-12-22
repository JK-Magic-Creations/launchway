import { cleanup, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { describe, expect, it } from "vitest";
import { operatorSession } from "../../access/session.ts";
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
  it("leads with the passkeys and sessions as rows, and keeps the details and the way back in a step away", async () => {
    open(account);
    expect(await screen.findByRole("heading", { level: 1, name: "Your account" })).toBeTruthy();
    const keys = await within(await waitFor(() => section("Passkeys"))).findAllByRole("listitem");
    expect(keys).toHaveLength(2);
    expect(within(keys[0] as HTMLElement).getByRole("heading", { level: 3 }).textContent).toMatch(
      /^Passkey added .+ago$/,
    );
    expect(within(keys[0] as HTMLElement).getByText("Synced", { selector: ".pill" })).toBeTruthy();
    expect(
      within(keys[1] as HTMLElement).getByText(/^(This device only|Not synced yet)$/, { selector: ".pill" }),
    ).toBeTruthy();
    expect(within(section("Passkeys")).getByText("Not stated")).toBeTruthy();
    const rows = await within(section("Sessions")).findAllByRole("listitem");
    expect(within(rows[0] as HTMLElement).getByRole("heading", { name: "This browser" })).toBeTruthy();
    expect(within(rows[0] as HTMLElement).getByText("You are here")).toBeTruthy();
    expect(await screen.findByText("1, you")).toBeTruthy();
    const details = screen.getByText("Account details").closest("details");
    expect(details?.open).toBe(false);
    expect(details?.textContent).toContain(me.operator);
    const lost = screen.getByText("Lost every passkey?").closest("details");
    expect(lost?.open).toBe(false);
    expect(lost?.textContent).toContain(`server recovery-code -operator ${me.operator}`);
    expect(document.body.textContent).not.toMatch(/cell-1|ES256|EdDSA|ceremony|relying party/);
    const nav = screen.getByRole("navigation", { name: "Main" });
    expect(within(nav).getByRole("link", { name: "Settings" }).getAttribute("aria-current")).toBe("page");
  });

  it("urges a second passkey, and never offers to remove the only one", async () => {
    open({ ...account, "GET /v1/access/passkeys": passkeys(1) });
    const passkeysSection = await waitFor(() => section("Passkeys"));
    expect(await within(passkeysSection).findByRole("heading", { name: "Add a second passkey" })).toBeTruthy();
    expect(within(passkeysSection).getByText("Your only passkey")).toBeTruthy();
    expect(within(passkeysSection).queryByRole("button", { name: /^Remove/ })).toBeNull();
  });

  it("counts the operators, and shows an installation that could not be read", async () => {
    open({
      ...account,
      "GET /v1/access/installation": {
        status: 200,
        body: {
          cell: "cell-1",
          operators: 2,
          request: {
            client: "203.0.113.5",
            peer: "10.0.0.1",
            forwarded_for: ["203.0.113.5"],
            rule: "one proxy",
            proxies: 1,
          },
        },
      },
    });
    expect(await screen.findByText("2")).toBeTruthy();
    cleanup();
    open({ ...account, "GET /v1/access/installation": problem(503, "unavailable") });
    expect((await screen.findByRole("alert")).textContent).toContain("req-unavailable");
  });

  it("draws nothing for a browser that is not signed in", () => {
    operatorSession.signedOut();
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
    // The focus goes back to the button that asked, not to the top of the page.
    expect(document.activeElement).toBe(again);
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
    expect((await screen.findByRole("alert")).textContent).toContain("You always keep at least one passkey");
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
    expect(await screen.findByText("Added just now")).toBeTruthy();
    const added = screen.getByText("Added just now").closest("li");
    expect(added?.querySelectorAll(".pill")).toHaveLength(2);
  });

  it.each([
    [
      { ...addPasskey, "POST /v1/access/passkeys/finish": problem(409, "conflict") },
      "This passkey is registered already",
    ],
    [addPasskey, "This device or key already holds a passkey here", "InvalidStateError"],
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

  it("says a change refused from this address is refused, and stays signed in rather than going round through sign-in", async () => {
    open({ ...account, "DELETE /v1/access/sessions/s2": problem(401, "unauthenticated") });
    fireEvent.click(await screen.findByRole("button", { name: /^End the session started/ }));
    const alert = await screen.findByRole("alert");
    expect(alert.textContent).toContain("This change was refused from this address");
    expect(alert.textContent).toContain("still signed in");
    expect(window.location.pathname).toBe("/operator/account");
  });

  it("says a confirmation that did not count did not count, after one step-up and no second dialog", async () => {
    const sent = open({ ...account, ...stepUp, "DELETE /v1/access/sessions/s2": problem(401, "step_up_required") });
    fireEvent.click(await screen.findByRole("button", { name: /^End the session started/ }));
    const dialog = await screen.findByRole("dialog");
    fireEvent.click(within(dialog).getByRole("button", { name: /passkey/i }));
    const alert = await screen.findByRole("alert");
    expect(alert.textContent).toContain("Your confirmation did not count for this change");
    expect(screen.queryByRole("dialog")).toBeNull();
    expect(sent.filter((r) => r.route === "POST /v1/access/step-up/start")).toHaveLength(1);
  });

  it("reads the session and the list again once the operator confirmed it is them and the change is made", async () => {
    const sent = open({
      ...account,
      ...stepUp,
      "DELETE /v1/access/sessions/s2": [problem(401, "step_up_required"), { status: 204 }],
    });
    fireEvent.click(await screen.findByRole("button", { name: /^End the session started/ }));
    const dialog = await screen.findByRole("dialog");
    answerFrom("GET /v1/access/me", { status: 200, body: { ...me, authenticated_at: "2026-01-02T05:00:00Z" } });
    fireEvent.click(within(dialog).getByRole("button", { name: /passkey/i }));
    expect(await screen.findByText(/The session is ended/)).toBeTruthy();
    await waitFor(() => expect(sent.filter((r) => r.route === "GET /v1/access/me").length).toBeGreaterThan(1));
    await waitFor(() => expect(sent.filter((r) => r.route === "GET /v1/access/sessions")).toHaveLength(2));
    fireEvent.click(screen.getByText("Account details"));
    expect(screen.getByText("Account details").closest("details")?.textContent).toContain("2026");
  });

  it("shows why a session could not be ended", async () => {
    open({ ...account, "DELETE /v1/access/sessions/s2": problem(503, "unavailable") });
    fireEvent.click(await screen.findByRole("button", { name: /^End the session started/ }));
    expect((await screen.findByRole("alert")).textContent).toContain("The server cannot take requests now");
  });
});

describe("the operator's pages and the session", () => {
  it("close the step-up and go to sign in when another page of the installation signs out", async () => {
    open({ ...account, ...stepUp, "DELETE /v1/access/sessions/s2": problem(401, "step_up_required") });
    fireEvent.click(await screen.findByRole("button", { name: /^End the session started/ }));
    await screen.findByRole("dialog");
    answerFrom("GET /v1/access/me", problem(401, "unauthenticated"));
    const other = new BroadcastChannel("launchway.session");
    other.postMessage("changed");
    other.close();
    await waitFor(() => expect(window.location.pathname).toBe("/sign-in"));
    expect(screen.queryByRole("dialog")).toBeNull();
    expect(await screen.findByText(/Your session ended/)).toBeTruthy();
  });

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
    expect(screen.queryByRole("link", { name: "Settings" })).toBeNull();
    expect(sent.find((s) => s.route === "POST /v1/access/sign-out")?.headers.get("X-Launchway-CSRF")).toBe("1");
  });

  it("count a sign-out of a session that had ended as signed out, once the server says so", async () => {
    const sent = open({ ...account, "POST /v1/access/sign-out": problem(401, "unauthenticated") });
    fireEvent.click(await screen.findByRole("button", { name: "Sign out" }));
    answerFrom("GET /v1/access/me", problem(401, "unauthenticated"));
    await waitFor(() => expect(window.location.pathname).toBe("/sign-in"));
    expect(sent.filter((r) => r.route === "GET /v1/access/me").length).toBeGreaterThan(1);
  });

  it("stay signed in, and say the session is still live, when the server refuses the sign-out from this address", async () => {
    open({ ...account, "POST /v1/access/sign-out": problem(401, "unauthenticated") });
    fireEvent.click(await screen.findByRole("button", { name: "Sign out" }));
    const alert = await screen.findByRole("alert");
    expect(alert.textContent).toContain("refused from this address");
    expect(alert.textContent).toContain("still signed in");
    expect(window.location.pathname).toBe("/operator/account");
    expect(screen.getByText("Signed in as the operator")).toBeTruthy();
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
