import { act, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { describe, expect, it } from "vitest";
import { operatorSession, readSession } from "../access/session.ts";
import { fakeServer, problem } from "../api/testing.server.ts";
import { fakeAuthenticator, refuse } from "../webauthn/testing.passkeys.ts";
import { Setup } from "./Setup.tsx";
import { SignIn } from "./SignIn.tsx";
import { creation, me, requestOptions } from "./testing.operator.ts";

const { ended: sessionEnded, signedOut } = operatorSession;

const signInOk = {
  "POST /v1/access/sign-in/start": { status: 200, body: requestOptions },
  "POST /v1/access/sign-in/finish": { status: 204 },
  "GET /v1/access/me": { status: 200, body: me },
};

const setupOk = {
  "POST /v1/access/setup/start": { status: 200, body: creation },
  "POST /v1/access/setup/finish": { status: 204 },
  "GET /v1/access/me": { status: 200, body: me },
};

/** signedOutPage starts a test in a browser that was never signed in. */
async function signedOutPage(): Promise<void> {
  signedOut();
  fakeServer({ "GET /v1/access/me": problem(401, "unauthenticated") });
  await readSession();
}

function pressSignIn(): void {
  fireEvent.click(screen.getByRole("button", { name: "Sign in with a passkey" }));
}

describe("SignIn", () => {
  it("signs in with a passkey and goes back to the page that sent the browser here", async () => {
    await signedOutPage();
    window.history.replaceState(null, "", "/sign-in?next=%2Finstallation%3Fx%3D1");
    fakeAuthenticator();
    const sent = fakeServer(signInOk);
    render(<SignIn />);
    pressSignIn();
    await waitFor(() => expect(window.location.pathname).toBe("/installation"));
    expect(window.location.search).toBe("?x=1");
    expect(sent.map((s) => s.route)).toEqual([
      "POST /v1/access/sign-in/start",
      "POST /v1/access/sign-in/finish",
      "GET /v1/access/me",
    ]);
  });

  it.each([
    ["another site", "https://example.org/"],
    ["a host without a scheme", "//example.org"],
    ["the sign-in page", "/sign-in"],
  ])("goes to the account, not to %s", async (_, next) => {
    await signedOutPage();
    window.history.replaceState(null, "", `/sign-in?${new URLSearchParams({ next }).toString()}`);
    fakeAuthenticator();
    fakeServer(signInOk);
    render(<SignIn />);
    pressSignIn();
    await waitFor(() => expect(window.location.pathname).toBe("/operator/account"));
    expect(window.location.origin).toBe("http://localhost:3000");
  });

  it("says a refused passkey is refused, with the request id, and stays", async () => {
    await signedOutPage();
    fakeAuthenticator();
    fakeServer({ ...signInOk, "POST /v1/access/sign-in/finish": problem(401, "unauthenticated") });
    render(<SignIn />);
    pressSignIn();
    const alert = await screen.findByRole("alert");
    expect(alert.textContent).toContain("That passkey was not accepted");
    expect(alert.textContent).toContain("req-unauthenticated");
    expect(window.location.pathname).toBe("/");
  });

  it("says slowed tries are slowed, and when to try again", async () => {
    await signedOutPage();
    fakeAuthenticator();
    fakeServer({ "POST /v1/access/sign-in/start": problem(429, "rate_limited", 12) });
    render(<SignIn />);
    pressSignIn();
    const alert = await screen.findByRole("alert");
    expect(alert.textContent).toContain("Too many refused sign-ins from this address");
    expect(alert.textContent).toContain("Try again in 12 seconds.");
  });

  it("stays, and says so, when the browser did not keep the session", async () => {
    await signedOutPage();
    fakeAuthenticator();
    fakeServer({ ...signInOk, "GET /v1/access/me": problem(401, "unauthenticated") });
    render(<SignIn />);
    pressSignIn();
    expect((await screen.findByRole("alert")).textContent).toContain("This browser did not keep the session");
    expect(window.location.pathname).toBe("/");
  });

  it("says a closed passkey prompt changed nothing", async () => {
    await signedOutPage();
    fakeAuthenticator({ get: refuse("NotAllowedError") });
    fakeServer(signInOk);
    render(<SignIn />);
    pressSignIn();
    expect((await screen.findByRole("alert")).textContent).toContain("The passkey request was closed or refused");
  });

  it("says where the ceremony is, in a live region", async () => {
    await signedOutPage();
    fakeAuthenticator({ get: () => new Promise(() => undefined) });
    fakeServer(signInOk);
    const { unmount } = render(<SignIn />);
    pressSignIn();
    await waitFor(() =>
      expect(
        screen.getByText("Waiting for your passkey: follow your browser's prompt.").getAttribute("aria-live"),
      ).toBe("polite"),
    );
    expect(screen.getByRole("button", { name: "Sign in with a passkey" }).getAttribute("aria-busy")).toBe("true");
    unmount();
  });

  it("explains when this browser cannot use passkeys, and offers no button", async () => {
    await signedOutPage();
    render(<SignIn />);
    expect(screen.getByText("This browser cannot use passkeys here")).toBeTruthy();
    expect(screen.queryByRole("button", { name: "Sign in with a passkey" })).toBeNull();
  });

  it("says why the browser is signed out", async () => {
    sessionEnded();
    const { rerender } = render(<SignIn />);
    expect(screen.getByText(/Your session ended, so you were signed out/)).toBeTruthy();
    act(() => signedOut());
    rerender(<SignIn />);
    expect(screen.getByText("You signed out.")).toBeTruthy();
  });

  it("offers to continue when signed in already", async () => {
    fakeServer({ "GET /v1/access/me": { status: 200, body: me } });
    await readSession();
    window.history.replaceState(null, "", "/sign-in?next=/installation");
    render(<SignIn />);
    expect(screen.getByRole("link", { name: "Continue" }).getAttribute("href")).toBe("/installation");
  });

  it("shows a session that could not be read", async () => {
    fakeServer({ "GET /v1/access/me": problem(503, "unavailable") });
    await readSession();
    fakeAuthenticator();
    render(<SignIn />);
    expect(screen.getByRole("alert").textContent).toContain("The server cannot take requests now");
  });
});

function typeCode(code: string): void {
  fireEvent.change(screen.getByLabelText("Code from the host"), { target: { value: code } });
}

function pressRegister(): void {
  fireEvent.click(screen.getByRole("button", { name: "Register a passkey" }));
}

describe("Setup, and the code in the page", () => {
  function codeInMarkup(): boolean {
    return document.documentElement.outerHTML.includes("lwc_secret");
  }

  it("never writes the code into the markup: typed, refused at the start, or stopped in the browser", async () => {
    await signedOutPage();
    fakeAuthenticator({ create: refuse("NotAllowedError") });
    fakeServer({
      ...setupOk,
      "POST /v1/access/setup/start": [problem(401, "unauthenticated"), { status: 200, body: creation }],
    });
    render(<Setup />);
    typeCode("lwc_secret-code");
    expect(codeInMarkup()).toBe(false);
    pressRegister();
    await screen.findByRole("alert");
    expect(codeInMarkup()).toBe(false);
    expect((screen.getByLabelText("Code from the host") as HTMLInputElement).value).toBe("lwc_secret-code");
    pressRegister();
    expect((await screen.findByRole("alert")).textContent).toContain("closed or refused");
    expect(codeInMarkup()).toBe(false);
  });

  it("empties the box when the finish is refused, since the code was spent", async () => {
    await signedOutPage();
    fakeAuthenticator();
    fakeServer({ ...setupOk, "POST /v1/access/setup/finish": problem(401, "unauthenticated") });
    render(<Setup />);
    typeCode("lwc_secret-code");
    pressRegister();
    await screen.findByRole("alert");
    expect((screen.getByLabelText("Code from the host") as HTMLInputElement).value).toBe("");
  });

  it("empties the box when the page leaves", async () => {
    await signedOutPage();
    fakeAuthenticator();
    const { unmount } = render(<Setup />);
    const box = screen.getByLabelText("Code from the host") as HTMLInputElement;
    typeCode("lwc_secret-code");
    unmount();
    expect(box.value).toBe("");
  });

  it("moves the focus to the box when the code is missing, so its error is read", async () => {
    await signedOutPage();
    fakeAuthenticator();
    render(<Setup />);
    pressRegister();
    expect(document.activeElement).toBe(screen.getByLabelText("Code from the host"));
    expect(document.activeElement?.getAttribute("aria-invalid")).toBe("true");
  });
});

describe("Setup", () => {
  it("explains the operator, and asks for the code with help on its form", async () => {
    await signedOutPage();
    fakeAuthenticator();
    render(<Setup />);
    expect(screen.getByRole("heading", { level: 1, name: "Set up with a host code" })).toBeTruthy();
    expect(screen.getByText(/The operator runs this installation/)).toBeTruthy();
    const field = screen.getByLabelText("Code from the host");
    expect(field.getAttribute("autocomplete")).toBe("off");
    expect(field.getAttribute("spellcheck")).toBe("false");
    expect(field.getAttribute("maxlength")).toBe("80");
    expect(document.getElementById(field.getAttribute("aria-describedby") ?? "")?.textContent).toContain("lwc_");
  });

  it("asks for a code before sending anything", async () => {
    await signedOutPage();
    fakeAuthenticator();
    const sent = fakeServer(setupOk);
    render(<Setup />);
    typeCode("   ");
    pressRegister();
    expect(screen.getByText("Enter the code the host printed.")).toBeTruthy();
    expect(screen.getByLabelText("Code from the host").getAttribute("aria-invalid")).toBe("true");
    expect(sent).toHaveLength(0);
  });

  it("registers the passkey with the code, forgets the code, and lands signed in", async () => {
    await signedOutPage();
    window.history.replaceState(null, "", "/setup");
    fakeAuthenticator();
    const sent = fakeServer(setupOk);
    render(<Setup />);
    typeCode("  lwc_abcd-efgh \n");
    pressRegister();
    await waitFor(() => expect(window.location.pathname).toBe("/operator/account"));
    expect(sent[0]?.body).toEqual({ code: "lwc_abcd-efgh" });
    expect(sent.every((s) => !s.route.includes("lwc_"))).toBe(true);
    expect(window.location.href).not.toContain("lwc_");
    expect(JSON.stringify({ ...window.localStorage })).not.toContain("lwc_");
    expect(JSON.stringify({ ...window.sessionStorage })).not.toContain("lwc_");
  });

  it("says a refused code is refused, and keeps it to correct", async () => {
    await signedOutPage();
    fakeAuthenticator();
    fakeServer({ "POST /v1/access/setup/start": problem(401, "unauthenticated") });
    render(<Setup />);
    typeCode("lwc_wrong");
    pressRegister();
    const alert = await screen.findByRole("alert");
    expect(alert.textContent).toContain("The code was not accepted");
    expect(alert.textContent).toContain("print a new one on the server's host");
    expect((screen.getByLabelText("Code from the host") as HTMLInputElement).value).toBe("lwc_wrong");
  });

  it("says slowed tries are slowed, that waiting does not void the code, and when to try again", async () => {
    await signedOutPage();
    fakeAuthenticator();
    fakeServer({ "POST /v1/access/setup/start": problem(429, "rate_limited", 10) });
    render(<Setup />);
    typeCode("lwc_code");
    pressRegister();
    const alert = await screen.findByRole("alert");
    expect(alert.textContent).toContain("Tries from this address are being slowed");
    expect(alert.textContent).toContain("Waiting does not void the code");
    expect(alert.textContent).toContain("Try again in 10 seconds.");
  });

  it.each([
    [problem(401, "unauthenticated"), "The registration was not accepted"],
    [problem(409, "conflict"), "This passkey is registered already"],
    [problem(429, "rate_limited"), "Too many refused steps from this address"],
  ])("says what a refused finish means (%#)", async (reply, words) => {
    await signedOutPage();
    fakeAuthenticator();
    fakeServer({ ...setupOk, "POST /v1/access/setup/finish": reply });
    render(<Setup />);
    typeCode("lwc_code");
    pressRegister();
    expect((await screen.findByRole("alert")).textContent).toContain(words);
  });

  it("says an authenticator that holds a passkey already does", async () => {
    await signedOutPage();
    fakeAuthenticator({ create: refuse("InvalidStateError") });
    fakeServer(setupOk);
    render(<Setup />);
    typeCode("lwc_code");
    pressRegister();
    expect((await screen.findByRole("alert")).textContent).toContain("This device or key already holds a passkey here");
  });

  it("stays, and says so, when the browser did not keep the session, with the spent code emptied from the box", async () => {
    await signedOutPage();
    fakeAuthenticator();
    fakeServer({ ...setupOk, "GET /v1/access/me": problem(401, "unauthenticated") });
    render(<Setup />);
    typeCode("lwc_code");
    pressRegister();
    expect((await screen.findByRole("alert")).textContent).toContain("This browser did not keep the session");
    expect((screen.getByLabelText("Code from the host") as HTMLInputElement).value).toBe("");
  });

  it("explains when this browser cannot use passkeys, and offers no form", async () => {
    await signedOutPage();
    render(<Setup />);
    expect(screen.getByText("This browser cannot use passkeys here")).toBeTruthy();
    expect(screen.queryByLabelText("Code from the host")).toBeNull();
  });

  it("sends a signed-in operator to their account instead", async () => {
    fakeServer({ "GET /v1/access/me": { status: 200, body: me } });
    await readSession();
    render(<Setup />);
    expect(screen.getByRole("link", { name: "your account" }).getAttribute("href")).toBe("/operator/account");
    expect(screen.queryByLabelText("Code from the host")).toBeNull();
  });
});
