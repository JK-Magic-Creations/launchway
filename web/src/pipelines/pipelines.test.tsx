import { cleanup, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";
import { memberSession } from "../access/memberSession.ts";
import { ApiError } from "../api/http.ts";
import { fakeServer, problem, type Reply } from "../api/testing.server.ts";
import { Params } from "../app/router.ts";
import { asMember, memberMe } from "../pages/testing.member.ts";
import { pipelineAddress, runAddress } from "./addresses.ts";
import { Editor } from "./Editor.tsx";
import { PipelinePage } from "./PipelinePage.tsx";
import { PipelinesList } from "./PipelinesList.tsx";
import { pipelineListPages, pipelineSamplePages } from "./pages.ts";
import { RunPage } from "./RunPage.tsx";
import { samplePipelines } from "./sample.ts";
import { pipelinesSource } from "./source.ts";

afterEach(() => {
  vi.unstubAllEnvs();
  cleanup();
});

const signal = new AbortController().signal;
const org = "/v1/organizations/acme";
const id = "0190a1b2-c3d4-7e5f-8a9b-0c1d2e3f4a";

describe("the flag and the pages", () => {
  it("has the list always and a pipeline's and a run's page only with sample data", () => {
    expect(pipelineListPages.map((p) => p.path)).toEqual(["/pipelines"]);
    expect([...pipelineListPages, ...pipelineSamplePages].map((p) => p.path)).toEqual([
      "/pipelines",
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
      <PipelinePage />
    </Params>,
  );
}

describe("one pipeline: the picture, the file and the options", () => {
  it("says what the pipeline does in one sentence, and draws the steps from the file", async () => {
    openPipeline("checkout-build");
    expect(await screen.findByRole("heading", { level: 1, name: "checkout-build" })).toBeTruthy();
    expect(screen.getByText(/^On every push and every pull request: fetch the code, then lint and test/)).toBeTruthy();
    const steps = screen.getByRole("region", { name: "Runway of checkout build and test" });
    expect(within(steps).getByRole("group", { name: "Together" })).toBeTruthy();
    expect(within(steps).getByText("From the project")).toBeTruthy();
    expect(screen.getByRole("button", { name: "Run" })).toBeTruthy();
    expect(screen.queryByRole("region", { name: "Unsaved changes" })).toBeNull();
    expect(screen.getByText("Sample data")).toBeTruthy();
  });

  it("opens a step's main options, edits the file in place, and sums up the change", async () => {
    openPipeline("catalog-build");
    const test = await screen.findByRole("button", { name: /^test/ });
    fireEvent.click(test);
    const panel = screen.getByRole("complementary", { name: "Options of test" });
    expect(within(panel).queryByLabelText("Time limit (minutes)")).toBeNull();
    fireEvent.change(within(panel).getByLabelText("Coverage at least (%)"), { target: { value: "85" } });
    const bar = screen.getByRole("region", { name: "Unsaved changes" });
    expect(bar.textContent).toContain("test: coverage at least 80% → 85%");
    fireEvent.click(within(panel).getByRole("button", { name: "More options" }));
    expect(within(panel).getByLabelText("Time limit (minutes)")).toBeTruthy();
    fireEvent.click(within(panel).getByRole("button", { name: "Show in the file" }));
    const file = screen.getByLabelText("The file") as HTMLTextAreaElement;
    expect(file.value).toContain("coverage: 85");
    expect(file.value).toContain("# lint and test do not depend on each other");
    expect(document.querySelectorAll(".code-line.changed")).toHaveLength(1);
    fireEvent.click(screen.getByRole("button", { name: "See the change" }));
    expect(screen.getByLabelText("The change in the file").textContent).toContain("+         coverage: 85");
    fireEvent.click(screen.getByRole("button", { name: "Discard" }));
    expect(screen.queryByRole("region", { name: "Unsaved changes" })).toBeNull();
  });

  it("moves a step with the buttons, together with the one before, adds one and removes one", async () => {
    openPipeline("catalog-build");
    fireEvent.click(await screen.findByRole("button", { name: /^build image/ }));
    const panel = () => screen.getByRole("complementary", { name: /Options of/ });
    fireEvent.click(within(panel()).getByRole("button", { name: "Move up" }));
    expect(screen.getByRole("region", { name: "Unsaved changes" }).textContent).toContain("steps reordered");
    fireEvent.click(within(panel()).getByRole("button", { name: "Run together with the step before" }));
    expect(screen.getAllByRole("group", { name: "Together" })).toHaveLength(2);
    fireEvent.click(within(panel()).getByRole("button", { name: "Remove" }));
    expect(screen.getByRole("region", { name: "Unsaved changes" }).textContent).toContain("build image removed");
    fireEvent.click(screen.getAllByRole("button", { name: "Add a step here" })[2] as HTMLElement);
    fireEvent.click(screen.getByRole("button", { name: "Scan" }));
    expect(screen.getByRole("region", { name: "Unsaved changes" }).textContent).toContain("scan image added");
    expect(screen.getByRole("complementary", { name: "Options of scan image" })).toBeTruthy();
    fireEvent.click(within(panel()).getByRole("button", { name: "Close the options" }));
    expect(screen.queryByRole("complementary")).toBeNull();
  });

  it("moves a step by dragging it to a gap or onto another step", async () => {
    openPipeline("catalog-build");
    const build = await screen.findByRole("button", { name: /^build image/ });
    const store: Record<string, string> = {};
    const transfer = { setData: (k: string, v: string) => (store[k] = v), getData: (k: string) => store[k] ?? "" };
    fireEvent.dragStart(build, { dataTransfer: transfer });
    fireEvent.drop(screen.getAllByRole("button", { name: "Add a step here" })[1] as HTMLElement, {
      dataTransfer: transfer,
    });
    expect(screen.getByRole("region", { name: "Unsaved changes" }).textContent).toContain("steps reordered");
    const push = screen.getByRole("button", { name: /^push image/ });
    fireEvent.dragStart(push, { dataTransfer: transfer });
    fireEvent.dragOver(screen.getByRole("button", { name: /^fetch the code/ }), { dataTransfer: transfer });
    fireEvent.drop(screen.getByRole("button", { name: /^fetch the code/ }), { dataTransfer: transfer });
    expect(screen.getAllByRole("group", { name: "Together" }).length).toBeGreaterThan(0);
  });

  it("commits the change to the sample repository and says so, and shows the flags first", async () => {
    openPipeline("identity-build");
    fireEvent.click(await screen.findByRole("button", { name: /^deploy to development/ }));
    fireEvent.change(screen.getByLabelText("Where"), { target: { value: "production" } });
    fireEvent.click(screen.getByRole("button", { name: "See the change" }));
    expect(
      within(screen.getByRole("list", { name: "Look at these first" })).getByText(
        "deploys to production without an approval before it",
      ),
    ).toBeTruthy();
    fireEvent.click(screen.getByRole("button", { name: "Commit…" }));
    const dialog = await screen.findByRole("dialog", { hidden: true });
    fireEvent.click(within(dialog).getByRole("button", { name: "Commit", hidden: true }));
    expect((await screen.findByRole("status")).textContent).toContain(
      "Saved to the sample repository on this page only",
    );
    expect(screen.queryByRole("region", { name: "Unsaved changes" })).toBeNull();
    await waitFor(async () =>
      expect((await samplePipelines.get("identity-build", signal))?.text).toContain("environment: production"),
    );
    cleanup();
    openPipeline("identity-build");
    expect(await screen.findByRole("button", { name: /^deploy to development/ })).toBeTruthy();
  });

  it("shows the runs tab, and a pipeline or run that is not there", async () => {
    openPipeline("checkout-build", "?tab=runs");
    const runs = await screen.findByRole("list", { name: "Runs of checkout-build" });
    expect(within(runs).getAllByRole("link")).toHaveLength(10);
    expect(within(runs).getAllByRole("link")[0]?.getAttribute("href")).toBe("/pipelines/checkout-build/runs/214");
    cleanup();
    openPipeline("nope");
    expect(await screen.findByRole("heading", { name: "No pipeline has this name" })).toBeTruthy();
    cleanup();
    render(
      <Params value={{ pipeline: "checkout-build", number: "9999x" }}>
        <RunPage />
      </Params>,
    );
    expect(await screen.findByRole("heading", { name: "No run has this number" })).toBeTruthy();
  });

  it("says when the file cannot be read", () => {
    render(<Editor name="x" saved="steps: [" onSave={() => undefined} />);
    expect(screen.getByRole("list", { name: "Problems in the file" })).toBeTruthy();
    expect(screen.getByLabelText("The file")).toBeTruthy();
    expect(screen.queryByRole("region", { name: /^Runway of/ })).toBeNull();
  });

  it("has no pipeline page without the flag", async () => {
    window.history.replaceState(null, "", "/pipelines/checkout-build");
    render(
      <Params value={{ pipeline: "checkout-build" }}>
        <PipelinePage />
      </Params>,
    );
    expect(await screen.findByRole("heading", { name: "No pipeline has this name" })).toBeTruthy();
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
  it("shows a pipeline with no run yet, in the list and on its runs tab", async () => {
    vi.stubEnv("VITE_SAMPLE_DATA", "1");
    await signedIn({});
    render(<PipelinesList />);
    const link = await screen.findByRole("link", { name: "delivery-docs-build" });
    expect(within(link.closest("li") as HTMLElement).getByText("No run yet")).toBeTruthy();
    cleanup();
    openPipeline("delivery-docs-build", "?tab=runs");
    expect(await screen.findByRole("heading", { name: "No run yet" })).toBeTruthy();
  });

  it("starts a run from the header with a sample notice, and says when its file cannot be read", async () => {
    openPipeline("reports-console-build");
    fireEvent.click(await screen.findByRole("button", { name: "Run" }));
    expect((await screen.findByRole("status")).textContent).toContain("no run was started");
    fireEvent.click(screen.getByRole("button", { name: "Dismiss this notice" }));
    cleanup();
    samplePipelines.save("reports-console-build", "steps: [");
    openPipeline("reports-console-build");
    expect(await screen.findByText("The file cannot be read as a pipeline.")).toBeTruthy();
  });

  it("opens a step from the project without a way to remove it, and edits choices, names and conditions", async () => {
    openPipeline("delivery-build");
    fireEvent.click(await screen.findByRole("button", { name: /no new critical or high findings/ }));
    const panel = screen.getByRole("complementary", { name: /Options of no new critical/ });
    expect(within(panel).getByText(/comes from the project/)).toBeTruthy();
    expect(within(panel).queryByRole("button", { name: "Remove" })).toBeNull();
    fireEvent.change(within(panel).getByLabelText("Fail on"), { target: { value: "medium" } });
    expect(screen.getByRole("region", { name: "Unsaved changes" }).textContent).toContain("fail on high → medium");
    fireEvent.change(within(panel).getByLabelText("Fail on"), { target: { value: "" } });
    expect(screen.getByRole("region", { name: "Unsaved changes" }).textContent).toContain("fail on high → none");
    fireEvent.change(within(panel).getByLabelText("Name"), { target: { value: "gate" } });
    fireEvent.click(within(panel).getByRole("button", { name: "More options" }));
    fireEvent.change(within(panel).getByLabelText("Only when"), { target: { value: "only on main" } });
    fireEvent.change(within(panel).getByLabelText("Only when"), { target: { value: "" } });
    fireEvent.click(within(panel).getByRole("button", { name: "Fewer options" }));
    expect(within(panel).queryByLabelText("Only when")).toBeNull();
  });

  it("edits a text option, a number that is not a number, and moves the first and last steps", async () => {
    openPipeline("delivery-build");
    fireEvent.click(await screen.findByRole("button", { name: /^fetch the code/ }));
    const panel = () => screen.getByRole("complementary", { name: /Options of/ });
    expect(within(panel()).getByRole("button", { name: "Move up" }).hasAttribute("disabled")).toBe(true);
    expect(
      within(panel()).getByRole("button", { name: "Run together with the step before" }).hasAttribute("disabled"),
    ).toBe(true);
    fireEvent.change(within(panel()).getByLabelText("Command"), { target: { value: "git clone" } });
    fireEvent.change(within(panel()).getByLabelText("Command"), { target: { value: "" } });
    fireEvent.click(screen.getByRole("button", { name: /^lint/ }));
    fireEvent.click(within(panel()).getByRole("button", { name: "Move down" }));
    fireEvent.click(screen.getByRole("button", { name: /^push image/ }));
    expect(within(panel()).getByRole("button", { name: "Move down" }).hasAttribute("disabled")).toBe(true);
    fireEvent.click(screen.getByRole("button", { name: /^test/ }));
    fireEvent.change(within(panel()).getByLabelText("Coverage at least (%)"), { target: { value: "abc" } });
    fireEvent.click(within(panel()).getByRole("button", { name: "Show in the file" }));
    expect((screen.getByLabelText("The file") as HTMLTextAreaElement).value).toContain("coverage: abc");
  });
});
