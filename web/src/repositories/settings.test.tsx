import { cleanup, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";
import { memberSession } from "../access/memberSession.ts";
import { answerFrom, fakeServer, problem, type Reply } from "../api/testing.server.ts";
import { Params } from "../app/router.ts";
import { asMember } from "../pages/testing.member.ts";
import { RepositoriesList } from "./RepositoriesList.tsx";
import { ServerRepository } from "./ServerRepository.tsx";

afterEach(() => {
  vi.unstubAllGlobals();
  vi.unstubAllEnvs();
  cleanup();
  window.history.replaceState(null, "", "/");
});

const org = "/v1/organizations/acme";
const base = `${org}/git/repositories/payments`;
const repoId = "0190a1b2-c3d4-7e5f-8a9b-0c1d2e3f4a70";
const ok = (body: unknown, etag?: string): Reply => ({ status: 200, body, ...(etag === undefined ? {} : { etag }) });
const none: Reply = { status: 204 };
const repository = (extra: object = {}) => ({
  id: repoId,
  name: "payments",
  visibility: "private",
  default_branch: "main",
  git_server: repoId,
  archived: false,
  created_at: "2026-01-01T00:00:00Z",
  updated_at: "2026-01-02T00:00:00Z",
  ...extra,
});
const rule = (extra: object = {}) => ({
  id: "r1",
  scope: "repository",
  pattern: "refs/heads/main",
  allow_delete: false,
  allow_force: false,
  allow_direct: false,
  allow_create: true,
  creators: [],
  bypass: [],
  require_linear_history: false,
  require_signed_commits: false,
  default: true,
  made_by: "m",
  created_at: "2026-01-01T00:00:00Z",
  ...extra,
});
const mirror = (extra: object = {}) => ({
  id: "m1",
  url: "https://mirror.example.com/payments.git",
  station_pool: repoId,
  credential_ref: "ref",
  refs: ["heads"],
  prune: false,
  interval_seconds: 3600,
  enabled: true,
  state: "idle",
  attempts: 0,
  made_by: "m",
  created_at: "2026-01-01T00:00:00Z",
  ...extra,
});
const key = (extra: object = {}) => ({
  id: "k1",
  name: "deploy box",
  algorithm: "ssh-ed25519",
  fingerprint: "SHA256:abc",
  comment: "",
  access: "read",
  repositories: [repoId],
  created_at: "2026-01-01T00:00:00Z",
  ...extra,
});

const routes: Readonly<Record<string, Reply>> = {
  [`GET ${base}`]: ok(repository(), '"v1"'),
  [`GET ${base}/refs?kind=branch&limit=100`]: ok({ items: [] }),
  [`GET ${base}/ref-rules?limit=50`]: ok({
    items: [
      rule(),
      rule({ id: "r2", scope: "organization", pattern: "refs/tags/**", default: false, allow_create: false }),
    ],
  }),
  [`GET ${org}/deploy-keys`]: ok({ keys: [key(), key({ id: "k2", name: "other", repositories: [] })] }),
  [`GET ${base}/mirrors?limit=50`]: ok({ items: [] }),
};

async function open(extra: Readonly<Record<string, Reply>> = {}) {
  window.history.replaceState(null, "", "/repositories/payments?tab=settings");
  const sent = fakeServer({ ...asMember, ...routes, ...extra });
  await memberSession.read();
  render(
    <Params value={{ repository: "payments" }}>
      <ServerRepository />
    </Params>,
  );
  await screen.findByLabelText("Rules of branches and tags");
  return sent;
}

const press = (name: string) => fireEvent.click(screen.getByText(name, { selector: "button" }));
const type = (label: string, value: string) => fireEvent.change(screen.getByLabelText(label), { target: { value } });
const writes = <T extends { route: string }>(sent: T[]) => sent.filter((s) => !s.route.startsWith("GET "));

describe("the settings of a repository", () => {
  it("changes the default branch and archives, naming the version read", async () => {
    const sent = await open({ [`PATCH ${base}`]: ok(repository({ default_branch: "trunk" })) });
    type("Default branch", "trunk");
    press("Save changes");
    expect(await screen.findByText("The default branch was changed.")).toBeTruthy();
    expect(writes(sent)[0]?.body).toEqual({ default_branch: "trunk" });
    expect(writes(sent)[0]?.headers.get("If-Match")).toBe('"v1"');
    await screen.findByLabelText("Rules of branches and tags");
    press("Archive it");
    expect(await screen.findByText("It is archived.")).toBeTruthy();
    expect(writes(sent)[1]?.body).toEqual({ archived: true });
  });

  it("says what a change refused because someone else changed it first", async () => {
    await open({ [`PATCH ${base}`]: problem(412, "precondition_failed") });
    type("Default branch", "trunk");
    press("Save changes");
    expect(await screen.findByText("The repository was changed meanwhile")).toBeTruthy();
  });

  it("goes to the new name after a rename, and refuses a name the server would", async () => {
    await open({
      [`PATCH ${base}`]: ok(repository({ name: "billing" })),
      [`GET ${org}/git/repositories/billing`]: ok(repository({ name: "billing" }), '"v2"'),
    });
    type("Name", "bad name");
    expect(screen.getByText(/Start with a letter or a digit/)).toBeTruthy();
    type("Name", "billing");
    press("Save changes");
    await waitFor(() => expect(window.location.pathname).toBe("/repositories/billing"));
  });

  it("asks before a repository is made public", async () => {
    const sent = await open({ [`PUT ${base}/visibility`]: ok(repository({ visibility: "public" })) });
    type("Visibility", "public");
    press("Change visibility");
    expect(writes(sent)).toHaveLength(0);
    press("Cancel");
    press("Change visibility");
    press("Make it public");
    expect(await screen.findByText("It is now public.")).toBeTruthy();
    expect(writes(sent)[0]?.body).toEqual({ visibility: "public" });
  });

  it("releases an old name", async () => {
    const sent = await open({ [`POST ${base}/release-old-name`]: ok(repository()) });
    type("Old name", "pay");
    press("Release the name");
    expect(await screen.findByText("pay was released.")).toBeTruthy();
    expect(writes(sent)[0]?.body).toEqual({ name: "pay" });
  });

  it("moves it to the trash only once its name is typed", async () => {
    const sent = await open({ [`DELETE ${base}`]: ok(repository()) });
    press("Move to the trash");
    const yes = () => screen.getByText("Move to the trash", { selector: ".confirm button" });
    expect(yes().closest("button")?.disabled).toBe(true);
    type("Type payments to confirm", "payments");
    fireEvent.click(yes());
    await waitFor(() => expect(window.location.pathname).toBe("/repositories"));
    expect(writes(sent)[0]?.route).toBe(`DELETE ${base}`);
  });
});

describe("protected branches and tags", () => {
  it("shows the repository's and the Organization's rules; only its own are changed", async () => {
    await open();
    const rows = screen.getByLabelText("Rules of branches and tags").querySelectorAll("li");
    expect(rows).toHaveLength(2);
    expect(rows[0]?.textContent).toContain("no direct push, no force push, no delete");
    expect(rows[1]?.textContent).toContain("Organization");
    expect(rows[1]?.querySelector("button")).toBeNull();
  });

  it("adds, changes and removes a rule", async () => {
    const sent = await open({
      [`POST ${base}/ref-rules`]: { status: 201, body: rule() },
      [`PUT ${base}/ref-rules/r1`]: ok(rule()),
      [`DELETE ${base}/ref-rules/r1`]: ok(rule()),
    });
    type("Which", "tags");
    type("Name or pattern", "v*");
    press("Add the rule");
    expect(await screen.findByText("The rule for refs/tags/v* was saved.")).toBeTruthy();
    expect(writes(sent)[0]?.body).toMatchObject({
      pattern: "refs/tags/v*",
      allow_force: false,
      allow_create: true,
      bypass: [],
      bypass_reason: "",
    });
    await screen.findByLabelText("Rules of branches and tags");
    fireEvent.click(await screen.findByLabelText("Change the rule for refs/heads/main"));
    fireEvent.click(screen.getAllByLabelText("It may be forced")[0] as HTMLElement);
    press("Save the rule");
    expect(await screen.findByText("The rule for refs/heads/main was saved.")).toBeTruthy();
    expect(writes(sent)[1]?.body).toMatchObject({ pattern: "refs/heads/main", allow_force: true });
    await screen.findByLabelText("Rules of branches and tags");
    fireEvent.click(await screen.findByLabelText("Remove the rule for refs/heads/main"));
    press("Remove the rule");
    expect(await screen.findByText("The rule for refs/heads/main was removed.")).toBeTruthy();
  });
});

describe("what reaches a repository", () => {
  it("lists only the deploy keys that reach it, and its mirrors with their state", async () => {
    const sent = await open({
      [`GET ${base}/mirrors?limit=50`]: ok({
        items: [mirror({ attempts: 2, last_result: "push_refused", state: "due" })],
      }),
      [`POST ${base}/mirrors/m1/sync`]: ok(mirror()),
      [`DELETE ${base}/mirrors/m1`]: ok(mirror()),
    });
    const keys = await screen.findByLabelText("Deploy keys of this repository");
    expect(keys.querySelectorAll("li")).toHaveLength(1);
    const mirrors = await screen.findByLabelText("Mirrors of this repository");
    expect(mirrors.textContent).toContain("2 failed in a row");
    press("Push now");
    expect(await screen.findByText(/A push to .* was asked for/)).toBeTruthy();
    fireEvent.click(await screen.findByLabelText("Remove the mirror to https://mirror.example.com/payments.git"));
    press("Remove the mirror");
    expect(await screen.findByText(/The mirror to .* was removed/)).toBeTruthy();
    expect(writes(sent)).toHaveLength(2);
  });
});

describe("a mirror that is off, and nothing that reaches it", () => {
  it("says it is off with when it last pushed, offers no push, and says there is no deploy key", async () => {
    await open({
      [`GET ${org}/deploy-keys`]: ok({ keys: [] }),
      [`GET ${base}/mirrors?limit=50`]: ok({
        items: [
          mirror({ enabled: false, last_success_at: "2026-03-01T10:00:00Z" }),
          mirror({ id: "m2", url: "https://other.example.com/p.git", state: "no_pool" }),
        ],
      }),
    });
    const mirrors = await screen.findByLabelText("Mirrors of this repository");
    expect(mirrors.textContent).toContain("Off");
    expect(mirrors.textContent).toContain("Last pushed");
    expect(mirrors.textContent).toContain("Its Station pool is gone");
    expect(mirrors.querySelectorAll("li")[0]?.textContent).not.toContain("Push now");
    expect(await screen.findByText("No deploy key reaches this repository.")).toBeTruthy();
  });
});

describe("the trash", () => {
  const item = { id: repoId, name: "old", trashed_at: "2026-03-01T10:00:00Z", etag: '"t1"' };
  const list = `GET ${org}/git/trash?limit=50`;

  async function trash(extra: Readonly<Record<string, Reply>>) {
    window.history.replaceState(null, "", "/repositories?view=trash");
    const sent = fakeServer({ ...asMember, [list]: ok({ items: [item] }), ...extra });
    await memberSession.read();
    render(<RepositoriesList />);
    return sent;
  }

  it("restores under the same or another name", async () => {
    const sent = await trash({
      [`POST ${org}/git/trash/${repoId}/restore`]: ok(repository({ name: "older" })),
    });
    fireEvent.click(await screen.findByLabelText("Restore old"));
    type("Name to restore it under", "older");
    answerFrom(list, ok({ items: [] }));
    press("Restore it");
    expect(await screen.findByText("older was restored, and is private.")).toBeTruthy();
    expect(await screen.findByText("The trash is empty")).toBeTruthy();
    expect(writes(sent)[0]?.headers.get("If-Match")).toBe('"t1"');
    expect(writes(sent)[0]?.body).toEqual({ name: "older" });
  });

  it("removes for good only once the name is typed", async () => {
    const sent = await trash({ [`POST ${org}/git/trash/${repoId}/purge`]: none });
    fireEvent.click(await screen.findByLabelText("Remove for good: old"));
    type("Type old to confirm", "old");
    fireEvent.click(screen.getByText("Remove for good", { selector: ".confirm button" }));
    expect(await screen.findByText("old was removed for good.")).toBeTruthy();
    expect(writes(sent)[0]?.body).toEqual({ confirm: "old" });
  });
});
