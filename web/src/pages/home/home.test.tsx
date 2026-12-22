import { act, cleanup, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";
import { memberSession } from "../../access/memberSession.ts";
import { fakeServer, problem, type Reply } from "../../api/testing.server.ts";
import { App } from "../../app/App.tsx";
import { Settings } from "../Settings.tsx";
import { asMember, memberMe } from "../testing.member.ts";
import {
  duration,
  myRuns,
  type Run,
  recentlyChanged,
  rightNow,
  sentenceOf,
  stationsOnline,
  weekOfRuns,
} from "./data.ts";
import { stepsOf } from "./reads.ts";

const now = Date.UTC(2026, 11, 19, 12, 0, 0);
const hours = (h: number) => new Date(now - h * 3_600_000).toISOString();

function run(n: number, status: Run["status"], ago: number, by = memberMe.member, seconds = 120): Run {
  return {
    id: `r${n}`,
    number: n,
    pipeline: "build",
    repository: "checkout",
    status,
    ref: "main",
    commit: "0123456789abcdef",
    startedBy: { kind: "person", id: by },
    createdAt: hours(ago),
    startedAt: hours(ago),
    finishedAt: status === "running" ? null : new Date(now - ago * 3_600_000 + seconds * 1000).toISOString(),
    waits: null,
  };
}

describe("what Home adds up", () => {
  it("sums seven days of the calendar, their share that passed, their typical time and each day", () => {
    const runs = [
      run(1, "succeeded", 1, memberMe.member, 60),
      run(2, "failed", 2, memberMe.member, 180),
      run(3, "succeeded", 3),
      run(4, "succeeded", 24 * 9),
      run(5, "canceled", 4, memberMe.member, 999),
    ];
    const week = weekOfRuns(runs, now);
    expect(week).toMatchObject({ total: 4, passed: 2, failed: 1, share: 67, typicalSeconds: 120 });
    expect(week.days).toHaveLength(7);
    expect(week.days.reduce((n, d) => n + d.passed + d.failed, 0)).toBe(3);
    expect(weekOfRuns(runs, now, 1)).toMatchObject({ total: 1, passed: 1, share: 100 });
    expect(weekOfRuns([], now)).toMatchObject({ total: 0, share: null, typicalSeconds: null });
  });

  it("says which pipelines need a person or are at work, and says it in one sentence", () => {
    const of = (pipeline: string, r: Run) => ({ ...r, id: `${pipeline}-${r.number}`, pipeline });
    // Newest first, as the reads give them.
    const stands = rightNow([
      of("web", run(2, "running", 1)),
      of("api", run(5, "failed", 2)),
      of("docs", run(3, "queued", 3)),
      of("web", run(1, "failed", 4)),
      of("api", run(4, "running", 5)),
      of("cli", run(1, "succeeded", 6)),
    ]);
    expect(stands.map((n) => `${n.run.pipeline} ${n.state}`)).toEqual(["api failing", "docs queued", "web running"]);
    expect(sentenceOf(stands, false)).toBe(
      "One pipeline is failing, one run is waiting to start and one run is running.",
    );
    expect(sentenceOf([], false)).toBe("Nothing needs you.");
    expect(sentenceOf([], true)).toBe("Nothing needs you. Only the first 6 pipelines are read.");
  });

  it("counts a Station as online when it was seen in the last five minutes and is not revoked", () => {
    const at = (minutes: number) => new Date(now - minutes * 60_000).toISOString();
    const station = (seen: number | null, revoked = false) =>
      ({ ...(seen === null ? {} : { seen_at: at(seen) }), ...(revoked ? { revoked_at: at(0) } : {}) }) as never;
    expect(stationsOnline([station(1), station(20), station(null), station(1, true)], now)).toEqual({
      online: 1,
      active: 3,
    });
  });

  it("writes a duration as a person says it", () => {
    expect(duration(48)).toBe("48s");
    expect(duration(192)).toBe("3m 12s");
    expect(duration(3900)).toBe("1h 05m");
  });

  it("picks the person's own newest runs and the repositories changed last", () => {
    const runs = [run(1, "succeeded", 1), run(2, "failed", 2, "someone"), run(3, "failed", 3)];
    expect(myRuns(runs, memberMe.member, 2).map((r) => r.number)).toEqual([1, 3]);
    const repos = [
      { id: "1", name: "a", updated_at: hours(30) },
      { id: "2", name: "b", updated_at: hours(1) },
    ] as never[];
    expect(recentlyChanged(repos, 1)).toHaveLength(1);
  });
});

const org = "/v1/organizations/acme";
const id = "0190a1b2-c3d4-7e5f-8a9b-0c1d2e3f4a";
const repo = (n: number, name: string, updated: string) => ({
  id: `${id}${n}0`,
  name,
  visibility: "private",
  default_branch: "main",
  git_server: `${id}01`,
  archived: false,
  created_at: updated,
  updated_at: updated,
});
const flight = (n: number, status: string, by: string, ago = 1) => ({
  id: `${id}${n}1`,
  pipeline_id: `${id}71`,
  number: n,
  status,
  ref: "main",
  commit: "73f64e2aaaa",
  started_by: { kind: "person", id: by },
  cancel_requested: false,
  deadline: new Date(Date.now() + 3_600_000).toISOString(),
  created_at: new Date(Date.now() - ago * 3_600_000).toISOString(),
  started_at: new Date(Date.now() - ago * 3_600_000).toISOString(),
  ...(status === "running" ? {} : { finished_at: new Date(Date.now() - ago * 3_600_000 + 108_000).toISOString() }),
});

const full: Readonly<Record<string, Reply>> = {
  ...asMember,
  "GET /v1/access/member/ssh-keys": { status: 200, body: { keys: [] } },
  [`GET ${org}/git/repositories?limit=100`]: {
    status: 200,
    body: {
      items: [
        repo(1, "checkout", new Date(Date.now() - 3_600_000).toISOString()),
        repo(2, "catalog", "2026-01-01T00:00:00Z"),
      ],
    },
  },
  [`GET ${org}/pipelines?limit=100`]: {
    status: 200,
    body: {
      items: [
        {
          id: `${id}71`,
          name: "build",
          repository_url: "https://git.example.com/acme/checkout.git",
          default_branch: "main",
          definition_path: "p.yaml",
          settings: {},
          archived: false,
          created_at: "2026-01-01T00:00:00Z",
          updated_at: "2026-01-01T00:00:00Z",
        },
      ],
    },
  },
  [`GET ${org}/pipelines/build/flights?limit=100`]: {
    status: 200,
    body: {
      items: [
        flight(3, "failed", memberMe.member),
        flight(2, "succeeded", memberMe.member, 2),
        flight(1, "running", "x", 3),
      ],
    },
  },
  [`GET ${org}/station-pools?limit=100`]: {
    status: 200,
    body: { items: [{ id: `${id}81`, name: "home", created_at: "2026-01-01T00:00:00Z" }] },
  },
  [`GET ${org}/station-pools/${id}81/stations?limit=100`]: {
    status: 200,
    body: {
      items: [
        { id: `${id}91`, pool: `${id}81`, key_version: 1, labels: [], joined_at: "2026-01-01T00:00:00Z" },
        {
          id: `${id}92`,
          pool: `${id}81`,
          key_version: 1,
          labels: [],
          joined_at: "2026-01-01T00:00:00Z",
          revoked_at: "2026-01-02T00:00:00Z",
        },
      ],
    },
  },
  [`GET ${org}/members?limit=100`]: { status: 200, body: { items: [{ id: memberMe.member }, { id: "other" }] } },
  [`GET ${org}/flights/${id}31/steps?limit=200`]: {
    status: 200,
    body: {
      items: [
        { id: `${id}b1`, step: "test", needs: ["fetch"], status: "failed", exit_code: 1, attempt: 1 },
        { id: `${id}b2`, step: "fetch", needs: [], status: "succeeded", attempt: 1 },
        { id: `${id}b3`, step: "push", needs: ["test"], status: "skipped", attempt: 1 },
      ],
    },
  },
  [`GET ${org}/git/repositories/checkout/commits?limit=1`]: {
    status: 200,
    body: { items: [{ subject: "Fix the cart", author: "Sam", committed_at: "2026-01-01T00:00:00Z" }] },
  },
};

async function openHome(routes: Readonly<Record<string, Reply | readonly Reply[]>>) {
  window.history.replaceState(null, "", "/");
  fakeServer(routes);
  await act(async () => {
    await memberSession.read();
  });
  return render(<App />);
}

describe("Home for a person in an Organization", () => {
  it("counts another member's SSH keys for them, not the ones it just read for the member before", async () => {
    const one = {
      id: `${id}a1`,
      name: "laptop",
      type: "ssh-ed25519",
      fingerprint: "SHA256:a",
      created_at: "2026-01-02T03:04:05Z",
    };
    await openHome({ ...full, "GET /v1/access/member/ssh-keys": { status: 200, body: { keys: [one] } } });
    expect(await screen.findByText("One pipeline is failing.")).toBeTruthy();
    await waitFor(() => expect(screen.queryByRole("region", { name: "Get started" })).toBeNull());
    const other = { ...memberMe, member: `${id}b0` };
    const sent = fakeServer({ ...full, "GET /v1/access/member/me": { status: 200, body: other } });
    await act(async () => {
      await memberSession.recheck();
    });
    expect(await screen.findByText("5 of 6 done")).toBeTruthy();
    expect(sent.some((s) => s.route === "GET /v1/access/member/ssh-keys")).toBe(true);
  });

  it("says first what stands, then the week, what changed and the person's own runs", async () => {
    await openHome(full);
    expect(await screen.findByRole("heading", { level: 1, name: "Home" })).toBeTruthy();
    expect(await screen.findByText("One pipeline is failing.")).toBeTruthy();
    const week = screen.getByRole("region", { name: "The week in numbers" });
    await waitFor(() => expect(week.textContent).toContain("0 of 1"));
    expect(week.textContent).toContain("1 passed, 1 failed");
    expect(week.textContent).toContain("50%");
    expect(week.textContent).toContain("1m 48s");
    expect(within(week).getByRole("img", { name: /^Runs each day, oldest first: / })).toBeTruthy();
    const stands = await screen.findByRole("list", { name: "Pipelines that are failing, waiting or running" });
    expect(within(stands).getByText("build failed")).toBeTruthy();
    expect(within(stands).getByText("See why")).toBeTruthy();
    const steps = await within(stands).findByRole("list", { name: "Steps, in the order they run" });
    expect(
      within(steps)
        .getAllByRole("listitem")
        .map((s) => s.textContent),
    ).toEqual(["fetch: Passed", "test: Failed", "push: Skipped"]);
    expect(within(stands).getByRole("link").textContent).toContain("test failed with exit code 1");
    const mine = screen.getByRole("list", { name: "My recent runs" });
    expect(within(mine).getAllByRole("listitem")).toHaveLength(2);
    expect(within(mine).getByText("Failed")).toBeTruthy();
    const pushed = screen.getByRole("list", { name: "The repositories changed most recently" });
    const first = within(pushed).getAllByRole("listitem")[0] as HTMLElement;
    await waitFor(() => expect(first.textContent).toContain("“Fix the cart” by Sam"));
    expect(await screen.findByText("5 of 6 done")).toBeTruthy();
    // No card is drawn for what the server has no operation for.
    expect(screen.queryByText(/approval/i)).toBeNull();
    expect(screen.queryByText("Sample data")).toBeNull();
  });

  it("is an empty Organization: honest empty states, and Get started", async () => {
    await openHome({
      ...asMember,
      "GET /v1/access/member/ssh-keys": { status: 200, body: { keys: [] } },
      [`GET ${org}/git/repositories?limit=100`]: { status: 200, body: { items: [] } },
      [`GET ${org}/pipelines?limit=100`]: { status: 200, body: { items: [] } },
      [`GET ${org}/station-pools?limit=100`]: { status: 200, body: { items: [] } },
      [`GET ${org}/members?limit=100`]: { status: 200, body: { items: [{ id: memberMe.member }] } },
    });
    expect(await screen.findByRole("heading", { name: "You have not started a run yet" })).toBeTruthy();
    expect(screen.getByText("Nothing needs you.")).toBeTruthy();
    expect(screen.getByRole("heading", { name: "No repositories yet" })).toBeTruthy();
    expect(await screen.findByText("1 of 6 done")).toBeTruthy();
    expect(screen.getByText("none connected yet")).toBeTruthy();
  });

  it("leaves out what the person may not read, and shows another failure in its card", async () => {
    vi.spyOn(console, "error").mockImplementation(() => undefined);
    await openHome({
      ...full,
      [`GET ${org}/pipelines?limit=100`]: problem(403, "forbidden"),
      [`GET ${org}/git/repositories?limit=100`]: problem(503, "unavailable"),
    });
    const failure = await screen.findByText("The server cannot take requests now");
    expect(failure.closest("section")?.textContent).toContain("Recently changed");
    await waitFor(() => expect(screen.queryByText("Runs in the last 7 days")).toBeNull());
    expect(screen.queryByRole("region", { name: "Right now" })).toBeNull();
    expect(screen.queryByRole("region", { name: "My recent runs" })).toBeNull();
    expect(screen.getByText("Here is acme right now.")).toBeTruthy();
  });

  it("names the Organization from the session, and never asks which it is", async () => {
    await openHome(full);
    expect(await screen.findByText("One pipeline is failing.")).toBeTruthy();
    expect(screen.queryByRole("textbox")).toBeNull();
    expect(screen.queryByText(/Which Organization is this/)).toBeNull();
  });
});

describe("the frame for a person in an Organization", () => {
  it("names the Organization in the top bar as a label, with no menu that pretends to switch", async () => {
    await openHome(full);
    const label = (await screen.findByText("acme", { selector: ".org-name" })).closest(".org-button");
    expect(label?.textContent).toBe("AC acme");
    expect(screen.queryByRole("button", { name: /Switch Organization/ })).toBeNull();
    expect(screen.queryByText("Your Organization")).toBeNull();
  });

  it("shows the role and the Organization's name in the sidebar, and no way to sign in", async () => {
    await openHome(full);
    expect(await screen.findByText("Owner of acme")).toBeTruthy();
    expect(screen.getByRole("button", { name: "Sign out" })).toBeTruthy();
    expect(screen.queryByRole("link", { name: "Sign in" })).toBeNull();
    expect(screen.queryByRole("link", { name: "Sign in to an Organization" })).toBeNull();
  });

  it("opens the search with Ctrl K and goes to a page of Settings", async () => {
    await openHome(full);
    await screen.findByRole("button", { name: /Search or jump to/ });
    fireEvent.keyDown(document, { key: "k", ctrlKey: true });
    const box = (await screen.findAllByRole("combobox"))[0] as HTMLElement;
    fireEvent.change(box, { target: { value: "audit" } });
    fireEvent.keyDown(box, { key: "Enter" });
    expect(window.location.pathname).toBe("/o/acme/trail");
    expect(screen.queryByRole("combobox", { name: "Search or jump to a page" })).toBeNull();
  });

  it("opens the search from its button and leaves out what the viewer may not open", async () => {
    await openHome(full);
    fireEvent.click(await screen.findByRole("button", { name: /Search or jump to/ }));
    const names = screen.getAllByRole("option").map((o) => o.textContent ?? "");
    expect(names.some((n) => n.startsWith("Members"))).toBe(true);
    expect(names.some((n) => n.startsWith("Organizations"))).toBe(false);
  });

  it("opens the sidebar as a drawer and closes it on Escape or the scrim", async () => {
    await openHome(full);
    const menu = await screen.findByRole("button", { name: "Menu" });
    fireEvent.click(menu);
    expect(document.querySelector(".side.open")).not.toBeNull();
    fireEvent.keyDown(document, { key: "Escape" });
    expect(document.querySelector(".side.open")).toBeNull();
    fireEvent.click(menu);
    fireEvent.click(screen.getByRole("button", { name: "Close the menu" }));
    expect(document.querySelector(".side.open")).toBeNull();
  });
});

describe("Settings", () => {
  it("lists the Organization's pages to a member and the installation's to no one else", async () => {
    await openHome(full);
    cleanup();
    window.history.replaceState(null, "", "/settings");
    render(<App />);
    expect(await screen.findByRole("heading", { level: 2, name: "Your Organization" })).toBeTruthy();
    expect(screen.queryByRole("heading", { name: "This installation" })).toBeNull();
    expect(screen.getByRole("link", { name: /^Members/ }).getAttribute("href")).toBe("/o/acme/members");
  });

  it("says there is nothing to set up while signed out", async () => {
    memberSession.signedOut();
    fakeServer({
      "GET /v1/access/me": problem(401, "unauthenticated"),
      "GET /v1/access/member/me": problem(401, "unauthenticated"),
    });
    window.history.replaceState(null, "", "/settings");
    render(<Settings />);
    expect(await screen.findByRole("heading", { name: "Nothing to set up while you are signed out" })).toBeTruthy();
  });
});

describe("Home with runs that open their page, and with runs that have not finished", () => {
  it("opens the run page from a run row, with the id of its Flight", async () => {
    await openHome(full);
    const mine = await screen.findByRole("list", { name: "My recent runs" });
    const href = within(mine).getAllByRole("link")[0]?.getAttribute("href") ?? "";
    expect(href).toMatch(/^\/pipelines\/build\/runs\/3\?flight=/);
    expect(screen.queryByText("Sample data")).toBeNull();
  });

  it("marks sample data in a build that has it", async () => {
    vi.stubEnv("VITE_SAMPLE_DATA", "1");
    await openHome(full);
    expect(await screen.findByText("Sample data")).toBeTruthy();
    vi.unstubAllEnvs();
  });

  it("says a run is running, and gives no share or time when none has ended", async () => {
    await openHome({
      ...full,
      [`GET ${org}/pipelines/build/flights?limit=100`]: { status: 200, body: { items: [flight(1, "running", "x")] } },
    });
    expect(await screen.findByText("One run is running.")).toBeTruthy();
    expect(screen.getByText("build is running")).toBeTruthy();
    expect(screen.getByText("Watch")).toBeTruthy();
    expect(screen.queryByText("Typical run")).toBeNull();
    expect(screen.queryByText("Passed")).toBeNull();
  });
});

describe("the steps of Get started", () => {
  it("lists only the steps whose reads were made, and judges each from what the server holds", () => {
    const out = { state: "left-out" } as const;
    const none = { repositories: out, runs: out, stations: out, members: out, sshKeys: out, deployKeys: out };
    expect(stepsOf(memberMe as never, none, "acme").map((s) => `${s.id} ${s.done}`)).toEqual(["passkey true"]);
    const done = {
      repositories: { state: "done", value: { items: [], more: false } },
      runs: {
        state: "done",
        value: { pipelines: 0, pipelineList: [], runs: [], cut: false, reach: { week: true, fortnight: true } },
      },
      stations: { state: "done", value: { stations: [], more: false } },
      members: { state: "done", value: { count: 2, more: false } },
      sshKeys: { state: "done", value: 0 },
      deployKeys: { state: "done", value: 0 },
    } as const;
    expect(stepsOf({ ...memberMe, passkeys: 0 } as never, done, "acme").map((s) => `${s.id} ${s.done}`)).toEqual([
      "passkey false",
      "ssh false",
      "repositories false",
      "station false",
      "run false",
      "member true",
    ]);
  });
});

describe("a read that failed", () => {
  it("says so in its number and card, with a way to try again that reads again", async () => {
    await openHome({
      ...full,
      [`GET ${org}/pipelines?limit=100`]: [problem(503, "unavailable"), { status: 200, body: { items: [] } }],
    });
    expect(await screen.findByRole("heading", { name: "My recent runs" })).toBeTruthy();
    await screen.findAllByText("The server cannot take requests now");
    const week = screen.getByRole("region", { name: "The week in numbers" });
    expect(week.textContent).toContain("Could not read it.");
    fireEvent.click(within(week).getByRole("button", { name: "Try again" }));
    expect(await screen.findByText("Nothing needs you.")).toBeTruthy();
    expect(screen.queryByText(/Could not read it/)).toBeNull();
  });

  it("says a count of Stations that is cut is a lower bound, and numbers that do not reach back are partial", async () => {
    const station = (n: number) => ({
      id: `${id}9${n}`,
      pool: `${id}81`,
      key_version: 1,
      labels: [],
      joined_at: "2026-01-01T00:00:00Z",
      seen_at: new Date(Date.now()).toISOString(),
    });
    await openHome({
      ...full,
      [`GET ${org}/station-pools/${id}81/stations?limit=100`]: {
        status: 200,
        body: { items: [station(1), station(2)], next_cursor: "more" },
      },
      [`GET ${org}/pipelines/build/flights?limit=100`]: {
        status: 200,
        body: { items: [flight(3, "succeeded", memberMe.member)], next_cursor: "more" },
      },
    });
    expect(await screen.findByText("2 of 2+")).toBeTruthy();
    expect(screen.getByText("1 passed, 0 failed, of the newest runs of each pipeline")).toBeTruthy();
    expect(screen.getByText("of the runs that ended")).toBeTruthy();
  });
});
