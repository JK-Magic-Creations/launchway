import { render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { homeFixture } from "../test/mockApi";
import { me, run, runner } from "../test/fixtures";
import type { HomeAnswer } from "../organizeApi";
import type { Installation } from "../guided/facts";
import { NO_FACTS } from "../nav/model";
import type { AnyWidget, Context } from "./contract";
import { forget } from "./api";
import { Shell } from "./Shell";
import { ctxFor } from "./test";
import { Toasts } from "./toast";
import needs from "./widgets/needs";
import running from "./widgets/running";
import metrics from "./widgets/metrics";

// The three widgets on the shared shell, with the same behaviours the cards they replaced were tested for.

let calls: { method: string; path: string; body?: unknown }[] = [];
let answer: HomeAnswer;
let insights: (path: string) => unknown;
beforeEach(() => {
  calls = [];
  answer = homeFixture() as unknown as HomeAnswer;
  insights = () => ({ scope: "installation", name: "", insights: { delivery: undefined } });
  vi.stubGlobal("fetch", vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
    const path = String(input), method = init?.method ?? "GET";
    calls.push({ method, path, body: init?.body ? JSON.parse(String(init.body)) : undefined });
    const json = (v: unknown) => new Response(JSON.stringify(v), { status: 200, headers: { "Content-Type": "application/json" } });
    if (path.startsWith("/api/v1/home")) return json(answer);
    if (path.startsWith("/api/v1/insights")) return json(insights(path));
    if (path.includes("/rerun") && method === "GET") return json({ from: ["test"], run: ["test", "ship"], reuse: ["build"] });
    if (path.includes("/rerun")) return json({ id: "r2", number: 8, project: "web" });
    return json({ ok: true });
  }));
});
afterEach(() => { vi.unstubAllGlobals(); forget(); });

const draw = (def: AnyWidget, ctx: Context = ctxFor(), size: "s" | "m" | "l" = "l", settings: Record<string, unknown> = {}) =>
  render(<><section aria-labelledby={"w-" + def.id}><Shell def={def} id={def.id} size={size} ctx={ctx} settings={settings} /></section><Toasts /></>);
const facts = (over: Partial<Installation> = {}) => ({ installation: { loaded: true, projects: [], runs: [], runners: [], environments: [], libraries: [], applications: [], approvals: [], facts: NO_FACTS, reload: () => undefined, ...over }, lines: [] as never[] });
const failed = (over: Record<string, unknown> = {}) => ({ ...answer.needs[0], run_id: "run_7", run_number: 7, ...over });

describe("Needs you", () => {
  it("lists what needs the person, with the count in the header and the answer asked for the viewing", async () => {
    draw(needs, ctxFor({ viewing: "mine" }));
    expect(await screen.findByText(/#7 of shop-api failed on main/)).toBeInTheDocument();
    expect(calls.some((c) => c.path === "/api/v1/home?view=mine")).toBe(true);
    expect(screen.getByRole("heading", { level: 2, name: /Needs you/ })).toHaveTextContent("Needs you1");
    expect(screen.getByRole("link", { name: "View all: Needs you" })).toHaveAttribute("href", "/activity?attention=needs");
  });

  it("says Nothing needs you, and says it could not be loaded when the server is away (never the same)", async () => {
    answer.needs = [];
    const { unmount } = draw(needs);
    expect(await screen.findByText("Nothing needs you.")).toBeInTheDocument();
    unmount();
    forget();
    vi.mocked(fetch).mockRejectedValue(new Error("offline"));
    draw(needs);
    expect(await screen.findByRole("alert")).toHaveTextContent("This could not be loaded.");
    expect(screen.queryByText("Nothing needs you.")).toBeNull();
  });

  it("gives a Clearance its own name, one main button (Review), and Snooze and Set aside in the menu", async () => {
    answer.needs = [{ key: "decision:run_2/approve", kind: "decision", tone: "warn", project: "shop-web", title: "Waiting for a decision: Release shop-web", why: "Paused.", do: "Review", since: 1000, href: "/runs/run_2?step=approve" }];
    draw(needs);
    const row = (await screen.findByText("Release shop-web")).closest("li") as HTMLElement;
    expect(within(row).queryByText(/Waiting for a decision/)).toBeNull();
    expect(within(row).getByText(/Clearance · Paused\./)).toBeInTheDocument();
    expect(within(row).getByRole("link", { name: /^Review/ })).toHaveClass("btn-primary");
    expect(within(row).queryByRole("button", { name: "Snooze a day" })).toBeNull();
    await userEvent.click(within(row).getByRole("button", { name: /^More for / }));
    expect(within(row).getAllByRole("menuitem").map((m) => m.textContent)).toEqual(["Snooze a day", "Set aside"]);
  });

  it("makes Re-run failed steps the main button of a failed Flight the person may operate, with See why in the menu", async () => {
    answer.needs = [failed()];
    draw(needs, ctxFor({ viewer: me({ admin: false, roles: { "shop-api": "operator" } }) }));
    const row = (await screen.findByText(/#7 of shop-api failed/)).closest("li") as HTMLElement;
    expect(within(row).getByRole("button", { name: "Re-run failed steps of shop-api #7" })).toHaveClass("btn-primary");
    await userEvent.click(within(row).getByRole("button", { name: /^More for / }));
    expect(within(row).getAllByRole("menuitem").map((m) => m.textContent)).toEqual(["See why", "Snooze a day", "Set aside"]);
  });

  it("makes See why the main button when the person may not re-run it", async () => {
    answer.needs = [failed()];
    draw(needs, ctxFor({ viewer: me({ admin: false, roles: { "shop-api": "viewer" } }) }));
    const row = (await screen.findByText(/#7 of shop-api failed/)).closest("li") as HTMLElement;
    expect(within(row).getByRole("link", { name: /^See why/ })).toHaveClass("btn-primary");
    expect(within(row).queryByRole("button", { name: /Re-run/ })).toBeNull();
  });

  it("re-runs after showing the server's plan, and offers an undo that cancels the new Flight", async () => {
    answer.needs = [failed()];
    draw(needs);
    await userEvent.click(await screen.findByRole("button", { name: "Re-run failed steps of shop-api #7" }));
    expect(await screen.findByText(/reuses 1 finished step/)).toBeInTheDocument();
    await userEvent.click(screen.getByRole("button", { name: "Re-run" }));
    await waitFor(() => expect(calls.some((c) => c.method === "POST" && c.path === "/api/v1/runs/run_7/rerun")).toBe(true));
    await userEvent.click(await screen.findByRole("button", { name: "Undo" }));
    await waitFor(() => expect(calls.some((c) => c.path === "/api/v1/runs/r2/cancel")).toBe(true));
  });

  it("snoozes for a day and sets aside, for the person alone", async () => {
    draw(needs);
    await userEvent.click(await screen.findByRole("button", { name: /^More for / }));
    await userEvent.click(screen.getByRole("menuitem", { name: "Snooze a day" }));
    await waitFor(() => expect(calls.some((c) => c.path === "/api/v1/attention/dismiss" && JSON.stringify(c.body) === JSON.stringify({ key: "failed:run_7", snooze_hours: 24 }))).toBe(true));
    await userEvent.click(screen.getByRole("button", { name: /^More for / }));
    await userEvent.click(screen.getByRole("menuitem", { name: "Set aside" }));
    await waitFor(() => expect(calls.some((c) => c.path === "/api/v1/attention/dismiss" && (c.body as { snooze_hours: number }).snooze_hours === 0)).toBe(true));
  });

  it("brings back an entry that was set aside", async () => {
    answer.dismissed = [failed()];
    answer.needs = [];
    draw(needs);
    await userEvent.click(await screen.findByRole("button", { name: "Show set aside (1)" }));
    await userEvent.click(screen.getByRole("button", { name: /^Bring back/ }));
    await waitFor(() => expect(calls.some((c) => c.path === "/api/v1/attention/restore" && JSON.stringify(c.body) === JSON.stringify({ key: "failed:run_7" }))).toBe(true));
  });

  it("adds what only the browser can see (a Runner that does not answer) to the list and the count", async () => {
    answer.needs = [];
    const local = facts({ runners: [runner({ id: "r9", name: "build-9", online: false })] });
    draw(needs, ctxFor({ local, viewer: me({ admin: true, runners: true }) }));
    expect(await screen.findByText("build-9 is not answering")).toBeInTheDocument();
    expect(screen.getByRole("heading", { level: 2, name: /Needs you/ })).toHaveTextContent("Needs you1");
    expect(screen.getByRole("link", { name: /^Open runners/ })).toHaveAttribute("href", "/settings/runners");
  });

  it("hides those under Mine for a person who is not an administrator", async () => {
    answer.needs = [];
    const local = facts({ runners: [runner({ online: false })] });
    draw(needs, ctxFor({ local, viewing: "mine", viewer: me({ admin: false, runners: true }) }));
    expect(await screen.findByText("Nothing needs you.")).toBeInTheDocument();
  });

  it("narrows to the Repository and branch set on the item, and to the person's Projects under My Projects", async () => {
    answer.needs = [failed(), failed({ key: "failed:b", project: "shop-web", title: "Flight #3 of shop-web failed", branch: "dev" })];
    const { unmount } = draw(needs, ctxFor(), "l", { filter_project: "shop-web" });
    expect(await screen.findByText("Flight #3 of shop-web failed")).toBeInTheDocument();
    expect(screen.queryByText(/shop-api failed/)).toBeNull();
    unmount();
    forget();
    draw(needs, ctxFor({ viewing: "team", viewer: me({ admin: false, roles: { "shop-api": "viewer" } }) }));
    expect(await screen.findByText(/shop-api failed/)).toBeInTheDocument();
    expect(screen.queryByText(/shop-web failed/)).toBeNull();
  });

  it("is the count when the person chose to see it so", async () => {
    draw(needs, ctxFor(), "l", { view: "number" });
    expect(await screen.findByText("thing needs you")).toBeInTheDocument();
  });
});

describe("Flights in the air", () => {
  it("lists them with how long they have run, what they wait for, and how far along they are", async () => {
    answer.running = [
      { ...answer.running[0], started_at: 40_000 },
      { id: "run_9", project: "shop-api", number: 9, status: "queued", started_at: 0, created_at: 90_000, actor: "ana", mine: false },
      { id: "run_10", project: "shop-api", number: 10, status: "running", waiting: true, started_at: 90_000, created_at: 90_000, actor: "ana", mine: false },
    ];
    const steps = (done: number) => Array.from({ length: 4 }, (_, i) => ({ id: "s" + i, status: i < done ? "succeeded" : "queued" })) as never;
    const local = facts({ runs: [run({ id: "run_2", project: "shop-web", number: 118, steps: steps(1) })] });
    draw(running, ctxFor({ local }));
    const first = (await screen.findByRole("link", { name: "shop-web #118" })).closest("li") as HTMLElement;
    expect(within(first).getByText("step test · 1m 0s")).toBeInTheDocument();
    expect(within(first).getByRole("progressbar")).toHaveAttribute("aria-valuenow", "25");
    expect((await screen.findByText(/waiting for a runner/)).closest("li")!.querySelector('[role="progressbar"]')).toBeNull(); // not started: no bar
    expect(screen.getByText(/waiting for a Clearance/)).toBeInTheDocument();
    expect(screen.getByRole("heading", { level: 2, name: /in the air/ })).toHaveTextContent("3");
  });

  it("says Nothing is in the air", async () => {
    answer.running = [];
    draw(running);
    expect(await screen.findByText("Nothing is in the air.")).toBeInTheDocument();
  });

  it("cancels from the more menu, after asking, with the same call as the Flight's page", async () => {
    draw(running, ctxFor({ viewer: me({ admin: false, roles: { "shop-web": "operator" } }) }));
    await userEvent.click(await screen.findByRole("button", { name: "More for shop-web #118" }));
    await userEvent.click(screen.getByRole("menuitem", { name: "Cancel" }));
    expect(calls.some((c) => c.path.endsWith("/cancel"))).toBe(false); // nothing happens before the confirmation
    await userEvent.click(screen.getByRole("button", { name: "Cancel the Flight" }));
    await waitFor(() => expect(calls.some((c) => c.method === "POST" && c.path === "/api/v1/runs/run_2/cancel")).toBe(true));
    expect(await screen.findByText(/Cancel asked for shop-web #118/)).toBeInTheDocument();
  });

  it("offers nothing to cancel to a person who may only look", async () => {
    draw(running, ctxFor({ viewer: me({ admin: false, roles: { "shop-web": "viewer" } }) }));
    await screen.findByRole("link", { name: "shop-web #118" });
    expect(screen.queryByRole("button", { name: /^More for / })).toBeNull();
  });

  it("follows the viewing and the filters of its item", async () => {
    answer.running = [{ ...answer.running[0] }, { ...answer.running[0], id: "run_5", project: "shop-api", number: 5, branch: "dev" }];
    draw(running, ctxFor({ viewing: "mine" }), "m", { filter_branch: "dev" });
    expect(await screen.findByRole("link", { name: "shop-api #5" })).toBeInTheDocument();
    expect(screen.queryByRole("link", { name: "shop-web #118" })).toBeNull();
    expect(calls.some((c) => c.path === "/api/v1/home?view=mine")).toBe(true);
  });
});

describe("Delivery metrics", () => {
  const delivery = (launches: number) => ({ launches, failures: 1, frequency_per_week: 2.5, lead_time_median_s: 7200, change_failure_rate: 0.1, time_to_restore_median_s: 1800, unrestored: 0, series: [] });

  it("draws the four measures for the page's period, against the period before", async () => {
    insights = (path) => ({ scope: "installation", name: "", insights: { delivery: delivery(path.includes("to=") ? 5 : 10) } });
    draw(metrics, ctxFor({ period: 7 }));
    expect(await screen.findByText("Lead time for changes")).toBeInTheDocument();
    const asked = calls.filter((c) => c.path.startsWith("/api/v1/insights")).map((c) => new URL(c.path, "http://x").searchParams);
    expect(asked).toHaveLength(2);
    const span = (q: URLSearchParams) => Math.round((Date.parse(q.get("to") ?? new Date().toISOString()) - Date.parse(q.get("from")!)) / 86400000);
    expect(asked.map(span)).toEqual([7, 7]);
    expect(asked.some((q) => q.has("to"))).toBe(true); // the period before
    expect(screen.getByRole("link", { name: "View all: Delivery metrics" })).toHaveAttribute("href", "/activity/insights");
    expect(screen.queryByRole("group", { name: "Period" })).toBeNull(); // the period is the page's, not the card's
  });

  it("reads again for another period", async () => {
    const { rerender } = draw(metrics, ctxFor({ period: 7 }));
    await screen.findByText("Lead time for changes");
    rerender(<><section><Shell def={metrics} id="metrics" size="l" ctx={ctxFor({ period: 90 })} /></section></>);
    await waitFor(() => expect(calls.filter((c) => c.path.startsWith("/api/v1/insights")).length).toBe(4));
  });

  it("narrows to the Repository of its settings", async () => {
    draw(metrics, ctxFor(), "l", { filter_project: "shop-api" });
    await screen.findByText("Lead time for changes");
    expect(calls.find((c) => c.path.startsWith("/api/v1/insights"))!.path).toContain("flight=shop-api");
  });

  it("says each measure is missing when there is nothing to measure, and says it could not be loaded when it could not", async () => {
    const { unmount } = draw(metrics);
    expect((await screen.findAllByText(/./, { selector: ".wempty" })).length).toBeGreaterThan(0);
    unmount();
    forget();
    insights = () => { throw new Error("no"); };
    vi.mocked(fetch).mockImplementation(async () => new Response(JSON.stringify({ error: "the insights are away" }), { status: 500, headers: { "Content-Type": "application/json" } }));
    draw(metrics);
    expect(await screen.findByRole("alert")).toHaveTextContent("This could not be loaded.");
  });
});

describe("the three together", () => {
  it("are told apart by their id, with a question each", () => {
    expect([needs, running, metrics].map((w) => w.id)).toEqual(["needs", "running", "metrics"]);
    for (const w of [needs, running, metrics]) { expect(w.question.endsWith("?")).toBe(true); expect(w.sizes.length).toBeGreaterThan(0); }
  });
});
