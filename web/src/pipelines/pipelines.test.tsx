import { cleanup, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";
import { memberSession } from "../access/memberSession.ts";
import { ApiError } from "../api/http.ts";
import { fakeServer, problem, type Reply } from "../api/testing.server.ts";
import { Params } from "../app/router.ts";
import { asMember, memberMe } from "../pages/testing.member.ts";
import { pipelineAddress, runAddress } from "./addresses.ts";
import { PipelinesList } from "./PipelinesList.tsx";
import { pipelineListPages, pipelineSamplePages } from "./pages.ts";
import { RunPage } from "./RunPage.tsx";
import { ServerPipeline } from "./ServerPipeline.tsx";
import { samplePipelines } from "./sample.ts";
import { pipelinesSource } from "./source.ts";

afterEach(() => {
  vi.unstubAllEnvs();
  cleanup();
});

const org = "/v1/organizations/acme";
const id = "0190a1b2-c3d4-7e5f-8a9b-0c1d2e3f4a";

describe("the flag and the pages", () => {
  it("has the list and the new pipeline page always, and the sample run page only with sample data", () => {
    expect(pipelineListPages.map((p) => p.path)).toEqual(["/pipelines", "/new-pipeline"]);
    expect([...pipelineListPages, ...pipelineSamplePages].map((p) => p.path)).toEqual([
      "/pipelines",
      "/new-pipeline",
      "/pipelines/:pipeline",
      "/pipelines/:pipeline/runs/:number",
    ]);
    expect(pipelinesSource()).toBeNull();
    vi.stubEnv("VITE_SAMPLE_DATA", "1");
    expect(pipelinesSource()).not.toBeNull();
    expect(pipelineAddress("a b")).toBe("/pipelines/a%20b");
    expect(runAddress("a", 3)).toBe("/pipelines/a/runs/3");
  });
});

async function signedIn(extra: Readonly<Record<string, Reply | readonly Reply[]>>) {
  fakeServer({ ...asMember, ...extra });
  await memberSession.read();
}

const flight = (n: number, status: string, by: string) => ({
  id: `${id}${n}1`,
  pipeline_id: `${id}71`,
  number: n,
  status,
  ref: "main",
  started_by: { kind: "person", id: by },
  cancel_requested: false,
  deadline: "2027-01-01T00:00:00Z",
  created_at: new Date(Date.now() - 3_600_000).toISOString(),
});

describe("the pipeline list from the server's own operations", () => {
  it("lists pipelines with their latest result and last runs, no sample badge, and each row opening its pipeline", async () => {
    await signedIn({
      [`GET ${org}/pipelines?limit=25`]: {
        status: 200,
        body: {
          items: [
            {
              id: `${id}71`,
              name: "build",
              repository_url: "https://git.example.com/acme/checkout.git",
              default_branch: "main",
              definition_path: "launchway.yml",
              settings: {},
              archived: false,
              created_at: "2026-01-01T00:00:00Z",
              updated_at: "2026-01-01T00:00:00Z",
            },
          ],
        },
      },
      [`GET ${org}/pipelines/build/flights?limit=10`]: {
        status: 200,
        body: { items: [flight(2, "failed", memberMe.member), flight(1, "succeeded", "x")] },
      },
    });
    render(<PipelinesList />);
    const list = await screen.findByRole("list", { name: "Pipelines" }, { timeout: 10_000 });
    expect(within(list).getByText("build")).toBeTruthy();
    expect(within(list).getByText("checkout, launchway.yml")).toBeTruthy();
    expect((await within(list).findAllByText("Failed")).length).toBeGreaterThan(0);
    expect(
      within(list)
        .getByRole("img", { name: /^Last runs, newest last: / })
        .querySelectorAll("rect"),
    ).toHaveLength(2);
    expect(
      within(list)
        .getAllByRole("link")
        .map((l) => l.getAttribute("href")),
    ).toContain("/pipelines/build");
    expect(screen.queryByText("Sample data")).toBeNull();
    fireEvent.click(screen.getByRole("button", { name: /^Failing/ }));
    expect(within(screen.getByRole("list", { name: "Pipelines" })).getByText("build")).toBeTruthy();
    fireEvent.click(screen.getByRole("button", { name: "Mine" }));
    expect(within(screen.getByRole("list", { name: "Pipelines" })).getByText("build")).toBeTruthy();
    fireEvent.click(screen.getByRole("button", { name: /^Running/ }));
    expect(screen.getByRole("heading", { name: "No pipeline matches" })).toBeTruthy();
  }, 20_000);

  it("pages the list and says a row's runs are not read yet, then reads them", async () => {
    const item = (n: number) => ({
      id: `${id}7${n}`,
      name: `p${n}`,
      repository_url: `https://git.example.com/acme/r${n}.git`,
      default_branch: "main",
      definition_path: "launchway.yml",
      settings: {},
      archived: false,
      created_at: "2026-01-01T00:00:00Z",
      updated_at: "2026-01-01T00:00:00Z",
    });
    await signedIn({
      [`GET ${org}/pipelines?limit=25`]: { status: 200, body: { items: [item(1)], next_cursor: "c1" } },
      [`GET ${org}/pipelines?cursor=c1&limit=25`]: { status: 200, body: { items: [item(2)] } },
      [`GET ${org}/pipelines/p1/flights?limit=10`]: { status: 200, body: { items: [flight(1, "failed", "x")] } },
      [`GET ${org}/pipelines/p2/flights?limit=10`]: { status: 200, body: { items: [] } },
    });
    render(<PipelinesList />);
    await screen.findByText("p1", {}, { timeout: 10_000 });
    expect(screen.getByText("1 shown, and more after them.")).toBeTruthy();
    fireEvent.click(screen.getByRole("button", { name: "Show more" }));
    expect(await screen.findByText("p2", {}, { timeout: 10_000 })).toBeTruthy();
    expect(await screen.findByText("No run yet")).toBeTruthy();
    expect(screen.getByText("2 shown: the whole list.")).toBeTruthy();
    fireEvent.click(screen.getByRole("button", { name: /^Failing/ }));
    expect(screen.getByText(/the 2 of 2 pipelines whose runs have been read/)).toBeTruthy();
  }, 20_000);

  it("says a row's runs could not be read, counts it as not read, and reads them again", async () => {
    await signedIn({
      [`GET ${org}/pipelines?limit=25`]: {
        status: 200,
        body: {
          items: [
            {
              id: `${id}71`,
              name: "p1",
              repository_url: "https://git.example.com/acme/r1.git",
              default_branch: "main",
              definition_path: "launchway.yml",
              settings: {},
              archived: false,
              created_at: "2026-01-01T00:00:00Z",
              updated_at: "2026-01-01T00:00:00Z",
            },
          ],
        },
      },
      [`GET ${org}/pipelines/p1/flights?limit=10`]: [
        problem(503, "unavailable"),
        { status: 200, body: { items: [flight(1, "failed", "x")] } },
      ],
    });
    render(<PipelinesList />);
    expect(await screen.findByText(/Could not read its runs/, {}, { timeout: 10_000 })).toBeTruthy();
    expect(screen.queryByText("Reading runs…")).toBeNull();
    expect(screen.getByText(/1 could not be read and are not counted/)).toBeTruthy();
    fireEvent.click(screen.getByRole("button", { name: "Try again" }));
    expect((await screen.findAllByText("Failed", {}, { timeout: 10_000 })).length).toBeGreaterThan(0);
    expect(screen.queryByText(/could not be read and are not counted/)).toBeNull();
  }, 20_000);

  it("reads the runs of the first two rows when the page opens and of the others once the person scrolls", async () => {
    const item = (n: number) => ({
      id: `${id}7${n}`,
      name: `p${n}`,
      repository_url: `https://git.example.com/acme/r${n}.git`,
      default_branch: "main",
      definition_path: "launchway.yml",
      settings: {},
      archived: false,
      created_at: "2026-01-01T00:00:00Z",
      updated_at: "2026-01-01T00:00:00Z",
    });
    const rows = Array.from({ length: 10 }, (_, n) => item(n));
    const flights: Record<string, Reply> = Object.fromEntries(
      rows.map((r) => [`GET ${org}/pipelines/${r.name}/flights?limit=10`, { status: 200, body: { items: [] } }]),
    );
    const sent = fakeServer({
      ...asMember,
      [`GET ${org}/pipelines?limit=25`]: { status: 200, body: { items: rows } },
      ...flights,
    });
    await memberSession.read();
    render(<PipelinesList />);
    await screen.findByText("p9", {}, { timeout: 10_000 });
    await waitFor(() => expect(sent.filter((s) => s.route.includes("/flights")).length).toBe(2));
    fireEvent.scroll(window);
    await waitFor(() => expect(sent.filter((s) => s.route.includes("/flights")).length).toBe(10));
  }, 20_000);

  it("says when the list cannot be read and tries again", async () => {
    await signedIn({
      [`GET ${org}/pipelines?limit=25`]: [problem(503, "unavailable"), { status: 200, body: { items: [] } }],
    });
    render(<PipelinesList />);
    fireEvent.click(await screen.findByRole("button", { name: "Try again" }, { timeout: 10_000 }));
    expect(await screen.findByRole("heading", { name: "No pipelines yet" })).toBeTruthy();
  }, 20_000);

  it("shows why a sample list could not be read", async () => {
    vi.stubEnv("VITE_SAMPLE_DATA", "1");
    vi.spyOn(samplePipelines, "list").mockRejectedValue(
      new ApiError({
        kind: "unavailable",
        status: 503,
        code: "unavailable",
        detail: null,
        requestId: null,
        violations: [],
        retryAfter: null,
      }),
    );
    await signedIn({});
    render(<PipelinesList />);
    expect(await screen.findByText("The server cannot take requests now")).toBeTruthy();
  });

  it("says there are none", async () => {
    await signedIn({ [`GET ${org}/pipelines?limit=25`]: { status: 200, body: { items: [] } } });
    render(<PipelinesList />);
    expect(await screen.findByRole("heading", { name: "No pipelines yet" })).toBeTruthy();
  });

  it("with sample data names the project and what starts a pipeline, and links to its page", async () => {
    vi.stubEnv("VITE_SAMPLE_DATA", "1");
    await signedIn({});
    render(<PipelinesList />);
    const link = await screen.findByRole("link", { name: "checkout-build" });
    expect(link.getAttribute("href")).toBe("/pipelines/checkout-build");
    const line = link.closest("li") as HTMLElement;
    expect(within(line).getByText("Checkout")).toBeTruthy();
    expect(within(line).getByText("Starts on every push and pull request")).toBeTruthy();
    // The word at the end of the line opens its latest run, and says which one.
    expect(
      within(line)
        .getByRole("link", { name: /^Watch it run \d+ of checkout-build$/ })
        .getAttribute("href"),
    ).toMatch(/^\/pipelines\/checkout-build\/runs\/\d+$/);
    expect(screen.getByText("Sample data")).toBeTruthy();
    fireEvent.click(screen.getByRole("button", { name: /^Waiting for approval/ }));
    const waiting = screen.getByRole("list", { name: "Pipelines" });
    expect(
      within(waiting)
        .getAllByRole("link")
        .map((l) => l.textContent),
    ).toEqual(["reports-console-build", "Review run 12 of reports-console-build"]);
    expect(within(waiting).getByText("reports-console-build")).toBeTruthy();
    const named = () =>
      [...screen.getByRole("list", { name: "Pipelines" }).querySelectorAll(".pl-name")].map((n) => n.textContent);
    fireEvent.click(screen.getByRole("button", { name: /^Failing/ }));
    expect(named()).toEqual(["catalog-build"]);
    fireEvent.click(screen.getByRole("button", { name: /^Running/ }));
    expect(named()).toEqual(["checkout-build"]);
    fireEvent.click(screen.getByRole("button", { name: /^Mine/ }));
    expect(named()).toContain("checkout-build");
    fireEvent.click(screen.getByRole("button", { name: /^All/ }));
    // What needs a person comes first, and a pipeline that never ran comes last.
    expect(named()[0]).toBe("catalog-build");
    expect(named().at(-1)).toBe("delivery-docs-build");
    fireEvent.change(screen.getByRole("searchbox", { name: /Filter by name/ }), { target: { value: "zzz" } });
    expect(screen.getByRole("heading", { name: "No pipeline matches" })).toBeTruthy();
  });
});

function openPipeline(name: string, search = "") {
  vi.stubEnv("VITE_SAMPLE_DATA", "1");
  window.history.replaceState(null, "", `/pipelines/${name}${search}`);
  return render(
    <Params value={{ pipeline: name }}>
      <ServerPipeline />
    </Params>,
  );
}

describe("one pipeline with sample data: the same page as on the server", () => {
  it("says what the pipeline does in one sentence and draws its steps in the editor", async () => {
    await signedIn({});
    openPipeline("checkout-build");
    expect(await screen.findByRole("heading", { level: 1, name: "checkout-build" })).toBeTruthy();
    expect(
      await screen.findByText(/^On every push and every pull request: lint and test, then build-image/),
    ).toBeTruthy();
    const runway = await screen.findByRole("region", { name: /^Runway of/ }, { timeout: 3000 });
    expect(within(runway).getByRole("group", { name: "Together" })).toBeTruthy();
    expect(within(runway).getByText("214", { exact: false })).toBeTruthy();
    expect(screen.getByText(/Last run: running/)).toBeTruthy();
    expect(screen.getByRole("button", { name: /^Start a run/ })).toBeTruthy();
  });

  it("shows the runs tab, a pipeline with no run yet, and a run that is not there", async () => {
    await signedIn({});
    openPipeline("checkout-build", "?tab=runs");
    const runs = await screen.findByRole("list", { name: "Runs of checkout-build, newest first" });
    expect(within(runs).getAllByRole("link")).toHaveLength(10);
    expect(within(runs).getAllByRole("link")[0]?.getAttribute("href")).toMatch(/runs\/214/);
    cleanup();
    openPipeline("delivery-docs-build", "?tab=runs");
    expect(await screen.findByRole("heading", { name: "No run yet" })).toBeTruthy();
    cleanup();
    render(
      <Params value={{ pipeline: "checkout-build", number: "9999x" }}>
        <RunPage />
      </Params>,
    );
    expect(await screen.findByRole("heading", { name: "No run has this number" })).toBeTruthy();
  });
});

function openRun(pipeline: string, number: number) {
  vi.stubEnv("VITE_SAMPLE_DATA", "1");
  return render(
    <Params value={{ pipeline, number: String(number) }}>
      <RunPage />
    </Params>,
  );
}

describe("one run", () => {
  it("says why a failed run failed, shows the steps with the reason each was skipped, and the log, tests and coverage", async () => {
    openRun("catalog-build", 98);
    expect(await screen.findByRole("heading", { level: 1, name: "Run 98" })).toBeTruthy();
    // Why it failed is the head of the page now, not a card of its own.
    const why = screen.getByRole("region", { name: "How this run stands" });
    expect(within(why).getByRole("heading", { name: "test failed" })).toBeTruthy();
    expect(why.textContent).toContain("2 tests failed");
    expect(why.textContent).toContain("were skipped because they come after it");
    expect(await screen.findAllByText('skipped: "test" failed')).toHaveLength(3);
    expect(screen.getByLabelText("Output of test").textContent).toContain("--- FAIL: TestImportReadsACouponFile");
    expect(screen.getByRole("region", { name: "Tests" }).textContent).toContain("1,284 passed");
    expect(screen.getByRole("region", { name: "Coverage" }).textContent).toContain("Below the gate");
    expect(screen.getByRole("region", { name: "About this run" }).textContent).toContain(
      "none given: not the default branch",
    );
    fireEvent.click(screen.getByRole("button", { name: 'Re-run from "test"' }));
    expect((await screen.findByRole("status")).textContent).toContain("Sample data: the run from test was not started");
    fireEvent.click(screen.getByRole("button", { name: "Re-run all" }));
    expect(screen.getByRole("status").textContent).toContain("the run was not started");
  });

  it("says a run passed, with no failure, and shows one that is running", async () => {
    openRun("delivery-build", 412);
    expect(await screen.findByRole("heading", { level: 1, name: "Run 412" })).toBeTruthy();
    expect(screen.getByRole("region", { name: "How this run stands" }).textContent).toContain("Every step passed");
    expect(screen.getByRole("region", { name: "Coverage" }).textContent).toContain("Met the gate");
    expect(screen.queryByRole("button", { name: /Re-run from/ })).toBeNull();
    cleanup();
    openRun("checkout-build", 214);
    expect(await screen.findByRole("heading", { level: 1, name: "Run 214" })).toBeTruthy();
    expect(screen.getAllByText(/Running/).length).toBeGreaterThan(0);
  });
});

describe("more of the pipeline pages", () => {
  it("shows a pipeline with no run yet in the list", async () => {
    vi.stubEnv("VITE_SAMPLE_DATA", "1");
    await signedIn({});
    render(<PipelinesList />);
    const link = await screen.findByRole("link", { name: "delivery-docs-build" });
    expect(within(link.closest("li") as HTMLElement).getByText("No run yet")).toBeTruthy();
    fireEvent.click(screen.getByRole("button", { name: "+ New pipeline" }));
    expect(window.location.pathname).toBe("/new-pipeline");
  });
});
