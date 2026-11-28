import { configure, render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { App } from "../App";
import { keyToPath, pathKey, rowsOfPage, startKind } from "../pipelines/data";
import { me, run, step } from "../test/fixtures";
import { installServer } from "../test/mockApi";
import { resetTerms, setTerms } from "../terms";

const NOW = Date.now();
const runs = [
  run({ id: "run_a", number: 9, status: "running", steps: [{ id: "build", status: "succeeded" }, { id: "test", status: "running" }, { id: "ship", status: "pending" }], created_at: NOW - 60_000, started_at: NOW - 60_000, finished_at: 0 }),
  run({ id: "run_b", number: 8, status: "failed", created_at: NOW - 3_600_000, started_at: NOW - 3_600_000, finished_at: NOW - 3_500_000, steps: [{ id: "build", status: "failed" }] }),
  { ...run({ id: "run_c", number: 3, status: "succeeded", event: "schedule", created_at: NOW - 7_200_000, started_at: NOW - 7_200_000, finished_at: NOW - 7_000_000 }), pipeline_file: "nightly" },
];
const files = [{ key: "", path: ".launchway/pipeline.yaml", name: "shop-api", triggers: ["push main"] }, { key: "nightly", path: ".launchway/pipelines/nightly.yaml", name: "nightly", triggers: ["schedule"] }];
const heads = { pipelines: [{ project: "shop-api", pipeline_file: "", latest: runs[0] }, { project: "shop-api", pipeline_file: "nightly", latest: runs[2] }, { project: "shop-web", pipeline_file: "", latest: null }] };
const serve = () => installServer({
  "/api/v1/pipelines": heads, "/api/v1/runs": runs, "/api/v1/projects/shop-api/pipelines": files, "/api/v1/projects/shop-web/pipelines": [],
  "/api/v1/units": [], "/api/v1/projects/shop-api/refs": [{ name: "main", kind: "branch", sha: "abc1234", subject: "Add a gift card", author: "Sam", committed_at: 1 }],
  "/api/v1/projects/shop-api/inputs": { ref: "main", sha: "abc", inputs: [{ name: "version", type: "string" }], libraries: [] },
});

beforeEach(() => { HTMLDialogElement.prototype.showModal = function () { this.setAttribute("open", ""); }; setTerms({}); HTMLCanvasElement.prototype.getContext = (() => null) as never; localStorage.clear(); });
afterEach(() => { resetTerms(); vi.unstubAllGlobals(); });

// These pages render a whole table: under load the default one second is not enough.
configure({ asyncUtilTimeout: 5000 });

describe("the pipeline rows", () => {
  it("makes one row for each pipeline of a page of the server's summary", () => {
    const rows = rowsOfPage(heads.pipelines);
    expect(rows.map((r) => r.id)).toEqual(["shop-api/_default", "shop-api/nightly", "shop-web/_default"]);
    expect(rows[0].latest?.number).toBe(9);
    expect(rows[2].latest).toBeNull();
  });
  it("names how a Flight was started and keeps the default key out of the address", () => {
    expect(startKind(run({ event: "push", tag: "v1" }))).toBe("tag");
    expect(startKind(run({ event: "manual" }))).toBe("by hand");
    expect(startKind(run({ event: "schedule" }))).toBe("schedule");
    expect(keyToPath(pathKey(""))).toBe("");
    expect(keyToPath(pathKey("nightly"))).toBe("nightly");
  });
});

describe("the Pipelines page", () => {
  it("is a dense table with a row for each pipeline, a status pill, stage dots and the actions", async () => {
    serve(); history.replaceState(null, "", "/pipelines");
    render(<App />);
    const table = await screen.findByRole("table", { name: /Pipelines, one row/ });
    await within(table).findByRole("link", { name: "shop-api / nightly" });
    expect(within(table).getAllByRole("row").length).toBeGreaterThanOrEqual(4);
    expect(within(table).getAllByText("running").length).toBeGreaterThan(0);
    expect(within(table).getByRole("img", { name: /3 steps: 1 passed, 1 running, 1 not started/ })).toBeTruthy();
    expect(within(table).getAllByRole("link", { name: /Open the latest Flight/ }).length).toBeGreaterThan(0);
    expect(within(table).getAllByRole("button", { name: /^Run/ }).length).toBeGreaterThan(1);
  });
  it("filters by tab and sorts", async () => {
    serve(); history.replaceState(null, "", "/pipelines");
    render(<App />);
    const table = await screen.findByRole("table");
    await within(table).findByRole("link", { name: "shop-api / nightly" });
    await userEvent.click(screen.getByRole("button", { name: /^Failing/ }));
    await waitFor(() => expect(within(table).queryByRole("link", { name: "shop-api / nightly" })).toBeNull());
    expect(location.search).toContain("tab=failing");
    await userEvent.click(screen.getByRole("button", { name: /^All \d/ }));
    await userEvent.click(within(table).getAllByRole("button", { name: /^Pipeline/ })[0]);
    expect(location.search).toContain("sort=name");
  });
  it("Run opens the run form with the inputs of that pipeline file", async () => {
    serve(); history.replaceState(null, "", "/pipelines");
    render(<App />);
    const table = await screen.findByRole("table");
    await userEvent.click((await within(table).findAllByRole("button", { name: "Run shop-api / nightly" }))[0]);
    expect(await screen.findByRole("dialog", { hidden: true })).toBeTruthy();
    await waitFor(() => expect((fetch as unknown as ReturnType<typeof vi.fn>).mock.calls.some((c) => String(c[0]).includes("pipeline_file=nightly"))).toBe(true), { timeout: 4000 });
  });
  it("opened from a project it lists that project's pipelines grouped by repository, under its breadcrumb", async () => {
    serve(); history.replaceState(null, "", "/units/shop/pipelines");
    render(<App />);
    const nav = await screen.findByRole("navigation", { name: "Breadcrumb" });
    expect(within(nav).getByText(/Pipelines/)).toBeTruthy();
  });
});

describe("one pipeline", () => {
  const open = async (tab = "") => {
    serve(); history.replaceState(null, "", `/projects/shop-api/pipelines/_default${tab}`);
    render(<App />);
  };
  it("shows the running-now bar linking to the running Flight, the recent strip and the stats", async () => {
    await open();
    const link = await screen.findByRole("link", { name: "Open the running Flight" });
    expect(link.getAttribute("href")).toBe("/runs/run_a");
    const strip = screen.getByRole("navigation", { name: "Recent Flights" });
    expect(within(strip).getAllByRole("link").length).toBeGreaterThanOrEqual(2);
    expect(screen.getByText("Success 30 days")).toBeTruthy();
    expect(screen.getByText("Median duration")).toBeTruthy();
  });
  it.each([["apps", "Launched applications"], ["graph", "Graph"], ["insights", "Duration trend"], ["ways", "By hand"], ["form", "Run form"], ["settings", "Concurrency"]])("the %s tab opens", async (tab, text) => {
    await open(`?tab=${tab}`);
    await screen.findByRole("link", { name: "Open the running Flight" });
    expect((await screen.findAllByText(new RegExp(text))).length).toBeGreaterThan(0);
  });
  it("the Flights tab lists each Flight with Logs and filters", async () => {
    await open();
    expect(await screen.findByRole("link", { name: "Flight #9" })).toBeTruthy();
    expect(screen.getAllByRole("link", { name: /^Logs of Flight/ }).length).toBe(2);
    await userEvent.selectOptions(screen.getByLabelText("Started by"), "schedule");
    await waitFor(() => expect(screen.queryByRole("link", { name: "Flight #9" })).toBeNull());
  });
});

describe("the Flight page", () => {
  const waiting = () => installServer({
    "/api/v1/runs/run_2": { ...run({ id: "run_2", project: "shop-web", number: 118, actor: "alex", status: "running", created_at: NOW - 60_000, started_at: NOW - 60_000, finished_at: 0 }), source: { kind: "git" }, graph: { name: "shop-web", on: {}, steps: [{ id: "build", needs: [] }, { id: "approve", needs: ["build"], kind: "approval" }] },
      levels: [["build"], ["approve"]], reruns: [], not_understood: [],
      step_list: [step({ id: "build", status: "succeeded", position: 0, started_at: NOW - 50_000, finished_at: NOW - 40_000, exit_code: 0 }), step({ id: "approve", status: "waiting", kind: "approval", message: "Launch shop-web to production", position: 1, started_at: NOW - 30_000, deadline: NOW + 3_600_000, needs: ["build"] })] },
  }, me({ roles: { "shop-web": "operator" } }));
  const go = async () => { waiting(); history.replaceState(null, "", "/runs/run_2"); render(<App />); };
  it("keeps the stage graph, draws the Clearance card with its two answers and the stats row", async () => {
    await go();
    expect(await screen.findByRole("region", { name: "Clearance" })).toBeTruthy();
    expect(screen.getByRole("button", { name: "Clear for launch" })).toBeTruthy();
    expect(screen.getByRole("button", { name: "Hold" })).toBeTruthy();
    expect(screen.getAllByRole("list", { name: /Stage 1/ }).length).toBeGreaterThan(0);
    expect(screen.getByText("Holding")).toBeTruthy();
    expect(screen.getByRole("navigation", { name: "Steps of this Flight" })).toBeTruthy();
    for (const t of ["Steps and logs", "Graph", "Tests", "Security", "Event log", "Pipeline"]) expect(screen.getByRole("tab", { name: new RegExp(`^${t}`) })).toBeTruthy();
  });
  it("keeps Clear for launch and Hold off for someone who is not among the approvers, and says why", async () => {
    installServer({
      "/api/v1/runs/run_2": { ...run({ id: "run_2", project: "shop-web", number: 118, actor: "alex", status: "running", created_at: NOW - 60_000, started_at: NOW - 60_000, finished_at: 0 }), source: { kind: "git" }, graph: { name: "shop-web", on: {}, steps: [{ id: "approve", needs: [], kind: "approval" }] },
        levels: [["approve"]], reruns: [], not_understood: [], step_list: [step({ id: "approve", status: "waiting", kind: "approval", message: "Launch", position: 0, started_at: NOW - 30_000, deadline: NOW + 3_600_000, approvers: { users: ["maya"], count: 1 } } as never)] },
    }, me({ roles: { "shop-web": "operator" } }));
    history.replaceState(null, "", "/runs/run_2"); render(<App />);
    expect(await screen.findByRole("button", { name: "Clear for launch" })).toBeDisabled();
    expect(screen.getByRole("button", { name: "Hold" })).toBeDisabled();
    expect(screen.getAllByText(/you are not among them/).length).toBeGreaterThan(0);
  });
  it("Clear for launch sends the approval", async () => {
    await go();
    await userEvent.click(await screen.findByRole("button", { name: "Clear for launch" }));
    await waitFor(() => expect((fetch as unknown as ReturnType<typeof vi.fn>).mock.calls.some((c) => String(c[0]).endsWith("/api/v1/runs/run_2/steps/approve/approve"))).toBe(true));
  });
});
