import { act, cleanup, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";
import { memberSession } from "../access/memberSession.ts";
import { fakeServer, problem, type Reply } from "../api/testing.server.ts";
import { Params } from "../app/router.ts";
import { warnBeforeLeaving } from "../kit/Link.tsx";
import { asMember, memberMe } from "../pages/testing.member.ts";
import { viewAddress, viewOf } from "./addresses.ts";
import { openedBy, pullState } from "./pulls.ts";
import { ServerRepository } from "./ServerRepository.tsx";

afterEach(() => {
  cleanup();
  warnBeforeLeaving(null);
  window.history.replaceState(null, "", "/");
});

const org = "/v1/organizations/acme";
const base = `${org}/git/repositories/payments`;
const sha = (c: string) => c.repeat(40);
const ok = (body: unknown, status = 200, etag?: string): Reply => ({
  status,
  body,
  ...(etag === undefined ? {} : { etag }),
});
const repository = (extra: object = {}) => ({
  id: "0190a1b2-c3d4-7e5f-8a9b-0c1d2e3f4a70",
  name: "payments",
  visibility: "private",
  default_branch: "main",
  archived: false,
  created_at: "2026-01-01T00:00:00Z",
  updated_at: "2026-01-02T00:00:00Z",
  ...extra,
});
const pull = (extra: object = {}) => ({
  id: "0190a1b2-c3d4-7e5f-8a9b-0c1d2e3f4a80",
  number: 4,
  title: "Retry twice",
  body: "Why: the **bank** drops calls.",
  state: "open",
  draft: false,
  source_branch: "retry",
  target_branch: "main",
  head: sha("b"),
  base: sha("a"),
  merge_base: sha("a"),
  author: memberMe.member,
  author_kind: "person",
  revisions: 1,
  created_at: "2026-03-01T10:00:00Z",
  updated_at: "2026-03-01T10:00:00Z",
  ...extra,
});
const commit = {
  id: sha("b"),
  subject: "Retry twice",
  author: "Ann",
  authored_at: "2026-03-01T10:00:00Z",
  committer: "Ann",
  committed_at: "2026-03-01T10:00:00Z",
  parents: [sha("a")],
};
const changed = { path: "src/a.go", status: "M", additions: 2, deletions: 1, binary: false, owners: ["team"] };
const changes = (extra: object = {}) => ({
  base: sha("a"),
  head: sha("b"),
  merge_base: sha("a"),
  ahead: 1,
  behind: 2,
  counts_bounded: false,
  commits: [commit],
  commits_truncated: false,
  files: [changed],
  files_truncated: false,
  additions: 2,
  deletions: 1,
  owners: { file: "OWNERS", present: true, complete: true, problems: [], all: ["team"] },
  ...extra,
});
const list = `GET ${base}/pulls?state=open&limit=30`;
const one = `GET ${base}/pulls/4`;
const files = `GET ${base}/pulls/4/files`;
const refs = (q: string) => `GET ${base}/refs?kind=branch&limit=100&q=${q}`;
const branch = (name: string) => ({
  name,
  kind: "branch",
  is_default: name === "main",
  annotated: false,
  ahead: 0,
  behind: 0,
  counts_bounded: false,
  tip: { id: sha("a"), subject: "s", author: "Ann", authored_at: "2026-03-01T10:00:00Z" },
});
const compare = (extra: object = {}) =>
  ok({
    base: sha("a"),
    head: sha("b"),
    ahead: 1,
    behind: 0,
    counts_bounded: false,
    commits: [commit],
    commits_truncated: false,
    files: [changed],
    files_truncated: false,
    additions: 2,
    deletions: 1,
    ...extra,
  });

async function open(address: string, routes: Readonly<Record<string, Reply | readonly Reply[]>> = {}, role = "owner") {
  window.history.replaceState(null, "", address);
  const sent = fakeServer({
    ...asMember,
    "GET /v1/access/member/me": ok({ ...memberMe, role }),
    [`GET ${base}`]: ok(repository()),
    [`GET ${base}/refs?kind=branch&limit=1`]: ok({ items: [branch("main")] }),
    [`GET ${base}/tree?last_commits=true`]: ok({
      commit: sha("a"),
      id: sha("c"),
      path: "",
      entries: [],
      truncated: false,
      last_bounded: false,
    }),
    [one]: ok(pull(), 200, '"v1"'),
    [files]: ok(changes()),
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

const press = async (name: string | RegExp) =>
  fireEvent.click(await screen.findByRole("button", { name }, { timeout: 3000 }));
const type = (label: string, value: string) => fireEvent.change(screen.getByLabelText(label), { target: { value } });

describe("the address and the words", () => {
  it("writes and reads a pull request's address, and drops a number that is none", () => {
    expect(viewAddress("a", { tab: "pulls", pull: "4", show: "files" })).toBe(
      "/repositories/a?tab=pulls&pull=4&show=files",
    );
    expect(viewOf(new URLSearchParams("tab=pulls&pull=../x&show=nope&do=fly&which=mine"))).toEqual({
      tab: "pulls",
      which: "mine",
    });
  });

  it("names each state and who opened it", () => {
    expect(pullState({ state: "queued", draft: false }).words).toBe("In the merge queue");
    expect(pullState({ state: "open", draft: true }).words).toBe("Draft");
    expect(pullState({ state: "merged", draft: false }).words).toBe("Merged");
    expect(openedBy({ author: "x", author_kind: "agent" }, "me")).toBe("an agent");
    expect(openedBy({ author: "x", author_kind: "person" }, "me")).toBe("another person");
  });
});

describe("the list", () => {
  it("lists the open ones with drafts, filters what was read and reads older ones", async () => {
    await open("/repositories/payments?tab=pulls", {
      [list]: ok({ items: [pull(), pull({ number: 3, title: "Logs", draft: true })], next_cursor: "n" }),
      [`${list}&cursor=n`]: ok({ items: [pull({ number: 1, title: "First" })] }),
    });
    expect(await screen.findByRole("link", { name: /Retry twice #4/ })).toBeTruthy();
    expect(screen.getByText("Draft")).toBeTruthy();
    // "+ New" above is the one way to open one.
    expect(screen.queryByRole("link", { name: "New pull request" })).toBeNull();
    type("Filter by title, number or branch", "logs");
    expect(screen.queryByRole("link", { name: /Retry twice/ })).toBeNull();
    expect(screen.getByRole("note").textContent).toContain("Only the 2");
    type("Filter by title, number or branch", "zzz");
    expect(screen.getByText("No pull request shown matches")).toBeTruthy();
    type("Filter by title, number or branch", "");
    await press("Show older");
    expect(await screen.findByRole("link", { name: /First #1/ })).toBeTruthy();
  });

  it("asks for one's own by author, says an empty list in words and offers a Viewer nothing to open", async () => {
    await open(
      "/repositories/payments?tab=pulls&which=mine",
      { [`GET ${base}/pulls?author=${memberMe.member}&limit=30`]: ok({ items: [] }) },
      "viewer",
    );
    expect(await screen.findByText("You have opened no pull request here")).toBeTruthy();
    expect(screen.queryByRole("link", { name: "New pull request" })).toBeNull();
    expect(screen.queryByRole("button", { name: /New/ })).toBeNull();
  });

  it("says when the list cannot be read", async () => {
    await open("/repositories/payments?tab=pulls&which=merged", {
      [`GET ${base}/pulls?state=merged&limit=30`]: problem(403, "forbidden"),
    });
    expect(await screen.findByText("Your role does not let you read this")).toBeTruthy();
  });
});

describe("one pull request", () => {
  it("shows its words and branches, and changes title and description against the version read", async () => {
    const sent = await open("/repositories/payments?tab=pulls&pull=4", {
      [`PATCH ${base}/pulls/4`]: ok(pull()),
    });
    expect(await screen.findByRole("heading", { name: /Retry twice #4/ })).toBeTruthy();
    expect((await screen.findByText("bank")).tagName).toBe("STRONG");
    await press("Edit title and description");
    type("Title", "Retry three times");
    await press("Save");
    expect(await screen.findByText("Saved.")).toBeTruthy();
    const patch = sent.find((s) => s.route.startsWith("PATCH"));
    expect(patch?.headers.get("If-Match")).toBe('"v1"');
    expect(patch?.body).toEqual({ title: "Retry three times", body: pull().body });
  });

  it("keeps what was written when someone else changed it first", async () => {
    await open("/repositories/payments?tab=pulls&pull=4", {
      [`PATCH ${base}/pulls/4`]: problem(412, "precondition_failed"),
    });
    await press("Edit title and description");
    fireEvent.change(screen.getByRole("textbox", { name: /Description/ }), { target: { value: "Mine" } });
    await press("Save");
    expect(await screen.findByText("Someone else changed this pull request")).toBeTruthy();
    expect((screen.getByRole("textbox", { name: /Description/ }) as HTMLTextAreaElement).value).toBe("Mine");
    await press("Read it again");
    expect(await screen.findByRole("button", { name: "Edit title and description" })).toBeTruthy();
  });

  it("marks a draft ready, closes after asking, and reopens", async () => {
    const sent = await open("/repositories/payments?tab=pulls&pull=4", {
      [one]: [
        ok(pull({ draft: true }), 200, '"v1"'),
        ok(pull(), 200, '"v2"'),
        ok(pull({ state: "closed" }), 200, '"v3"'),
        ok(pull(), 200, '"v4"'),
      ],
      [`PATCH ${base}/pulls/4`]: ok(pull()),
      [`POST ${base}/pulls/4/close`]: ok(pull()),
      [`POST ${base}/pulls/4/reopen`]: ok(pull()),
    });
    await press("Mark ready for review");
    expect(await screen.findByText("It is marked ready for review.")).toBeTruthy();
    await press("Close pull request");
    await press("Keep it open");
    await press("Close pull request");
    await press("Close it");
    expect(await screen.findByText("Closed.")).toBeTruthy();
    await press("Reopen");
    expect(await screen.findByText("Reopened.")).toBeTruthy();
    expect(sent.find((s) => s.route.endsWith("/reopen"))?.headers.get("If-Match")).toBe('"v3"');
    expect(sent.find((s) => s.route.endsWith("/close"))?.headers.get("If-Match")).toBe('"v2"');
  });

  it("offers a Viewer no change, and says a number that is not there", async () => {
    await open("/repositories/payments?tab=pulls&pull=4", {}, "viewer");
    expect(await screen.findByRole("heading", { name: /Retry twice/ })).toBeTruthy();
    expect(screen.queryByRole("button", { name: /Edit|Close|draft/ })).toBeNull();
    cleanup();
    await open("/repositories/payments?tab=pulls&pull=9", { [`GET ${base}/pulls/9`]: problem(404, "not_found") });
    expect(await screen.findByText("This pull request was not found")).toBeTruthy();
  });

  it("lists its commits and reads the patch of each file from the pull request", async () => {
    await open("/repositories/payments?tab=pulls&pull=4&show=commits", {
      [files]: ok(changes({ commits_truncated: true })),
    });
    expect(await screen.findByRole("link", { name: /Retry twice.*Ann/ })).toBeTruthy();
    expect(screen.getByText("There are more commits than are listed.")).toBeTruthy();
    expect(screen.getByText("1 ahead of and 2 behind the target.")).toBeTruthy();
    cleanup();
    await open("/repositories/payments?tab=pulls&pull=4&show=files", {
      [`GET ${base}/pulls/4/diff?path=src%2Fa.go`]: ok({
        path: "src/a.go",
        binary: false,
        truncated: true,
        text: "@@ -1 +1 @@\n-one\n+two\n",
      }),
    });
    expect(await screen.findByText(/larger than the server sends/)).toBeTruthy();
    expect(screen.getByText("1 file, 2 lines added and 1 removed.")).toBeTruthy();
    expect(screen.getByRole("region", { name: "Owners of what changed" }).textContent).toContain("team");
  });

  it("says why when the changes or the owners cannot be read", async () => {
    await open("/repositories/payments?tab=pulls&pull=4&show=files", { [files]: problem(503, "unavailable") });
    expect(await screen.findByRole("alert")).toBeTruthy();
    cleanup();
    const owners = {
      file: "OWNERS",
      present: true,
      complete: false,
      reason: "Too many.",
      problems: [{ line: 1, message: "bad" }],
      all: [],
    };
    await open("/repositories/payments?tab=pulls&pull=4&show=files", { [files]: ok(changes({ owners })) });
    expect(await screen.findByText(/not complete. Too many./)).toBeTruthy();
    expect(screen.getByText("OWNERS, line 1: bad")).toBeTruthy();
  });

  it("shows the runs of its newest commit and no other", async () => {
    const flight = (number: number, extra: object) => ({
      id: `0190a1b2-c3d4-7e5f-8a9b-0c1d2e3f4a9${number}`,
      number,
      status: "succeeded",
      ref: "retry",
      created_at: "2026-03-01T10:00:00Z",
      ...extra,
    });
    await open("/repositories/payments?tab=pulls&pull=4&show=runs", {
      [`GET ${org}/pipelines?limit=100`]: ok({
        items: [
          { name: "build", repository_id: repository().id },
          { name: "other", repository_id: "x" },
        ],
      }),
      [`GET ${org}/pipelines/build/flights?limit=20`]: ok({
        items: [flight(3, { commit: sha("b") }), flight(2, { commit: sha("a") }), flight(4, { status: "queued" })],
      }),
    });
    expect(await screen.findByRole("link", { name: /build, run 3/ })).toBeTruthy();
    expect(screen.getByRole("link", { name: /build, run 4/ })).toBeTruthy();
    expect(screen.queryByRole("link", { name: /run 2/ })).toBeNull();
  });

  it("shows what changed and how the runs stand where nothing is said of it", async () => {
    const many = Array.from({ length: 10 }, (_, i) => ({ ...changed, path: `src/f${i}.go` }));
    const sent = await open("/repositories/payments?tab=pulls&pull=4", {
      [one]: ok(pull({ body: "" }), 200, '"v1"'),
      [files]: ok(changes({ files: [...many, { ...changed, path: "logo.png", binary: true }] })),
      [`GET ${org}/pipelines?limit=100`]: ok({
        items: ["a", "b", "c"].map((name) => ({ name, repository_id: repository().id })),
      }),
      [`GET ${org}/pipelines/a/flights?limit=20`]: ok({
        items: [
          {
            id: "0190a1b2-c3d4-7e5f-8a9b-0c1d2e3f4a91",
            number: 7,
            status: "failed",
            ref: "retry",
            commit: sha("b"),
            created_at: "2026-03-01T10:00:00Z",
          },
        ],
      }),
      [`GET ${org}/pipelines/b/flights?limit=20`]: ok({ items: [] }),
    });
    expect(await screen.findByRole("link", { name: /a, run 7/ })).toBeTruthy();
    expect(await screen.findByText("src/f7.go")).toBeTruthy();
    expect(screen.queryByText("src/f8.go")).toBeNull();
    expect(screen.getByText("And 3 more.")).toBeTruthy();
    expect(screen.getByRole("link", { name: "See the differences" }).getAttribute("href")).toContain("show=files");
    // However many pipelines there are, two are read, so the page keeps within its budget of requests.
    expect(sent.some((s) => s.route.includes("/pipelines/c/"))).toBe(false);
    expect(screen.getByText(/more pipelines than were read/)).toBeTruthy();
  });

  it("says that no pipeline is linked, or that the runs cannot be read", async () => {
    const address = "/repositories/payments?tab=pulls&pull=4&show=runs";
    await open(address, { [`GET ${org}/pipelines?limit=100`]: ok({ items: [], next_cursor: "n" }) });
    expect(await screen.findByText("No pipeline is linked to this repository")).toBeTruthy();
    expect(screen.getByRole("note")).toBeTruthy();
    cleanup();
    await open(address, { [`GET ${org}/pipelines?limit=100`]: problem(403, "forbidden") });
    expect(await screen.findByText("Your role does not let you read this")).toBeTruthy();
  });
});

describe("opening one", () => {
  const address = "/repositories/payments?tab=pulls&do=new&base=main&head=retry";
  const comparing = { [`GET ${base}/compare?base=main&head=retry`]: compare() };

  it("fills the title from the only commit and opens one, with one key for the same words", async () => {
    const post = `POST ${base}/pulls`;
    const sent = await open(address, {
      ...comparing,
      [post]: [problem(503, "unavailable"), ok(pull(), 201)],
      [list]: ok({ items: [] }),
    });
    expect((await screen.findByLabelText("Title")) as HTMLInputElement).toHaveProperty("value", "Retry twice");
    type("Open as", "draft");
    await press("Open pull request");
    expect(await screen.findByRole("alert")).toBeTruthy();
    await press("Open pull request");
    await waitFor(() => expect(window.location.search).toBe("?tab=pulls&pull=4"));
    const keys = sent.filter((s) => s.route === post).map((s) => s.headers.get("Idempotency-Key"));
    expect(new Set(keys).size).toBe(1);
    expect(sent.find((s) => s.route === post)?.body).toEqual({
      title: "Retry twice",
      body: "",
      source_branch: "retry",
      target_branch: "main",
      draft: true,
    });
  });

  it("takes another branch from the pickers and warns before leaving what was written", async () => {
    await open(address, {
      ...comparing,
      [`GET ${base}/refs?kind=branch&limit=50`]: ok({ items: [branch("main"), branch("fix")] }),
    });
    await screen.findByLabelText("Title");
    await press("From: retry");
    expect((await screen.findByRole("link", { name: /fix/ })).getAttribute("href")).toContain("head=fix");
    fireEvent.click(screen.getByRole("button", { name: "From: retry" }));
    await press("Into: main");
    expect((await screen.findByRole("link", { name: /fix/ })).getAttribute("href")).toContain("base=fix");
    type("Title", "Mine");
    type("Description", "Because.");
    const asked: string[] = [];
    vi.stubGlobal("confirm", (words: string) => asked.push(words) === 0);
    fireEvent.click(screen.getByRole("link", { name: "Code" }));
    expect(asked[0]).toContain("not opened yet");
    expect(window.location.search).toContain("do=new");
  });

  it("asks for a branch, and offers nothing for one with nothing new or to a Viewer", async () => {
    await open("/repositories/payments?tab=pulls&do=new");
    expect(await screen.findByText("Choose the branch with your changes")).toBeTruthy();
    cleanup();
    await open(address, { [`GET ${base}/compare?base=main&head=retry`]: compare({ ahead: 0 }) });
    expect(await screen.findByText("There is nothing to propose")).toBeTruthy();
    cleanup();
    await open(address, { [`GET ${base}/compare?base=main&head=retry`]: problem(404, "not_found") });
    expect(await screen.findByRole("alert")).toBeTruthy();
    cleanup();
    await open(address, {}, "viewer");
    expect(await screen.findByText("You cannot open a pull request here")).toBeTruthy();
  });

  it("is offered from the comparison, which carries both branches", async () => {
    await open("/repositories/payments?tab=compare&base=main&head=retry", comparing);
    const link = await screen.findByRole("link", { name: "Open a pull request" });
    expect(link.getAttribute("href")).toBe("/repositories/payments?tab=pulls&base=main&head=retry&do=new");
  });
});

describe("the New menu", () => {
  it("offers a file, a pull request and a pipeline, and closes with Escape and on a choice", async () => {
    await open("/repositories/payments", { [list]: ok({ items: [] }) });
    await press("New");
    expect(screen.getByRole("link", { name: "New file" }).getAttribute("href")).toContain("do=new");
    expect(screen.getByRole("link", { name: "New pipeline" }).getAttribute("href")).toBe(
      "/new-pipeline?repository=payments",
    );
    const button = screen.getByRole("button", { name: "New" });
    button.focus();
    fireEvent.keyDown(button, { key: "Escape" });
    expect(screen.queryByRole("link", { name: "New file" })).toBeNull();
    await press("New");
    fireEvent.pointerDown(document.body);
    expect(screen.queryByRole("link", { name: "New file" })).toBeNull();
    await press("New");
    act(() => {
      fireEvent.click(screen.getByRole("link", { name: "New pull request" }));
    });
    expect(screen.queryByRole("link", { name: "New file" })).toBeNull();
  });
});

describe("changing a file", () => {
  const put = `PUT ${base}/commits`;
  const blob = (content: string, extra: object = {}) =>
    ok({
      commit: sha("a"),
      path: "notes.txt",
      id: sha("d"),
      mode: "100644",
      kind: "file",
      size: content.length,
      binary: false,
      truncated: false,
      encoding: "utf8",
      content,
      ...extra,
    });
  const at = `GET ${base}/blob?path=notes.txt`;
  const made = ok({ commit: sha("e"), branch: "main", base_moved: false, repeated: false }, 201);
  const head = { [`GET ${base}/refs?kind=branch&q=main&limit=100`]: ok({ items: [branch("main")] }) };
  const sentBody = (sent: readonly { route: string; body: unknown }[]) => sent.find((s) => s.route === put)?.body;

  it("offers edit and delete on a text file of a branch, and not on a tag or a binary file", async () => {
    await open("/repositories/payments?file=notes.txt", { [at]: blob("one\n") });
    expect(await screen.findByRole("link", { name: "Edit this file" })).toBeTruthy();
    cleanup();
    await open("/repositories/payments?ref=v1&file=notes.txt", {
      [`GET ${base}/blob?ref=v1&path=notes.txt`]: blob("one\n"),
      [refs("v1")]: ok({ items: [] }),
    });
    expect(await screen.findByText("History of this file")).toBeTruthy();
    expect(screen.queryByRole("link", { name: "Edit this file" })).toBeNull();
    cleanup();
    await open("/repositories/payments?file=notes.txt", { [at]: blob("", { binary: true }) });
    expect(await screen.findByText("History of this file")).toBeTruthy();
    expect(screen.queryByRole("link", { name: "Edit this file" })).toBeNull();
  });

  it("offers the changes on another branch, at its own addresses", async () => {
    await open("/repositories/payments?ref=fix&file=notes.txt", {
      [`GET ${base}/blob?ref=fix&path=notes.txt`]: blob("one\n"),
      [`GET ${base}/refs?kind=branch&limit=100&q=fix`]: ok({ items: [branch("fix")] }),
    });
    const edit = await screen.findByRole("link", { name: "Edit this file" });
    expect(edit.getAttribute("href")).toContain("ref=fix");
    await press("New");
    expect(screen.getByRole("link", { name: "New file" }).getAttribute("href")).toContain("ref=fix");
    const button = screen.getByRole("button", { name: "New" });
    fireEvent.pointerDown(button);
    (document.activeElement as HTMLElement).blur();
    fireEvent.keyDown(document.body, { key: "Escape" });
    expect(screen.getByRole("link", { name: "New file" })).toBeTruthy();
  });

  it("edits a file and keeps its line endings", async () => {
    const sent = await open("/repositories/payments?file=notes.txt&do=edit", {
      ...head,
      [at]: blob("one\r\ntwo\r\n"),
      [put]: made,
    });
    const box = (await screen.findByLabelText("Text of the file")) as HTMLTextAreaElement;
    expect(screen.getByText("Change the text to commit it.")).toBeTruthy();
    fireEvent.change(box, { target: { value: "one\nthree\n" } });
    type("Where to commit", "same");
    await press("Commit the file");
    expect(await screen.findByRole("link", { name: "View the file" })).toBeTruthy();
    expect(sentBody(sent)).toMatchObject({
      branch: "main",
      title: "Change notes.txt",
      changes: [{ action: "update", path: "notes.txt", text: "one\r\nthree\r\n", blob: sha("d") }],
    });
  });

  it("adds a file in the folder looked at", async () => {
    const sent = await open("/repositories/payments?path=docs&do=new", { ...head, [put]: made });
    await screen.findByLabelText("Text of the file");
    type("File name, with its folders", "docs/a.md");
    type("Text of the file", "Hello\n");
    type("Where to commit", "same");
    await press("Commit the file");
    expect(await screen.findByRole("link", { name: "View the file" })).toBeTruthy();
    expect(sentBody(sent)).toMatchObject({ changes: [{ action: "add", path: "docs/a.md", text: "Hello\n" }] });
  });

  it("deletes a file on a new branch with a pull request", async () => {
    const sent = await open("/repositories/payments?file=notes.txt&do=delete", {
      ...head,
      [at]: blob("one\n"),
      [`GET ${base}/blob?ref=main&path=notes.txt`]: blob("one\n"),
      [put]: ok(
        { commit: sha("e"), branch: "change/x", base_moved: false, repeated: false, pull_request: { number: 8 } },
        201,
      ),
    });
    await press("Delete the file");
    expect(await screen.findByRole("link", { name: "open it" })).toBeTruthy();
    expect(screen.getByRole("link", { name: "Back to the folder" })).toBeTruthy();
    expect(sentBody(sent)).toMatchObject({
      changes: [{ action: "delete", path: "notes.txt", blob: sha("d") }],
      pull_request: { target_branch: "main" },
    });
  });

  it("does not delete over a change made meanwhile without being told to", async () => {
    const conflict: Reply = {
      status: 409,
      body: {
        type: "urn:launchway:problem:conflict",
        title: "conflict",
        status: 409,
        code: "conflict",
        request_id: "r",
        violations: [{ pointer: "/changes/0", message: "changed" }],
      },
    };
    await open("/repositories/payments?file=notes.txt&do=delete", {
      ...head,
      [at]: blob("one\n"),
      [`GET ${base}/blob?ref=main&path=notes.txt`]: blob("two\n", { id: sha("f") }),
      [put]: conflict,
    });
    await screen.findByRole("button", { name: "Delete the file" });
    type("Where to commit", "same");
    await press("Delete the file");
    expect(await screen.findByRole("button", { name: "Delete it anyway" })).toBeTruthy();
    await press("Keep the file");
    await waitFor(() => expect(window.location.search).toBe("?file=notes.txt"));
  });

  it("says why a file cannot be changed here", async () => {
    await open("/repositories/payments?file=notes.txt&do=edit", { [at]: blob("a\r\nb\n") });
    expect(await screen.findByText(/mixes line endings/)).toBeTruthy();
    cleanup();
    await open("/repositories/payments?file=notes.txt&do=edit", { [at]: blob("", { binary: true }) });
    expect(await screen.findByText(/Only a whole text file/)).toBeTruthy();
    cleanup();
    await open("/repositories/payments?ref=v1&file=notes.txt&do=edit", { [refs("v1")]: ok({ items: [] }) });
    expect(await screen.findByText(/v1 is not a branch/)).toBeTruthy();
    cleanup();
    await open("/repositories/payments?file=notes.txt&do=edit", { [at]: problem(404, "not_found") });
    expect(await screen.findByText("This file was not found")).toBeTruthy();
    cleanup();
    await open("/repositories/payments?file=notes.txt&do=edit", {}, "viewer");
    expect(await screen.findByText("You cannot change files here")).toBeTruthy();
  });
});
