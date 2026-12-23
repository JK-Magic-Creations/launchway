import { act, cleanup, fireEvent, render, screen } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";
import { memberSession } from "../access/memberSession.ts";
import { ApiError } from "../api/http.ts";
import { fakeServer, problem, type Reply } from "../api/testing.server.ts";
import { Params } from "../app/router.ts";
import { warnBeforeLeaving } from "../kit/Link.tsx";
import { asMember, memberMe } from "../pages/testing.member.ts";
import { ServerPipeline } from "./ServerPipeline.tsx";
import { commitWords, isConflict, serverSaving } from "./saving.ts";

afterEach(() => {
  cleanup();
  warnBeforeLeaving(null);
  vi.useRealTimers();
});

const org = "/v1/organizations/acme";
const repo = `${org}/git/repositories/payments`;
const file = "on:\n  push: {}\nsteps:\n  - name: build\n    image: registry.example.com/go:1\n    run: make build\n";
const ok = (body: unknown, status = 200): Reply => ({ status, body });
const blob = ok({ content: file, id: "b".repeat(40), commit: "a".repeat(40), kind: "file", size: file.length });
const pipeline = (extra: object = {}) => ({
  id: "0190a1b2-c3d4-7e5f-8a9b-0c1d2e3f4a70",
  name: "payments",
  default_branch: "main",
  definition_path: ".launchway/pipeline.yaml",
  repository_id: "0190a1b2-c3d4-7e5f-8a9b-0c1d2e3f4a71",
  repository_url: "https://git.example.com/acme/payments.git",
  archived: false,
  ...extra,
});
const made = (extra: object = {}) =>
  ok({ commit: "c".repeat(40), branch: "main", base_moved: false, repeated: false, ...extra }, 201);
const flight = (extra: object) => ({
  id: "0190a1b2-c3d4-7e5f-8a9b-0c1d2e3f4a72",
  number: 3,
  status: "queued",
  ref: "main",
  trigger: "push",
  started_by: { kind: "person" },
  created_at: "2026-01-02T03:04:05Z",
  ...extra,
});
const flights = `GET ${org}/pipelines/payments/flights?limit=20`;
const commits = `PUT ${repo}/commits`;
const refs = (kind: string, q: string) => `GET ${repo}/refs?kind=${kind}&limit=100&q=${q}`;

async function open(routes: Readonly<Record<string, Reply | readonly Reply[]>>, query = "?view=file") {
  const sent = fakeServer({
    ...asMember,
    [`POST ${org}/pipelines/validate`]: ok({ valid: true, problems: [] }),
    [`GET ${org}/pipelines/payments`]: ok(pipeline()),
    [`GET ${org}/pipelines/payments/flights?limit=25`]: ok({ items: [] }),
    [`GET ${repo}/blob?ref=main&path=.launchway%2Fpipeline.yaml`]: blob,
    ...routes,
  });
  await memberSession.read();
  window.history.replaceState(null, "", `/pipelines/payments${query}`);
  render(
    <Params value={{ pipeline: "payments" }}>
      <ServerPipeline />
    </Params>,
  );
  return sent;
}

const press = async (name: string) => fireEvent.click(await screen.findByRole("button", { name }, { timeout: 3000 }));

/** Changes the file and saves it on the branch. */
async function save() {
  const box = (await screen.findByLabelText("The file", {}, { timeout: 3000 })) as HTMLTextAreaElement;
  fireEvent.change(box, { target: { value: box.value.replace("make build", "make all") } });
  await press("Save…");
  fireEvent.change(screen.getByLabelText("Where to commit"), { target: { value: "same" } });
  vi.useFakeTimers({ shouldAdvanceTime: true });
  await press("Commit");
}

/** Lets the page look for the run as many times as it does. */
async function wait() {
  await screen.findByText("Saved");
  for (let i = 0; i < 20; i += 1) {
    await act(() => vi.advanceTimersByTimeAsync(1600));
  }
}

describe("after a save", () => {
  it("links to the commit and to the run it started", async () => {
    await open({
      [commits]: made({ base_moved: true }),
      [flights]: ok({ items: [flight({ commit: "c".repeat(40) })] }),
    });
    await save();
    expect(await screen.findByRole("link", { name: "run #3" })).toBeTruthy();
    expect(screen.getByRole("link", { name: /^ccccccc/ }).getAttribute("href")).toContain("tab=commits");
    expect(screen.getByText(/your commit went on top/)).toBeTruthy();
  });

  it("says that the file asked for no run, once the run has read it", async () => {
    const skipped = flight({ commit: "c".repeat(40), status: "canceled", cause: "not_triggered" });
    await open({ [commits]: made(), [flights]: [ok({ items: [flight({})] }), ok({ items: [skipped] })] });
    await save();
    await wait();
    expect(screen.getByText(/does not ask for a push to/)).toBeTruthy();
  });

  it("says why none started, from the trail", async () => {
    const entry = {
      kind: "pipelines.trigger_decided",
      recorded_at: new Date(Date.now() + 1000).toISOString(),
      facts: [
        { name: "ref", value: "main" },
        { name: "reason", value: "pusher_may_not_run: the pusher does not hold pipelines.run" },
      ],
    };
    const trail = `GET ${org}/audit-trail?target=${pipeline().id}&limit=20`;
    await open({ [commits]: made(), [flights]: ok({ items: [] }), [trail]: ok({ items: [entry] }) });
    await save();
    expect(await screen.findByText(/Looking for the run/)).toBeTruthy();
    await wait();
    expect(screen.getByText("No run started: the pusher does not hold pipelines.run.")).toBeTruthy();
  });

  it("says that none started where the trail does not tell", async () => {
    await open({ [commits]: made(), [flights]: problem(403, "forbidden") });
    await save();
    await wait();
    expect(screen.getByText(/No run has started/)).toBeTruthy();
  });

  it("shows the new branch, with its pull request or why there is none", async () => {
    const branch = "pipeline/payments-1";
    await open({
      [commits]: made({ branch, pull_request: { problem: "The pull request was not opened." } }),
      [refs("branch", "pipeline%2Fpayments-1")]: ok({ items: [{ name: branch }] }),
      [`GET ${repo}/blob?ref=pipeline%2Fpayments-1&path=.launchway%2Fpipeline.yaml`]: blob,
      [flights]: ok({ items: [flight({ ref: branch, commit: "c".repeat(40) })] }),
    });
    await save();
    expect(await screen.findByText("The pull request was not opened.")).toBeTruthy();
    expect(window.location.search).toContain("ref=pipeline%2Fpayments-1");
    expect(window.location.search).toContain("view=file");
  });

  it("starts no run of an archived pipeline", async () => {
    await open({ [`GET ${org}/pipelines/payments`]: ok(pipeline({ archived: true })), [commits]: made() });
    await save();
    expect(await screen.findByText(/No run starts: this pipeline is archived/)).toBeTruthy();
  });

  it("reads the repository's file again for a person who takes theirs", async () => {
    const sent = await open({
      [commits]: {
        status: 409,
        body: {
          ...(problem(409, "conflict").body as object),
          violations: [{ pointer: "/changes/0", message: "changed" }],
        },
      },
    });
    await save();
    await press("Take theirs and drop mine");
    const box = (await screen.findByLabelText("The file", {}, { timeout: 3000 })) as HTMLTextAreaElement;
    expect(box.value).toContain("make build");
    expect(sent.filter((r) => r.route.includes("/blob?")).length).toBeGreaterThan(2);
  });

  it("makes saving the main action while there are changes, and the start a plain one", async () => {
    await open({ [`GET ${org}/pipelines/payments`]: ok(pipeline({ can: { run: true } })) });
    const start = await screen.findByRole("button", { name: "Start a run at main" }, { timeout: 3000 });
    expect(start.className).toContain("primary");
    const box = (await screen.findByLabelText("The file", {}, { timeout: 3000 })) as HTMLTextAreaElement;
    fireEvent.change(box, { target: { value: box.value.replace("make build", "make all") } });
    expect(start.className).toContain("secondary");
    await press("Discard");
    expect(start.className).toContain("primary");
  });

  it("offers a Viewer no way to save", async () => {
    await open({
      "GET /v1/access/member/me": ok({ ...memberMe, role: "viewer" }),
      [`GET ${repo}/blob?ref=v1&path=.launchway%2Fpipeline.yaml`]: blob,
    });
    const box = (await screen.findByLabelText("The file", {}, { timeout: 3000 })) as HTMLTextAreaElement;
    expect(box.readOnly).toBe(true);
    // Even a change that reached the box some other way is offered no save.
    fireEvent.change(box, { target: { value: box.value.replace("make build", "make all") } });
    expect(screen.queryByRole("button", { name: "Save…" })).toBeNull();
  });

  it("does not save to a tag", async () => {
    await open(
      {
        [refs("branch", "v1")]: ok({ items: [] }),
        [refs("tag", "v1")]: ok({ items: [{ name: "v1" }] }),
        [`GET ${repo}/blob?ref=v1&path=.launchway%2Fpipeline.yaml`]: blob,
      },
      "?ref=v1&view=file",
    );
    expect(await screen.findByText(/nothing can be committed to a tag/, {}, { timeout: 3000 })).toBeTruthy();
  });
});

describe("what saving reads", () => {
  const refused = (status: number | null) =>
    new ApiError({
      kind: "failed",
      status,
      code: null,
      detail: null,
      requestId: null,
      violations: [],
      retryAfter: null,
    });

  it("has words for a server that could not finish, and leaves the rest to the general ones", () => {
    expect(commitWords(refused(503), true)?.title).toBe("The server could not finish");
    expect(commitWords(refused(500), true)).toBeUndefined();
    expect(commitWords(refused(422), false)?.advice).not.toContain("protected");
    expect(isConflict(refused(409))).toBe(false);
    expect(isConflict("no")).toBe(false);
  });

  it("reads a file with no text as empty", async () => {
    fakeServer({ [`GET ${repo}/blob?ref=main&path=a`]: ok({ id: "1", commit: "2" }) });
    expect(await serverSaving("acme", "payments").read("main", "a")).toEqual({ content: "", blob: "1", commit: "2" });
  });

  it("answers no file for one that is not there, and no head for a branch that is not there", async () => {
    fakeServer({
      [`GET ${repo}/blob?ref=main&path=a`]: [problem(404, "not_found"), problem(403, "forbidden")],
      [`GET ${repo}/refs?kind=branch&q=main&limit=100`]: ok({ items: [{ name: "maintenance", tip: { id: "x" } }] }),
    });
    const saving = serverSaving("acme", "payments");
    expect(await saving.read("main", "a")).toBeNull();
    await expect(saving.read("main", "a")).rejects.toThrow();
    expect(await saving.head("main")).toBeUndefined();
  });
});
