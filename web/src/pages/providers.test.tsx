import { act, cleanup, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { StrictMode } from "react";
import { beforeEach, describe, expect, it, vi } from "vitest";
import { memberSession } from "../access/memberSession.ts";
import { csrf, memberCall } from "../access/operatorCall.ts";
import { captureReturn } from "../access/providerReturn.ts";
import { returnPath } from "../access/returnPath.ts";
import { StepUpDialog } from "../access/StepUpDialog.tsx";
import { askStepUp, settleStepUp } from "../access/stepUp.ts";
import { answerFrom, fakeServer, problem } from "../api/testing.server.ts";
import { fakeAuthenticator } from "../webauthn/testing.passkeys.ts";
import { OrganizationSignIn } from "./OrganizationSignIn.tsx";
import { Account } from "./organization/Account.tsx";
import { IdentityProviders } from "./organization/IdentityProviders.tsx";
import { ProviderReturn } from "./ProviderReturn.tsx";
import { asMember, memberMe, orgId } from "./testing.member.ts";

const connection = "0190a1b2-c3d4-7e5f-8a9b-0c1d2e3f4b01";
const link = "0190a1b2-c3d4-7e5f-8a9b-0c1d2e3f4b02";
const here = `/sign-in/return/${orgId}/${connection}`;
const away = "https://id.example.com/authorize?state=s";
const finish = "POST /v1/access/member/provider/finish";
const providers = "GET /v1/access/member/sign-in/providers?organization=acme";
const oneProvider = { status: 200, body: { providers: [{ connection, name: "Example ID" }] } };
const identity = {
  id: link,
  connection,
  name: "Example ID",
  issuer: "https://id.example.com/",
  state: "on",
  linked_at: "2026-01-02T03:04:05Z",
};
const signedIn = { "GET /v1/access/member/me": { status: 200, body: memberMe } };

/** leaves catches where the page sends the browser. */
function leaves() {
  return vi.spyOn(window.location, "assign").mockImplementation(() => undefined);
}

/** cameBack opens the return page as main.tsx does, with what a provider put in the address. */
function cameBack(address: string): void {
  window.history.replaceState(null, "", address);
  captureReturn();
}

async function signIn(me: object = memberMe): Promise<void> {
  fakeServer({ "GET /v1/access/member/me": { status: 200, body: me } });
  await memberSession.read();
}

beforeEach(() => {
  window.localStorage.clear();
  memberSession.forget();
  fakeAuthenticator();
});

describe("the return from a provider", () => {
  it("takes what came out of the address before anything is asked, sends it once, and goes on", async () => {
    const sent = fakeServer({
      [finish]: { status: 200, body: { kind: "sign_in", return_to: "/account" } },
      ...signedIn,
    });
    cameBack(`${here}?code=c0de&state=st4te&iss=https%3A%2F%2Fid.example.com%2F&session_state=x#frag`);
    expect(window.location.href).toBe(`http://localhost:3000${here}`);
    expect(sent).toHaveLength(0);
    render(
      <StrictMode>
        <ProviderReturn />
      </StrictMode>,
    );
    expect(document.body.innerHTML).not.toContain("c0de");
    await waitFor(() => expect(window.location.pathname).toBe("/account"));
    const finishes = sent.filter((s) => s.route === finish);
    expect(finishes.map((s) => s.body)).toEqual([
      { organization: orgId, connection, state: "st4te", code: "c0de", issuer: "https://id.example.com/" },
    ]);
    expect(JSON.stringify(window.localStorage)).not.toContain("c0de");
  });

  it("sends that the provider refused, never what it said", async () => {
    const sent = fakeServer({ [finish]: problem(401, "unauthenticated") });
    cameBack(`${here}?error=access_denied&error_description=Call+this+number&state=st4te`);
    render(<ProviderReturn />);
    expect((await screen.findByRole("alert")).textContent).toContain("Your identity provider did not sign you in");
    expect(sent[0]?.body).toEqual({ organization: orgId, connection, state: "st4te", error: "refused" });
    expect(document.body.textContent).not.toContain("Call this number");
    expect(document.body.textContent).not.toContain("access_denied");
  });

  it.each([
    ["a code given twice", `${here}?code=a&code=b&state=s`],
    ["a state given twice", `${here}?code=a&state=s&state=t`],
    ["an issuer given twice", `${here}?code=a&state=s&iss=x&iss=y`],
    ["no state", `${here}?code=a`],
    ["a code that is too long", `${here}?code=${"a".repeat(4097)}&state=s`],
    ["an Organization that is not an id", `/sign-in/return/acme/${connection}?code=a&state=s`],
    ["no connection", `/sign-in/return/${orgId}?code=a&state=s`],
    ["a page opened by hand", here],
  ])("sends nothing for %s, and still empties the address", async (_, address) => {
    const sent = fakeServer({});
    cameBack(address);
    render(<ProviderReturn />);
    expect(await screen.findByRole("heading", { name: "Nothing to finish here" })).toBeTruthy();
    expect(sent).toHaveLength(0);
    expect(window.location.search).toBe("");
  });

  it("takes the Organization and the connection from the path only", async () => {
    const sent = fakeServer({ [finish]: problem(401, "unauthenticated") });
    cameBack(`${here}?code=a&state=s&organization=other&connection=other`);
    render(<ProviderReturn />);
    expect((await screen.findByRole("alert")).textContent).toContain("The sign-in was not accepted");
    expect(sent[0]?.body).toEqual({ organization: orgId, connection, state: "s", code: "a" });
  });

  it.each(["https://example.org/", "//example.org", "/operator/account", "/o/globex/members", here])(
    "goes Home, not to %s",
    async (to) => {
      fakeServer({ [finish]: { status: 200, body: { kind: "sign_in", return_to: to } }, ...signedIn });
      cameBack(`${here}?code=a&state=s`);
      render(<ProviderReturn />);
      await waitFor(() => expect(window.location.pathname).toBe("/"));
      expect(window.location.origin).toBe("http://localhost:3000");
    },
  );

  it.each([
    [409, "conflict", "That account cannot be linked"],
    [422, "unprocessable", "The provider did not ask you to sign in again"],
    [429, "rate_limited", "Too many refused sign-ins from this address"],
    [503, "unavailable", "The identity provider did not answer"],
  ])("says what a %d means", async (status, code, words) => {
    fakeServer({ [finish]: problem(status, code) });
    cameBack(`${here}?code=a&state=s`);
    render(<ProviderReturn />);
    expect((await screen.findByRole("alert")).textContent).toContain(words);
  });

  it("says so when the browser did not keep the session", async () => {
    fakeServer({
      [finish]: { status: 200, body: { kind: "sign_in", return_to: "/" } },
      "GET /v1/access/member/me": problem(401, "unauthenticated"),
    });
    cameBack(`${here}?code=a&state=s`);
    render(<ProviderReturn />);
    expect(await screen.findByRole("heading", { name: "This browser did not keep the session" })).toBeTruthy();
  });

  it("is no page to come back to, and other addresses are left alone", () => {
    expect(returnPath(here)).toBeNull();
    cameBack("/account?from=link");
    expect(window.location.search).toBe("?from=link");
  });
});

describe("signing in through a provider", () => {
  const start = "POST /v1/access/member/sign-in/provider/start";
  const open = (address = "/organization/sign-in") => {
    window.history.replaceState(null, "", address);
    render(<OrganizationSignIn />);
    fireEvent.click(screen.getByRole("button", { name: "Use an identity provider" }));
  };

  it("finds the Organization's providers when asked, and sends the browser to the one picked", async () => {
    const to = leaves();
    const sent = fakeServer({ [providers]: oneProvider, [start]: { status: 200, body: { address: away } } });
    open("/organization/sign-in?next=%2Fo%2Facme%2Fmembers");
    fireEvent.click(await screen.findByRole("button", { name: "Continue with Example ID" }));
    await waitFor(() => expect(to).toHaveBeenCalledWith(away));
    expect(sent[1]?.body).toEqual({ organization: "acme", connection, return_to: "/o/acme/members" });
  });

  it("asks for a slug first, and says when an Organization has no provider", async () => {
    const sent = fakeServer({ [providers]: { status: 200, body: { providers: [] } } });
    open();
    expect(screen.getByText("Enter the slug.")).toBeTruthy();
    expect(sent).toHaveLength(0);
    fireEvent.change(screen.getByLabelText("Organization"), { target: { value: "acme" } });
    fireEvent.click(screen.getByRole("button", { name: "Use an identity provider" }));
    expect(await screen.findByText(/No provider signs members in to that Organization/)).toBeTruthy();
  });

  it("does not send the browser to an address that is not https", async () => {
    const to = leaves();
    fakeServer({ [providers]: oneProvider, [start]: { status: 200, body: { address: "javascript:alert(1)" } } });
    open("/organization/sign-in?next=%2Fo%2Facme%2Fmembers");
    fireEvent.click(await screen.findByRole("button", { name: "Continue with Example ID" }));
    expect((await screen.findByRole("alert")).textContent).toContain("The identity provider cannot be opened");
    expect(to).not.toHaveBeenCalled();
  });

  it("says a provider that does not answer leaves the passkey", async () => {
    fakeServer({ [providers]: oneProvider, [start]: problem(503, "unavailable") });
    open("/organization/sign-in?next=%2Fo%2Facme%2Fmembers");
    fireEvent.click(await screen.findByRole("button", { name: "Continue with Example ID" }));
    expect((await screen.findByRole("alert")).textContent).toContain("sign in with your passkey");
  });
});

describe("linked accounts", () => {
  const mine = "GET /v1/access/member/identities";

  it("links an account, and comes back to the account page", async () => {
    await signIn();
    const to = leaves();
    const sent = fakeServer({
      ...asMember,
      [providers]: oneProvider,
      "POST /v1/access/member/identities": { status: 200, body: { address: away } },
    });
    render(<Account />);
    fireEvent.click(await screen.findByRole("button", { name: "Link Example ID" }));
    await waitFor(() => expect(to).toHaveBeenCalledWith(away));
    const asked = sent.find((s) => s.route === "POST /v1/access/member/identities");
    expect(asked?.body).toEqual({ connection, return_to: "/account" });
    expect(asked?.headers.get("X-Launchway-CSRF")).toBe("1");
  });

  it("unlinks one after asking, and says when it is the only way in", async () => {
    await signIn();
    const remove = `DELETE /v1/access/member/identities/${link}`;
    fakeServer({
      ...asMember,
      [providers]: oneProvider,
      [mine]: { status: 200, body: { identities: [identity] } },
      [remove]: problem(409, "conflict"),
    });
    render(<Account />);
    const unlink = async () => {
      fireEvent.click(await screen.findByRole("button", { name: "Unlink Example ID" }));
      fireEvent.click(screen.getByRole("button", { name: "Unlink Example ID" }));
    };
    expect(await screen.findByText(/linked/, { selector: ".row-meta" })).toBeTruthy();
    expect(screen.queryByRole("button", { name: "Link Example ID" })).toBeNull();
    await unlink();
    expect((await screen.findByRole("alert")).textContent).toContain("It is your only way to sign in");
    answerFrom(remove, { status: 204 });
    answerFrom(mine, { status: 200, body: { identities: [] } });
    await unlink();
    expect(await screen.findByText("Example ID was unlinked.")).toBeTruthy();
    expect(await screen.findByRole("button", { name: "Link Example ID" })).toBeTruthy();
  });

  it("says in the details who confirmed the person last", async () => {
    await signIn({ ...memberMe, proved_by: "provider" });
    fakeServer(asMember);
    render(<Account />);
    expect(await screen.findByText("Last confirmed by your provider")).toBeTruthy();
    expect(screen.queryByText("Passkey last used in this browser")).toBeNull();
  });

  it("is not drawn while there is nothing to link", async () => {
    await signIn();
    const sent = fakeServer(asMember);
    render(<Account />);
    await waitFor(() => expect(sent.map((s) => s.route)).toContain(providers));
    await waitFor(() => expect(screen.queryByRole("heading", { name: "Linked accounts" })).toBeNull());
  });
});

describe("confirming it is you after a sign-in through a provider", () => {
  const ask = () => {
    let refused = false;
    render(<StepUpDialog />);
    act(() => {
      askStepUp(undefined, "member").catch(() => {
        refused = true;
      });
    });
    return () => refused;
  };

  it("asks a person with a passkey for it, and says why", async () => {
    await signIn({ ...memberMe, proved_by: "provider" });
    ask();
    expect(await screen.findByText(/a sign-in through an identity provider is not enough/)).toBeTruthy();
    expect(screen.getByRole("button", { name: "Use your passkey" })).toBeTruthy();
    act(() => settleStepUp(false));
  });

  it("sends a person with no passkey to a provider they linked that is on, and back to this page", async () => {
    await signIn({ ...memberMe, proved_by: "provider", passkeys: 0 });
    window.history.replaceState(null, "", "/account");
    const to = leaves();
    const off = { ...identity, id: orgId, connection: orgId, name: "Old ID", state: "off" };
    const sent = fakeServer({
      ...asMember,
      "GET /v1/access/member/identities": { status: 200, body: { identities: [identity, off] } },
      "POST /v1/access/member/step-up/provider/start": { status: 200, body: { address: away } },
    });
    ask();
    fireEvent.click(await screen.findByRole("button", { name: "Continue with Example ID" }));
    await waitFor(() => expect(to).toHaveBeenCalledWith(away));
    expect(sent.at(-1)?.body).toEqual({ connection, return_to: "/account" });
    expect(screen.queryByRole("button", { name: "Continue with Old ID" })).toBeNull();
    act(() => settleStepUp(false));
  });

  it("tells a person with no passkey to add one when the change takes nothing else", async () => {
    await signIn({ ...memberMe, proved_by: "provider", passkeys: 0 });
    window.history.replaceState(null, "", "/repositories");
    render(<StepUpDialog />);
    let refused = 0;
    const count = () => {
      refused += 1;
    };
    act(() => {
      askStepUp(undefined, "member").catch(count);
      askStepUp(undefined, "member", "A provider is not enough for this.").catch(count);
    });
    expect(await screen.findByRole("heading", { name: "Add a passkey first" })).toBeTruthy();
    expect(screen.getByText("A provider is not enough for this.")).toBeTruthy();
    expect(screen.queryByRole("button", { name: /Continue with/ })).toBeNull();
    fireEvent.click(screen.getByRole("button", { name: "Go to your account" }));
    await waitFor(() => expect(refused).toBe(2));
    expect(window.location.pathname).toBe("/account");
  });

  it("reads from the server's refusal that only a passkey will do", async () => {
    await signIn({ ...memberMe, proved_by: "provider", passkeys: 0 });
    const detail = "A sign-in through an identity provider is not enough to choose where a secret goes.";
    fakeServer({
      ...asMember,
      "DELETE /v1/access/member/passkeys/p1": {
        status: 401,
        body: { ...(problem(401, "step_up_required").body as object), detail },
      },
    });
    render(<StepUpDialog />);
    const sent = memberCall("removeMemberPasskey", { path: { passkey: "p1" }, headers: csrf }).catch(() => undefined);
    expect(await screen.findByRole("heading", { name: "Add a passkey first" })).toBeTruthy();
    fireEvent.click(screen.getByRole("button", { name: "Cancel" }));
    await sent;
  });

  it("says why when their accounts cannot be read, or the provider does not answer", async () => {
    const path = "/v1/access/member/identities";
    await signIn({ ...memberMe, proved_by: "provider", passkeys: 0 });
    fakeServer({ ...asMember, [`GET ${path}`]: problem(403, "forbidden") });
    ask();
    expect(await screen.findByRole("alert")).toBeTruthy();
    expect(screen.queryByRole("button", { name: /Continue with/ })).toBeNull();
    act(() => settleStepUp(false));
    cleanup();

    const to = leaves();
    fakeServer({
      ...asMember,
      [`GET ${path}`]: { status: 200, body: { identities: [identity] } },
      "POST /v1/access/member/step-up/provider/start": problem(409, "conflict"),
    });
    ask();
    fireEvent.click(await screen.findByRole("button", { name: "Continue with Example ID" }));
    expect(await screen.findByRole("alert")).toBeTruthy();
    expect(to).not.toHaveBeenCalled();
    act(() => settleStepUp(false));
  });

  it("does not send them round again when the provider confirmed them just now", async () => {
    const now = new Date(Date.now()).toISOString();
    await signIn({ ...memberMe, proved_by: "provider", passkeys: 0, authenticated_at: now });
    const refused = ask();
    expect(await screen.findByText(/Ask the operator for a recovery code/)).toBeTruthy();
    fireEvent.click(screen.getByRole("button", { name: "Cancel" }));
    await waitFor(() => expect(refused()).toBe(true));
  });
});

describe("the identity providers of an Organization", () => {
  const list = "/v1/organizations/acme/identity-connections";
  const made = {
    id: connection,
    name: "Example ID",
    issuer: "https://id.example.com/",
    client_id: "launchway",
    return_address: `https://launchway.example.com${here}`,
    state: "off",
    created_at: "2026-01-02T03:04:05Z",
  };
  const held = (...connections: readonly object[]) => ({ status: 200, body: { connections } });
  const type = (label: string, value: string) => fireEvent.change(screen.getByLabelText(label), { target: { value } });

  it("connects one, shows its return address, and never puts the secret in the page", async () => {
    await signIn();
    const sent = fakeServer({ [`GET ${list}`]: held(), [`POST ${list}`]: { status: 201, body: made } });
    render(<IdentityProviders />);
    expect(await screen.findByRole("heading", { name: "No provider yet" })).toBeTruthy();
    expect(screen.getByText(/for up to 8 hours, and an API token they made in it until it expires/)).toBeTruthy();
    expect(screen.getByRole("link", { name: "remove them from the members" }).getAttribute("href")).toBe(
      "/o/acme/members",
    );
    type("Name", "Example ID");
    type("Issuer", "https://id.example.com/");
    type("Client ID", "launchway");
    type("Client secret", "example-client-secret");
    expect(document.body.innerHTML).not.toContain("example-client-secret");
    answerFrom(`GET ${list}`, held(made));
    fireEvent.click(screen.getByRole("button", { name: "Connect the provider" }));
    expect(await screen.findByText(made.return_address)).toBeTruthy();
    expect(sent.find((s) => s.route === `POST ${list}`)?.body).toEqual({
      name: "Example ID",
      issuer: "https://id.example.com/",
      client_id: "launchway",
      client_secret: "example-client-secret",
    });
    expect((screen.getByLabelText("Client secret") as HTMLInputElement).value).toBe("");
  });

  it("turns one on, off after asking, replaces its credentials and removes it", async () => {
    await signIn();
    const one = `${list}/${connection}`;
    const sent = fakeServer({
      [`GET ${list}`]: held(made),
      [`PUT ${one}/turn-on`]: { status: 200, body: { ...made, state: "on" } },
      [`PUT ${one}/turn-off`]: { status: 204 },
      [`PUT ${one}/credentials`]: { status: 204 },
      [`DELETE ${one}`]: { status: 204 },
    });
    render(<IdentityProviders />);
    const on = await screen.findByRole("button", { name: "Check and turn on Example ID" });
    answerFrom(`GET ${list}`, held({ ...made, state: "on", checked_at: "2026-01-02T03:04:05Z" }));
    fireEvent.click(on);
    const off = await screen.findByRole("button", { name: "Turn off Example ID" });
    fireEvent.click(off);
    expect(screen.getByText(/Everyone who signed in through it is signed out/)).toBeTruthy();
    fireEvent.click(screen.getByRole("button", { name: "Turn off Example ID" }));
    expect(await screen.findByText(/Example ID is off/)).toBeTruthy();
    fireEvent.change(await screen.findByLabelText("New client secret"), { target: { value: "another" } });
    fireEvent.click(screen.getByRole("button", { name: "Replace them" }));
    expect(await screen.findByText("Example ID has new credentials.")).toBeTruthy();
    expect(sent.find((s) => s.route === `PUT ${one}/credentials`)?.body).toEqual({
      client_id: "launchway",
      client_secret: "another",
    });
    fireEvent.click(await screen.findByRole("button", { name: "Remove Example ID" }));
    answerFrom(`GET ${list}`, held());
    fireEvent.click(screen.getByRole("button", { name: "Remove Example ID" }));
    expect(await screen.findByText("Example ID was removed.")).toBeTruthy();
  });

  it("says who would be locked out, and asks nothing for a person who is no Owner", async () => {
    await signIn();
    fakeServer({ [`GET ${list}`]: held(made), [`DELETE ${list}/${connection}`]: problem(409, "conflict") });
    const { unmount } = render(<IdentityProviders />);
    fireEvent.click(await screen.findByRole("button", { name: "Remove Example ID" }));
    fireEvent.click(screen.getByRole("button", { name: "Remove Example ID" }));
    expect((await screen.findByRole("alert")).textContent).toContain("The Owners would be locked out");
    unmount();
    await signIn({ ...memberMe, role: "viewer" });
    const sent = fakeServer({});
    render(<IdentityProviders />);
    expect(screen.getByRole("heading", { name: "Only an Owner manages identity providers" })).toBeTruthy();
    expect(sent).toHaveLength(0);
  });
});
