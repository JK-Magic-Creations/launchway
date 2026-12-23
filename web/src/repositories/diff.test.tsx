import { cleanup, fireEvent, render, screen, within } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";
import { memberSession } from "../access/memberSession.ts";
import { fakeServer, problem, type Reply } from "../api/testing.server.ts";
import { Params } from "../app/router.ts";
import { asMember } from "../pages/testing.member.ts";
import { DiffTable } from "./DiffTable.tsx";
import { pairsOf, rowsOf } from "./diff.ts";
import { ServerRepository } from "./ServerRepository.tsx";

afterEach(() => {
  vi.unstubAllGlobals();
  cleanup();
  window.history.replaceState(null, "", "/");
});

const base = "/v1/organizations/acme/git/repositories/payments";
const sha = (n: number) => `${n}`.repeat(40);
const ok = (body: unknown): Reply => ({ status: 200, body });
const patch =
  "diff --git a/a.go b/a.go\n--- a/a.go\n+++ b/a.go\n@@ -1,3 +1,3 @@\n one\n-two\n-old\n+new\n three\n\\ No newline\n";
const change = (path: string, extra: object = {}) => ({
  path,
  status: "M",
  additions: 1,
  deletions: 2,
  binary: false,
  ...extra,
});
const commit = (files: object[], parents = [sha(2)], extra: object = {}) => ({
  id: sha(1),
  subject: "Fix the retry",
  author: "Ann",
  authored_at: "2026-03-01T10:00:00Z",
  committer: "Ann",
  committed_at: "2026-03-01T10:00:00Z",
  parents,
  message: "Fix the retry",
  signature: { present: false },
  files,
  files_truncated: false,
  additions: 1,
  deletions: 2,
  ...extra,
});
const comparison = (extra: object = {}) => ({
  base: sha(2),
  head: sha(1),
  merge_base: sha(2),
  ahead: 1,
  behind: 2,
  counts_bounded: false,
  commits: [{ id: sha(1), subject: "Fix the retry", author: "Ann", authored_at: "2026-03-01T10:00:00Z", parents: [] }],
  commits_truncated: false,
  files: [change("a.go")],
  files_truncated: false,
  additions: 1,
  deletions: 2,
  ...extra,
});
const repository = {
  id: "0190a1b2-c3d4-7e5f-8a9b-0c1d2e3f4a90",
  name: "payments",
  visibility: "private",
  default_branch: "main",
  git_server: "0190a1b2-c3d4-7e5f-8a9b-0c1d2e3f4a91",
  archived: false,
  created_at: "2026-01-02T00:00:00Z",
  updated_at: "2026-01-02T00:00:00Z",
};
const ownPatch = (path: string) => `GET ${base}/commits/${sha(1)}?path=${path}`;
const patchOf = (path: string) => `GET ${base}/compare?base=${sha(2)}&head=${sha(1)}&path=${path}`;

async function open(address: string, routes: Readonly<Record<string, Reply>>) {
  window.history.replaceState(null, "", address);
  const sent = fakeServer({
    ...asMember,
    [`GET ${base}`]: ok(repository),
    [`GET ${base}/refs?kind=branch&limit=100`]: ok({ items: [{ name: "main", is_default: true }] }),
    ...routes,
  });
  await memberSession.read();
  render(
    <Params value={{ repository: "payments" }}>
      <ServerRepository />
    </Params>,
  );
  return sent;
}

describe("a patch", () => {
  it("is read as numbered rows, and set side by side", () => {
    const rows = rowsOf(patch);
    expect(rows.map((r) => [r.kind, r.before, r.after])).toEqual([
      ["hunk", undefined, undefined],
      ["same", 1, 1],
      ["del", 2, undefined],
      ["del", 3, undefined],
      ["add", undefined, 2],
      ["same", 4, 3],
    ]);
    const pairs = pairsOf(rowsOf("@@ -1 +1 @@\n-a\n+b\n-c\n"));
    expect(pairs.slice(1).map((p) => (p.hunk === undefined ? [p.before?.text, p.after?.text] : []))).toEqual([
      ["a", "b"],
      ["c", undefined],
    ]);
  });

  it("is drawn a piece at a time, and says when no line changed", () => {
    const long = `@@ -0,0 +1,1200 @@\n${"+x\n".repeat(1200)}`;
    const { container } = render(<DiffTable path="a" patch={long} mode="unified" />);
    expect(container.querySelectorAll("tbody tr")).toHaveLength(500);
    fireEvent.click(screen.getByText("Show more of a"));
    expect(container.querySelectorAll("tbody tr")).toHaveLength(1000);
    cleanup();
    render(<DiffTable path="a" patch="" mode="split" />);
    expect(screen.getByText(/No line of this file changed/)).toBeTruthy();
  });
});

describe("a commit's page", () => {
  const at = `/repositories/payments?tab=commits&commit=${sha(1)}`;
  const read = `GET ${base}/commits/${sha(1)}`;

  it("shows each file's change, unified or side by side, the large ones when asked", async () => {
    const files = [
      change("a.go"),
      change("logo.png", { binary: true }),
      change("big.go", { additions: 900, old_path: "was.go", status: "R" }),
      change("gone.go", { status: "D" }),
    ];
    await open(at, {
      [read]: ok(commit(files)),
      [ownPatch("a.go")]: ok(
        commit(files, [sha(2)], { patch: { path: "a.go", binary: false, truncated: true, text: patch } }),
      ),
      [ownPatch("big.go")]: problem(500, "internal"),
      [ownPatch("gone.go")]: ok(
        commit(files, [sha(2)], { patch: { path: "gone.go", binary: true, truncated: false } }),
      ),
    });
    const table = await screen.findByRole("table", { name: "Changes to a.go" });
    expect(table.textContent).toContain("Added: new");
    expect(screen.getByText(/only its beginning is shown/)).toBeTruthy();
    fireEvent.click(screen.getByRole("button", { name: "Side by side" }));
    expect(within(screen.getByRole("table", { name: "Changes to a.go" })).getByText("After")).toBeTruthy();
    expect(screen.queryByRole("button", { name: /changes to logo.png/ })).toBeNull();
    expect(screen.queryByRole("link", { name: "View file gone.go" })).toBeNull();
    fireEvent.click(screen.getByRole("button", { name: "Show the changes to big.go" }));
    expect(await screen.findByRole("alert")).toBeTruthy();
    fireEvent.click(screen.getByRole("button", { name: "Show the changes to gone.go" }));
    expect(await screen.findByText(/A binary file: there is no text/)).toBeTruthy();
    fireEvent.click(screen.getByRole("button", { name: "Hide the changes to a.go" }));
    expect(screen.queryByRole("table", { name: "Changes to a.go" })).toBeNull();
  });

  it("shows the change of a first commit, which has no parent", async () => {
    const files = [change("a.go", { status: "A" })];
    await open(at, {
      [read]: ok(commit(files, [], { files_truncated: true })),
      [ownPatch("a.go")]: ok(
        commit(files, [], { patch: { path: "a.go", binary: false, truncated: false, text: patch } }),
      ),
    });
    expect(await screen.findByRole("table", { name: "Changes to a.go" })).toBeTruthy();
    expect(screen.getByText(/the server lists the first 1/)).toBeTruthy();
  });
});

describe("comparing two refs", () => {
  it("asks for what to compare, and offers both choices", async () => {
    await open("/repositories/payments?tab=compare", {});
    expect(await screen.findByText("Choose what to compare")).toBeTruthy();
    expect(screen.getByRole("button", { name: "Base: main" })).toBeTruthy();
    expect(screen.getByRole("button", { name: "Compare: Choose one" })).toBeTruthy();
  });

  it("chooses either side from the branches, keeping the other", async () => {
    const branch = {
      name: "topic",
      kind: "branch",
      is_default: false,
      tip: comparison().commits[0],
      ahead: 1,
      behind: 0,
    };
    await open("/repositories/payments?tab=compare", {
      [`GET ${base}/refs?kind=branch&limit=50`]: ok({ items: [branch] }),
    });
    for (const [side, to] of [
      ["Compare: Choose one", "/repositories/payments?tab=compare&base=main&head=topic"],
      ["Base: main", "/repositories/payments?tab=compare&base=topic"],
    ] as const) {
      fireEvent.click(await screen.findByRole("button", { name: side }));
      const list = await screen.findByRole("list", { name: "Branches to open" });
      expect(within(list).getByRole("link", { name: "topic" }).getAttribute("href")).toBe(to);
      fireEvent.click(screen.getByRole("button", { name: side }));
    }
  });

  it("says how far apart they are, with the commits and the changes", async () => {
    await open("/repositories/payments?tab=compare&head=topic", {
      [`GET ${base}/compare?base=main&head=topic`]: ok(comparison({ counts_bounded: true, commits_truncated: true })),
      [patchOf("a.go")]: ok(comparison({ patch: { path: "a.go", binary: false, truncated: false, text: patch } })),
    });
    expect((await screen.findByText(/ahead of and/)).textContent).toContain(
      "is at least 1 commit ahead of and at least 2 commits behind main",
    );
    expect(screen.getByText("There are more commits than are listed.")).toBeTruthy();
    expect(screen.getByRole("link", { name: "Swap the two" }).getAttribute("href")).toBe(
      "/repositories/payments?tab=compare&base=topic&head=main",
    );
    expect(await screen.findByRole("table", { name: "Changes to a.go" })).toBeTruthy();
  });

  it("says when the two share nothing and nothing differs, and why it could not be read", async () => {
    await open("/repositories/payments?tab=compare&base=a&head=b", {
      [`GET ${base}/compare?base=a&head=b`]: ok(comparison({ merge_base: undefined, commits: [], files: [] })),
    });
    expect(await screen.findByText("The two share no history.")).toBeTruthy();
    expect(screen.getByText("No file changed.")).toBeTruthy();
    cleanup();
    await open("/repositories/payments?tab=compare&head=nope", {
      [`GET ${base}/compare?base=main&head=nope`]: problem(404, "not_found"),
    });
    expect(await screen.findByRole("alert")).toBeTruthy();
  });
});
