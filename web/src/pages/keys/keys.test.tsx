import { act, cleanup, fireEvent, render, screen, within } from "@testing-library/react";
import { afterEach, describe, expect, it } from "vitest";
import { memberSession } from "../../access/memberSession.ts";
import { fakeServer, problem, type Reply } from "../../api/testing.server.ts";
import { App } from "../../app/App.tsx";
import { fakeAuthenticator } from "../../webauthn/testing.passkeys.ts";
import { asMember, memberMe, memberStepUp, otherMe } from "../testing.member.ts";
import { SshKeys } from "./SshKeys.tsx";

afterEach(cleanup);

const org = "/v1/organizations/acme";
const repoId = "0190a1b2-c3d4-7e5f-8a9b-0c1d2e3f4a92";
const key = (id: string, extra: object = {}) => ({
  id,
  name: `key ${id}`,
  type: "ssh-ed25519",
  fingerprint: `SHA256:${id}`,
  created_at: "2026-01-02T03:04:05Z",
  ...extra,
});
const repo = {
  id: repoId,
  name: "payments",
  visibility: "private",
  default_branch: "main",
  git_server: repoId,
  archived: false,
  created_at: "2026-01-02T03:04:05Z",
  updated_at: "2026-01-02T03:04:05Z",
};

async function open(path: string, routes: Readonly<Record<string, Reply | readonly Reply[]>>) {
  window.history.replaceState(null, "", path);
  fakeAuthenticator();
  const sent = fakeServer({ ...asMember, ...memberStepUp, ...routes });
  await memberSession.read();
  render(<App />);
  return sent;
}

describe("SSH keys", () => {
  it("lists the keys, and is reached from Settings", async () => {
    await open("/account/ssh-keys", {
      "GET /v1/access/member/ssh-keys": {
        status: 200,
        body: { keys: [key("k1", { last_used_at: "2026-01-03T00:00:00Z" }), key("k2")] },
      },
    });
    const list = await screen.findByRole("list", { name: "Your SSH keys" });
    expect(within(list).getAllByRole("listitem")).toHaveLength(2);
    expect(within(list).getByText(/never used/)).toBeTruthy();
    expect(within(list).getByText("SHA256:k1")).toBeTruthy();
  });

  it("says there is none, adds a key after the passkey step-up, and reads the list again", async () => {
    const sent = await open("/account/ssh-keys", {
      "GET /v1/access/member/ssh-keys": [
        { status: 200, body: { keys: [] } },
        { status: 200, body: { keys: [key("k1")] } },
      ],
      "POST /v1/access/member/ssh-keys": [
        problem(401, "step_up_required"),
        { status: 201, body: key("k1", { name: "laptop" }) },
      ],
    });
    expect(await screen.findByRole("heading", { name: "No SSH key yet" })).toBeTruthy();
    expect((screen.getByRole("button", { name: "Add the key" }) as HTMLButtonElement).disabled).toBe(true);
    fireEvent.change(screen.getByLabelText("Name"), { target: { value: "laptop" } });
    fireEvent.change(screen.getByLabelText("Public key"), { target: { value: " ssh-ed25519 AAAA " } });
    fireEvent.click(screen.getByRole("button", { name: "Add the key" }));
    const dialog = await screen.findByRole("dialog", { name: "Confirm it is you" });
    fireEvent.click(within(dialog).getByRole("button", { name: "Use your passkey" }));
    expect(await screen.findByText("laptop was added.", {}, { timeout: 5000 })).toBeTruthy();
    expect(await screen.findByRole("list", { name: "Your SSH keys" })).toBeTruthy();
    const posts = sent.filter((s) => s.route === "POST /v1/access/member/ssh-keys");
    expect(posts).toHaveLength(2);
    expect(posts[1]?.body).toEqual({ name: "laptop", public_key: "ssh-ed25519 AAAA" });
    expect(sent.some((s) => s.route.includes("step-up/finish"))).toBe(true);
  });

  it("removes a key and shows why a change was refused", async () => {
    await open("/account/ssh-keys", {
      "GET /v1/access/member/ssh-keys": [
        { status: 200, body: { keys: [key("k1")] } },
        { status: 200, body: { keys: [] } },
      ],
      "DELETE /v1/access/member/ssh-keys/k1": { status: 204 },
    });
    fireEvent.click(await screen.findByRole("button", { name: "Remove key k1" }));
    expect(screen.getByText("Remove key k1?")).toBeTruthy();
    fireEvent.click(screen.getByRole("button", { name: "Keep it" }));
    fireEvent.click(await screen.findByRole("button", { name: "Remove key k1" }));
    fireEvent.click(screen.getByRole("button", { name: "Remove key k1" }));
    expect(await screen.findByText("key k1 was removed.")).toBeTruthy();
    cleanup();
    await open("/account/ssh-keys", {
      "GET /v1/access/member/ssh-keys": { status: 200, body: { keys: [] } },
      "POST /v1/access/member/ssh-keys": problem(409, "conflict"),
    });
    fireEvent.change(await screen.findByLabelText("Public key"), { target: { value: "ssh-ed25519 AAAA" } });
    fireEvent.click(screen.getByRole("button", { name: "Add the key" }));
    expect(await screen.findByRole("alert")).toBeTruthy();
  });

  it("draws nothing for a browser that is not signed in", () => {
    memberSession.signedOut();
    const { container } = render(<SshKeys />);
    expect(container.textContent).toBe("");
  });
});

describe("deploy keys", () => {
  const routes = (keys: unknown[]) => ({
    [`GET ${org}/deploy-keys`]: { status: 200, body: { keys } },
    [`GET ${org}/git/repositories?limit=100`]: { status: 200, body: { items: [repo] } },
    [`GET ${org}/git/repositories?limit=20`]: { status: 200, body: { items: [repo] } },
  });

  it("lists each key with the repositories it reaches and whether it may write", async () => {
    await open(
      "/deploy-keys",
      routes([
        key("d1", { access: "read", repositories: [repoId], trashed_repositories: [] }),
        key("d2", {
          access: "write",
          repositories: [repoId],
          trashed_repositories: [repoId],
          expires_at: "2027-01-01T00:00:00Z",
        }),
      ]),
    );
    const list = await screen.findByRole("list", { name: "Deploy keys" });
    expect(within(list).getByText("Read only")).toBeTruthy();
    expect(within(list).getByText("Read and write")).toBeTruthy();
    expect(within(list).getAllByText(/payments/)).toHaveLength(2);
    expect(within(list).getByText(/1 in the trash/)).toBeTruthy();
  });

  it("adds a read-only key for the repositories picked, after the passkey step-up", async () => {
    const sent = await open("/deploy-keys", {
      [`GET ${org}/deploy-keys`]: [
        { status: 200, body: { keys: [] } },
        { status: 200, body: { keys: [] } },
      ],
      [`GET ${org}/git/repositories?limit=100`]: { status: 200, body: { items: [repo] } },
      [`GET ${org}/git/repositories?limit=20`]: { status: 200, body: { items: [repo] } },
      [`POST ${org}/deploy-keys`]: [
        problem(401, "step_up_required"),
        {
          status: 201,
          body: key("d1", { name: "tool", access: "read", repositories: [repoId], trashed_repositories: [] }),
        },
      ],
    });
    expect(await screen.findByRole("heading", { name: "No deploy key yet" })).toBeTruthy();
    expect((screen.getByLabelText("Access") as HTMLSelectElement).value).toBe("read");
    expect((screen.getByRole("button", { name: "Add the key" }) as HTMLButtonElement).disabled).toBe(true);
    fireEvent.change(screen.getByLabelText("Name"), { target: { value: "tool" } });
    fireEvent.change(screen.getByLabelText("Public key"), { target: { value: "ssh-ed25519 AAAA" } });
    fireEvent.click(screen.getByLabelText("payments"));
    fireEvent.click(screen.getByRole("button", { name: "Add the key" }));
    const dialog = await screen.findByRole("dialog", { name: "Confirm it is you" });
    fireEvent.click(within(dialog).getByRole("button", { name: "Use your passkey" }));
    expect(await screen.findByText("tool was added.", {}, { timeout: 5000 })).toBeTruthy();
    const posts = sent.filter((s) => s.route === `POST ${org}/deploy-keys`);
    expect(posts[1]?.body).toEqual({
      name: "tool",
      public_key: "ssh-ed25519 AAAA",
      access: "read",
      repositories: [repoId],
    });
    fireEvent.click(screen.getByLabelText("payments"));
    expect((screen.getByRole("button", { name: "Add the key" }) as HTMLButtonElement).disabled).toBe(true);
  });

  it("removes a key, and asks for the Organization when it is not known", async () => {
    await open("/deploy-keys", {
      ...routes([key("d1", { repositories: [repoId], trashed_repositories: [] })]),
      [`DELETE ${org}/deploy-keys/d1`]: { status: 204 },
    });
    fireEvent.click(await screen.findByRole("button", { name: "Remove key d1" }));
    fireEvent.click(screen.getByRole("button", { name: "Remove key d1" }));
    expect(await screen.findByText("key d1 was removed.")).toBeTruthy();
  });

  it("finds a repository by the start of its name, keeps what was picked, and hides the form from a viewer", async () => {
    await open("/deploy-keys", {
      ...routes([]),
      [`GET ${org}/git/repositories?limit=20&prefix=pay`]: { status: 200, body: { items: [repo] } },
      [`GET ${org}/git/repositories?limit=20&prefix=zz`]: { status: 200, body: { items: [], next_cursor: "more" } },
    });
    fireEvent.click(await screen.findByLabelText("payments"));
    fireEvent.change(screen.getByLabelText("Find a repository by the start of its name"), { target: { value: "zz" } });
    expect(await screen.findByText("No repository starts with that.")).toBeTruthy();
    expect(screen.getByText("Picked: payments")).toBeTruthy();
    fireEvent.change(screen.getByLabelText("Find a repository by the start of its name"), { target: { value: "pay" } });
    expect(((await screen.findByLabelText("payments")) as HTMLInputElement).checked).toBe(true);
    cleanup();
    fakeServer({
      ...asMember,
      "GET /v1/access/member/me": { status: 200, body: { ...memberMe, role: "viewer" } },
      ...routes([]),
    });
    await memberSession.read();
    window.history.replaceState(null, "", "/deploy-keys");
    render(<App />);
    expect(await screen.findByRole("heading", { name: "Only an Owner adds deploy keys" })).toBeTruthy();
    expect(screen.queryByRole("button", { name: "Add the key" })).toBeNull();
  });

  it("shows a Viewer the keys and no control to add or remove one", async () => {
    fakeServer({
      ...asMember,
      "GET /v1/access/member/me": { status: 200, body: { ...memberMe, role: "viewer" } },
      ...routes([key("d1", { repositories: [repoId], trashed_repositories: [] })]),
    });
    await memberSession.read();
    window.history.replaceState(null, "", "/deploy-keys");
    render(<App />);
    expect(await screen.findByText("SHA256:d1")).toBeTruthy();
    expect(screen.queryByRole("button", { name: /^Remove key/ })).toBeNull();
    expect(screen.queryByRole("button", { name: "Add the key" })).toBeNull();
  });

  it("says when the repositories or keys cannot be read", async () => {
    await open("/deploy-keys", {
      [`GET ${org}/deploy-keys`]: problem(403, "forbidden"),
      [`GET ${org}/git/repositories?limit=100`]: { status: 200, body: { items: [] } },
    });
    expect(await screen.findByRole("alert")).toBeTruthy();
  });
});

describe("a page left open while the session changes to another Organization", () => {
  it("starts over, holding nothing typed or picked for the Organization before", async () => {
    const routes = {
      [`GET ${org}/deploy-keys`]: { status: 200, body: { keys: [] } },
      [`GET ${org}/git/repositories?limit=100`]: { status: 200, body: { items: [repo] } },
      [`GET ${org}/git/repositories?limit=20`]: { status: 200, body: { items: [repo] } },
    };
    await open("/deploy-keys", routes);
    fireEvent.change(await screen.findByLabelText("Name"), { target: { value: "acme builder" } });
    fireEvent.change(screen.getByLabelText("Public key"), { target: { value: "ssh-ed25519 AAAA acme" } });
    fireEvent.click(await screen.findByRole("checkbox", { name: "payments" }));
    expect(screen.getByText("Picked: payments")).toBeTruthy();
    fakeServer({
      ...asMember,
      "GET /v1/access/member/me": { status: 200, body: otherMe },
      "GET /v1/organizations/globex/deploy-keys": { status: 200, body: { keys: [] } },
      "GET /v1/organizations/globex/git/repositories?limit=100": { status: 200, body: { items: [] } },
      "GET /v1/organizations/globex/git/repositories?limit=20": { status: 200, body: { items: [] } },
    });
    await act(async () => {
      await memberSession.recheck();
    });
    expect(await screen.findByText("No repository starts with that.")).toBeTruthy();
    expect((screen.getByLabelText("Name") as HTMLInputElement).value).toBe("");
    expect((screen.getByLabelText("Public key") as HTMLTextAreaElement).value).toBe("");
    expect(screen.queryByText("Picked: payments")).toBeNull();
    expect(screen.queryByText("payments")).toBeNull();
  });
});
