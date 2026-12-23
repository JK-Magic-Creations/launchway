import { act, cleanup, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { afterEach, describe, expect, it } from "vitest";
import { memberSession } from "../access/memberSession.ts";
import { fakeServer, problem, type Reply } from "../api/testing.server.ts";
import { Params } from "../app/router.ts";
import { asMember, memberMe } from "../pages/testing.member.ts";
import { ServerRun } from "./ServerRun.tsx";

afterEach(cleanup);

const org = "/v1/organizations/acme";
const pid = "0190a1b2-c3d4-7e5f-8a9b-0c1d2e3f4a80";
const fid = "0190a1b2-c3d4-7e5f-8a9b-0c1d2e3f4a90";
const id = (n: number) => `0190a1b2-c3d4-7e5f-8a9b-0c1d2e3f4a${n}`;
const ok = (body: unknown, status = 200): Reply => ({ status, body });

const pipeline = (extra: object = {}) => ({
  id: pid,
  name: "payments",
  default_branch: "main",
  definition_path: ".launchway/pipeline.yaml",
  repository_url: "https://git.example.com/acme/payments.git",
  settings: {},
  archived: false,
  can: { run: true },
  created_at: "2026-01-01T00:00:00Z",
  updated_at: "2026-01-02T00:00:00Z",
  ...extra,
});
const flight = (extra: object = {}) => ({
  id: fid,
  pipeline_id: pid,
  number: 7,
  status: "failed",
  trigger: "push",
  ref: "main",
  commit: "3f2a1b4c".repeat(5),
  started_by: { kind: "person", id: id(60) },
  cancel_requested: false,
  deadline: "2027-01-01T00:00:00Z",
  created_at: "2026-03-01T10:00:00Z",
  finished_at: "2026-03-01T10:02:10Z",
  ...extra,
});
const step = (name: string, status: string, extra: object = {}) => ({
  id: id(70 + name.length),
  step: name,
  attempt: 1,
  status,
  needs: [],
  has_log: false,
  log_bytes: 0,
  log_complete: true,
  artifacts: 0,
  ...extra,
});
const plan = (extra: object = {}) =>
  ok({ rerun_of: { id: fid, number: 7 }, reads_definition: false, runs: ["scan"], taken: [], ...extra });
const running = { status: "running", finished_at: undefined };

async function open(
  extra: object = {},
  routes: Readonly<Record<string, Reply | readonly Reply[]>> = {},
  steps: readonly object[] = [step("test", "succeeded"), step("scan", "failed", { needs: ["test"] })],
  can = true,
) {
  window.history.replaceState(null, "", `/pipelines/payments/runs/7?flight=${fid}`);
  const sent = fakeServer({
    ...asMember,
    [`GET ${org}/pipelines/payments`]: ok(pipeline({ can: { run: can } })),
    [`GET ${org}/flights/${fid}`]: ok(flight(extra)),
    [`GET ${org}/flights/${fid}/steps?limit=200`]: ok({ items: steps }),
    [`GET ${org}/flights/${fid}/artifacts?limit=50`]: ok({ items: [], source: "step output", untrusted: true }),
    ...routes,
  });
  await memberSession.read();
  render(
    <Params value={{ pipeline: "payments", number: "7" }}>
      <ServerRun />
    </Params>,
  );
  await screen.findByRole("heading", { name: "This run" });
  return sent;
}

const press = async (name: string | RegExp) =>
  fireEvent.click(await screen.findByRole("button", { name }, { timeout: 3000 }));
const choose = (label: string, value: string) => fireEvent.change(screen.getByLabelText(label), { target: { value } });
const about = () => screen.getByRole("heading", { name: "This run" }).closest("section") as HTMLElement;

describe("a run of a pull request", () => {
  it("names the pull request, runs again, and offers no new run at a ref nobody can push to", async () => {
    const pull_request = { number: 12, head: "a".repeat(40), into: "main", base: "b".repeat(40) };
    await open({
      trigger: "pull_request",
      ref: "refs/launchway/pull/12/merge",
      ref_kind: "pull_request",
      pull_request,
    });
    expect(within(about()).getByText("#12 into main")).toBeTruthy();
    expect(screen.getByRole("button", { name: "Run again…" })).toBeTruthy();
    expect(screen.queryByRole("button", { name: /^Start a new run/ })).toBeNull();
    expect(screen.queryByText(/refs\/launchway/)).toBeNull();
  });
});

describe("canceling a run", () => {
  const cancel = `POST ${org}/flights/${fid}/cancel`;

  it("asks first, sends the reason, and says it was asked for", async () => {
    const sent = await open(running, {
      [`GET ${org}/flights/${fid}`]: [
        ok(flight(running)),
        ok(flight({ ...running, cancel_requested: true, stopping: true, cancel_reason: "wrong branch" })),
      ],
      [cancel]: ok(flight({ ...running, cancel_requested: true })),
    });
    await press("Cancel run…");
    await screen.findByRole("dialog", { name: "Cancel run 7?" });
    choose("Why (optional)", " wrong branch ");
    await press("Cancel the run");
    expect(await screen.findByText("Cancel asked for.")).toBeTruthy();
    expect(await screen.findByRole("heading", { name: "This run is being stopped" })).toBeTruthy();
    const post = sent.find((s) => s.route === cancel);
    expect(post?.body).toEqual({ reason: "wrong branch" });
    expect(post?.headers.get("Idempotency-Key")).toBeTruthy();
    expect(screen.queryByRole("button", { name: "Cancel run…" })).toBeNull();
    expect(screen.queryByRole("dialog")).toBeNull();
  });

  it("keeps the dialog with the server's words when refused, and can be left", async () => {
    await open(running, { [cancel]: problem(403, "forbidden") });
    await press("Cancel run…");
    await press("Cancel the run");
    expect(await screen.findByRole("alert")).toBeTruthy();
    await press("Keep it running");
    expect(screen.queryByRole("dialog")).toBeNull();
  });

  it("is not offered to a person who may not run the pipeline", async () => {
    await open(running, {}, [], false);
    expect(screen.queryByRole("button", { name: /Cancel run/ })).toBeNull();
  });

  it("is still offered for an open run of an archived pipeline, which starts nothing", async () => {
    await open(running, {
      [`GET ${org}/pipelines/payments`]: ok(pipeline({ archived: true, can: { run: false } })),
    });
    expect(await screen.findByRole("button", { name: "Cancel run…" })).toBeTruthy();
    expect(screen.queryByRole("button", { name: /^Run again/ })).toBeNull();
  });
});

describe("running a run again", () => {
  const planned = `GET ${org}/flights/${fid}/rerun-plan`;
  const rerun = `POST ${org}/flights/${fid}/rerun`;

  it("says what would run and what is taken over, for all, what failed, or from a step", async () => {
    const sent = await open(
      {},
      {
        [`${planned}?failed=true`]: plan({
          taken: [{ step: "test", status: "succeeded", taken_from: { id: fid, number: 7 } }],
          notes: ["test ended with 0 after it was asked to stop"],
          secrets_withheld: "commit_not_on_ref",
        }),
        [planned]: plan({ runs: ["test", "scan"] }),
        [`${planned}?steps=test`]: plan({ reads_definition: true, runs: [] }),
        [rerun]: ok(flight({ id: id(91), number: 8, status: "queued", trigger: "rerun" }), 201),
      },
    );
    await press("Run again…");
    const dialog = await screen.findByRole("dialog", { name: "Run 7 again" });
    const would = await within(dialog).findByRole("region", { name: "What would run" });
    expect(would.textContent).toContain("Runs scan.");
    expect(would.textContent).toContain("Taken over as they ended, with their logs and files: test.");
    expect(would.textContent).toContain("asked to stop");
    expect(would.textContent).toContain("its branch no longer has the commit, or its tag was moved or deleted");
    choose("What to run", "all");
    const says = (words: string) =>
      waitFor(() =>
        expect(within(dialog).getByRole("region", { name: "What would run" }).textContent).toContain(words),
      );
    await says("Runs test, scan.");
    choose("What to run", "from");
    choose("Step", "test");
    await says("the pipeline file is read again");
    await act(async () => {
      fireEvent.click(within(dialog).getByRole("button", { name: "Run again" }));
    });
    expect(sent.find((s) => s.route === rerun)?.body).toEqual({ steps: ["test"] });
    expect(window.location.pathname).toBe("/pipelines/payments/runs/8");
  });

  it("starts from the step whose log is read", async () => {
    await open({}, { [`${planned}?steps=scan`]: plan() });
    await press("Run again from scan");
    expect(await screen.findByRole("region", { name: "What would run" })).toBeTruthy();
    expect((screen.getByLabelText("Step") as HTMLSelectElement).value).toBe("scan");
    await press("Not now");
    expect(screen.queryByRole("dialog")).toBeNull();
  });

  it("shows why the server would not, and does not let it be started", async () => {
    await open({}, { [`${planned}?failed=true`]: problem(409, "conflict") });
    await press("Run again…");
    expect(await screen.findByRole("alert")).toBeTruthy();
    expect((screen.getByRole("button", { name: "Run again" }) as HTMLButtonElement).disabled).toBe(true);
  });

  it("is not offered for a run its file did not want, or one whose commit was not known", async () => {
    await open({ cause: "not_triggered" }, {}, []);
    expect(screen.queryByRole("button", { name: "Run again…" })).toBeNull();
    cleanup();
    await open({ commit: undefined }, {}, []);
    expect(screen.queryByRole("button", { name: "Run again…" })).toBeNull();
  });
});

describe("what a run says of its history", () => {
  it("names who canceled it and why, and the runs it is tied to", async () => {
    await open({
      status: "canceled",
      trigger: "rerun",
      cancel_requested: true,
      cancel_cause: "replaced",
      cause: "replaced",
      cancel_reason: "old",
      cancel_requested_at: "2026-03-01T10:01:00Z",
      canceled_by: { kind: "person", id: memberMe.member },
      rerun_of: { id: id(81), number: 5 },
      reruns: [{ id: id(82), number: 9 }],
      replaced_by: { id: id(83), number: 10 },
      secrets_withheld: "unlinked",
    });
    const card = about();
    expect(within(card).getByRole("link", { name: "Run 5" })).toBeTruthy();
    expect(within(card).getByRole("link", { name: "Run 9" })).toBeTruthy();
    expect(within(card).getByRole("link", { name: "Run 10" }).getAttribute("href")).toContain("/runs/10");
    expect(card.textContent).toContain("A newer push to the branch has a run");
    expect(card.textContent).toContain("linked to no repository");
    expect(card.textContent).not.toContain("It ended because");
    expect(card.textContent).toContain("you");
    expect(screen.getByText(/^Run again by a person/)).toBeTruthy();
    expect(screen.getByRole("region", { name: "How this run stands" }).textContent).toContain("see run 10");
  });

  it("says a deadline, a step taken over and a Station that fell silent", async () => {
    await open({ status: "canceled", cancel_requested: true, cancel_cause: "deadline" }, {}, [
      step("test", "succeeded", { taken_from: { id: id(81), number: 5 } }),
      step("scan", "canceled", { needs: ["test"], cause: "station_silent" }),
    ]);
    expect(screen.getByRole("region", { name: "How this run stands" }).textContent).toContain("deadline");
    expect(screen.getByText("Passed, taken over from run 5")).toBeTruthy();
    expect(screen.getByText("Canceled; its Station did not say that it stopped")).toBeTruthy();
    expect(about().textContent).toContain("A cancel was asked for.");
  });
});

describe("a Station that does not answer", () => {
  const stopping = { ...running, cancel_requested: true, stopping: true, canceled_by: { kind: "person", id: id(60) } };
  const silent = step("scan", "running", {
    station_silent_since: "2026-03-01T10:01:00Z",
    may_run_until: "2999-03-01T11:00:00Z",
  });
  const cancel = `POST ${org}/flights/${fid}/cancel`;

  it("says since when and until when, and ends the run by force after the warning", async () => {
    const sent = await open(stopping, { [cancel]: [problem(409, "conflict"), ok(flight({ status: "canceled" }))] }, [
      silent,
    ]);
    const note = await screen.findByText(/may still run this step until/);
    expect(note.textContent).toContain("scan: the Station has not answered since");
    await press("End it without the Station…");
    const dialog = await screen.findByRole("dialog", { name: "End run 7 without its Station?" });
    expect(dialog.textContent).toContain("a machine nobody can reach");
    await press("End the run now");
    await waitFor(() => expect(within(dialog).getByRole("alert")).toBeTruthy());
    await press("Keep waiting");
    await press("End it without the Station…");
    await press("End the run now");
    await waitFor(() => expect(screen.queryByRole("dialog")).toBeNull());
    expect(sent.find((s) => s.route === cancel)?.body).toEqual({ force: true });
  });

  it("offers no force to one who may not stop, and says only what is still so", async () => {
    await open(
      stopping,
      {},
      [
        step("test", "running", { station_silent_since: "2026-03-01T10:01:00Z" }),
        step("scan", "canceled", { may_run_until: "2999-03-01T11:00:00Z" }),
        step("lint", "canceled", { may_run_until: "2000-03-01T11:00:00Z" }),
      ],
      false,
    );
    const notes = (await screen.findAllByRole("note")).map((n) => n.textContent ?? "");
    expect(notes.some((n) => n.startsWith("scan: its Station may still run this step until"))).toBe(true);
    expect(notes.some((n) => /^test: the Station has not answered since [^.]*.*\.$/.test(n))).toBe(true);
    expect(notes.some((n) => n.startsWith("lint"))).toBe(false);
    expect(screen.queryByRole("button", { name: "End it without the Station…" })).toBeNull();
  });

  it("says until when a canceled run cleans up, and stops that by a second cancel", async () => {
    const clean_up = { ends_at: "2999-03-01T11:00:00Z", note: "The steps that run always clean up." };
    const sent = await open(
      { ...stopping, clean_up },
      { [cancel]: [problem(409, "conflict"), ok(flight({ status: "canceled" }))] },
      [step("scan", "running")],
    );
    expect(screen.getByRole("region", { name: "How this run stands" }).textContent).toContain(
      "clean up once the rest has stopped, until",
    );
    await press("Stop the clean-up too");
    await screen.findByRole("alert");
    await press("Stop the clean-up too");
    await waitFor(() => expect(sent.filter((s) => s.route === cancel)).toHaveLength(2));
    expect(sent.find((s) => s.route === cancel)?.body).not.toHaveProperty("force");
  });

  it("says that a run waits for an older one to stop", async () => {
    await open({ status: "queued", finished_at: undefined, wait_reason: "older_stopping" }, {}, []);
    expect(screen.getByRole("heading", { name: "Waiting for an older run to stop" })).toBeTruthy();
  });
});
