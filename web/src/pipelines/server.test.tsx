import { readdirSync, readFileSync } from "node:fs";
import path from "node:path";
import { act, cleanup, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";
import { memberSession } from "../access/memberSession.ts";
import { fakeServer, problem, type Reply } from "../api/testing.server.ts";
import { ErrorBoundary } from "../app/ErrorBoundary.tsx";
import { LazyPipeline, LazyRun, LazySampleRun } from "../app/lazyPages.tsx";
import { Params } from "../app/router.ts";
import { asMember } from "../pages/testing.member.ts";
import { pipelineAddress, runAddress } from "./addresses.ts";
import { type Chunk, joined, trimmed } from "./log.ts";
import { PipelinesList } from "./PipelinesList.tsx";
import { pipelineListPages, pipelineSamplePages, pipelineServerPages } from "./pages.ts";
import { usePoller } from "./poll.ts";
import {
  artifactAddress,
  idPattern,
  latestAttempts,
  namePattern,
  numberPattern,
  refPattern,
  repositoryToRead,
} from "./reads.ts";
import { layersOf, readRunway } from "./runway.ts";
import { ServerPipeline } from "./ServerPipeline.tsx";
import { ServerRun } from "./ServerRun.tsx";
import { refWords, stateWords } from "./words.ts";

// The page asks again every few seconds while something runs; the tests ask in tens of milliseconds, and one of them keeps the real
// numbers to the contract's calm.
vi.mock("./poll.ts", async (original) => ({
  ...(await original<typeof import("./poll.ts")>()),
  stepsEvery: 20,
  logEvery: 20,
  catchUp: 5,
  listEvery: 20,
}));

afterEach(() => {
  cleanup();
  vi.useRealTimers();
  vi.unstubAllEnvs();
  vi.unstubAllGlobals();
  window.history.replaceState(null, "", "/");
});

const org = "/v1/organizations/acme";
const pid = "0190a1b2-c3d4-7e5f-8a9b-0c1d2e3f4a80";
const fid = "0190a1b2-c3d4-7e5f-8a9b-0c1d2e3f4a90";
const aid = "0190a1b2-c3d4-7e5f-8a9b-0c1d2e3f4ab0";
const sha = "3f2a1b4c".repeat(5);
const file = `pipeline: build
on:
  push: {}
steps:
  test:
    description: Run the unit tests
    run: go test ./...
  scan:
    needs: test
    run: ./scan
  publish:
    needs: [test, scan]
    run: ./push
`;

const pipeline = (extra: object = {}) => ({
  id: pid,
  name: "payments",
  repository_url: "https://git.example.com/acme/payments.git",
  repository_id: "0190a1b2-c3d4-7e5f-8a9b-0c1d2e3f4a70",
  default_branch: "main",
  definition_path: ".launchway/pipeline.yaml",
  settings: {},
  archived: false,
  can: { run: true },
  created_at: "2026-01-01T00:00:00Z",
  updated_at: "2026-01-02T00:00:00Z",
  ...extra,
});
const flight = (n: number, extra: object = {}) => ({
  id: n === 7 ? fid : `0190a1b2-c3d4-7e5f-8a9b-0c1d2e3f4a${String(10 + n)}`,
  pipeline_id: pid,
  number: n,
  status: "succeeded",
  ref: "main",
  commit: sha,
  started_by: { kind: "person", id: "0190a1b2-c3d4-7e5f-8a9b-0c1d2e3f4a60" },
  cancel_requested: false,
  allowed_failures: 0,
  deadline: "2027-01-01T00:00:00Z",
  created_at: "2026-03-01T10:00:00Z",
  started_at: "2026-03-01T10:00:05Z",
  finished_at: "2026-03-01T10:02:10Z",
  ...extra,
});
const step = (name: string, status: string, extra: object = {}) => ({
  id: `0190a1b2-c3d4-7e5f-8a9b-0c1d2e3f4aa${name.length}`,
  step: name,
  attempt: 1,
  status,
  needs: [],
  has_log: true,
  log_bytes: 10,
  log_complete: true,
  artifacts: 0,
  started_at: "2026-03-01T10:00:05Z",
  finished_at: "2026-03-01T10:00:35Z",
  ...extra,
});
const logText = (text: string, extra: object = {}) => ({
  attempt: 1,
  offset: 0,
  next_offset: new TextEncoder().encode(text).length,
  size: new TextEncoder().encode(text).length,
  complete: true,
  untrusted: true,
  source: "step output",
  text,
  ...extra,
});
const artifact = (name: string, extra: object = {}) => ({
  id: aid,
  step: "publish",
  attempt: 1,
  name,
  files: 2,
  bytes: 10240,
  created_at: "2026-03-01T10:02:00Z",
  expired: false,
  quarantined: false,
  manifest: [],
  ...extra,
});

const repoBlob = `${org}/git/repositories/payments/blob?ref=main&path=.launchway%2Fpipeline.yaml`;
const blob = (content: string, extra: object = {}) => ({
  commit: sha,
  path: ".launchway/pipeline.yaml",
  id: sha,
  mode: "100644",
  kind: "file",
  size: content.length,
  binary: false,
  truncated: false,
  encoding: "utf8",
  content,
  ...extra,
});

const pipelineRoutes: Readonly<Record<string, Reply | readonly Reply[]>> = {
  [`POST ${org}/pipelines/validate`]: { status: 200, body: { valid: true, problems: [] } },
  [`GET ${org}/pipelines/payments`]: { status: 200, body: pipeline() },
  [`GET ${repoBlob}`]: { status: 200, body: blob(file) },
  [`GET ${org}/pipelines/payments/flights?limit=25`]: {
    status: 200,
    body: {
      items: [flight(8, { status: "failed", ref: "release/1", started_by: { kind: "system", id: pid } }), flight(7)],
    },
  },
};

async function openPipeline(
  address: string,
  routes: Readonly<Record<string, Reply | readonly Reply[]>> = {},
  name = "payments",
) {
  window.history.replaceState(null, "", address);
  const sent = fakeServer({ ...asMember, ...pipelineRoutes, ...routes });
  await memberSession.read();
  render(
    <Params value={{ pipeline: name }}>
      <ServerPipeline />
    </Params>,
  );
  return sent;
}

const runRoutes = (extra: Readonly<Record<string, Reply | readonly Reply[]>> = {}) => ({
  [`GET ${org}/pipelines/payments`]: { status: 200, body: pipeline() },
  [`GET ${org}/flights/${fid}`]: { status: 200, body: flight(7) },
  [`GET ${org}/flights/${fid}/steps?limit=200`]: {
    status: 200,
    body: {
      items: [
        step("publish", "succeeded", { needs: ["scan", "test"] }),
        step("scan", "failed", { needs: ["test"], exit_code: 2 }),
        step("test", "succeeded"),
      ],
    },
  },
  [`GET ${org}/flights/${fid}/artifacts?limit=50`]: {
    status: 200,
    body: { items: [artifact("dist")], source: "step output", untrusted: true },
  },
  [`GET ${org}/flights/${fid}/steps/scan/log-text?attempt=1&tail=65536`]: {
    status: 200,
    body: logText("scan failed\n"),
  },
  [`GET ${org}/flights/${fid}/steps/test/log-text?attempt=1&tail=65536`]: { status: 200, body: logText("all ok\n") },
  [`GET ${org}/flights/${fid}/steps/publish/log-text?attempt=1&tail=65536`]: { status: 200, body: logText("pushed\n") },
  ...extra,
});

async function openRun(
  address = `/pipelines/payments/runs/7?flight=${fid}`,
  routes: Readonly<Record<string, Reply | readonly Reply[]>> = {},
  params: Readonly<Record<string, string>> = { pipeline: "payments", number: "7" },
) {
  window.history.replaceState(null, "", address);
  const sent = fakeServer({ ...asMember, ...runRoutes(), ...routes });
  await memberSession.read();
  render(
    <Params value={params}>
      <ServerRun />
    </Params>,
  );
  return sent;
}

const pause = (ms: number) => new Promise((resolve) => setTimeout(resolve, ms));
const requests = (sent: { route: string }[], part: string) => sent.filter((s) => s.route.includes(part));

const away = { [`GET ${org}/pipelines/payments`]: { status: 200, body: pipeline({ repository_id: undefined }) } };
const fileRoute = `GET ${org}/pipelines/payments/file`;
const stationFile = (extra: object = {}) => ({
  path: ".launchway/pipeline.yaml",
  form: "file",
  text: file,
  ref: "main",
  ref_kind: "branch",
  commit: sha,
  read_at: "2026-03-01T10:00:00Z",
  flight: { id: fid, number: 7 },
  check: {
    valid: true,
    name: "payments",
    problems: [],
    graph: {
      stages: [["test"], ["publish"]],
      starts_on: ["push"],
      steps: [
        { name: "test", kind: "step", needs: [] },
        { name: "publish", kind: "step", needs: ["test"], condition: "branch", description: "Send it out" },
      ],
    },
  },
  ...extra,
});

describe("the registration and the contract", () => {
  it("serves a pipeline's page and a run's page on real data, the sample pages beside them", () => {
    expect(pipelineServerPages.map((p) => p.path)).toEqual([
      "/pipelines/:pipeline",
      "/pipelines/:pipeline/runs/:number",
    ]);
    expect(pipelineSamplePages.map((p) => p.path)).toEqual([
      "/pipelines/:pipeline",
      "/pipelines/:pipeline/runs/:number",
    ]);
    expect(pipelineListPages.map((p) => p.path)).toEqual(["/pipelines", "/new-pipeline"]);
  });

  it("holds the patterns the contract has for a name and an id", () => {
    const yaml = readFileSync(path.join(process.cwd(), "..", "api", "openapi.yaml"), "utf8");
    const pattern = (param: string) => new RegExp(`\\n    ${param}:\\n[\\s\\S]*?pattern: (\\S+)`).exec(yaml)?.[1];
    expect(pattern("PipelineName")).toBe(namePattern.source);
    expect(pattern("StepName")).toBe(namePattern.source);
    expect(pattern("GitRepositoryName")).toBe(namePattern.source);
    expect(pattern("FlightID")).toBe(idPattern.source);
    expect(pattern("ArtifactID")).toBe(idPattern.source);
    expect(/FlightStart:[\s\S]*?maxLength: 256/.test(yaml)).toBe(true);
    expect(refPattern.test("release/1.2+rc@x")).toBe(true);
    expect(numberPattern.test("7")).toBe(true);
    expect(numberPattern.test("0")).toBe(false);
  });

  it("takes the name of a repository from the address of a pipeline, when it is one the contract allows", () => {
    expect(repositoryToRead("https://git.example.com/acme/payments.git")).toBe("payments");
    expect(repositoryToRead("git@host:acme/payments.v2/")).toBe("payments.v2");
    expect(repositoryToRead("https://git.example.com/acme/..")).toBeNull();
    expect(repositoryToRead("")).toBeNull();
  });

  it("writes the addresses of a pipeline, a run and an artifact", () => {
    expect(pipelineAddress("a b", "x/y")).toBe("/pipelines/a%20b?ref=x%2Fy");
    expect(runAddress("a", 3, fid)).toBe(`/pipelines/a/runs/3?flight=${fid}`);
    expect(artifactAddress("acme", fid, aid)).toBe(`/v1/organizations/acme/flights/${fid}/artifacts/${aid}`);
  });

  it("makes each row of the list open its pipeline", async () => {
    fakeServer({
      ...asMember,
      [`GET ${org}/pipelines?limit=25`]: { status: 200, body: { items: [pipeline()] } },
      [`GET ${org}/pipelines/payments/flights?limit=10`]: { status: 200, body: { items: [flight(7)] } },
    });
    await memberSession.read();
    render(<PipelinesList />);
    const link = await screen.findByRole("link", { name: /payments/ });
    expect(link.getAttribute("href")).toBe("/pipelines/payments");
  });
});

describe("reading the pipeline file", () => {
  it("lays steps out by what they wait for", () => {
    const rows = layersOf([
      { name: "join", needs: ["right", "left"] },
      { name: "left", needs: ["prepare"] },
      { name: "right", needs: ["prepare"] },
      { name: "prepare", needs: [] },
    ]);
    expect(rows.map((r) => r.map((s) => s.name))).toEqual([["prepare"], ["left", "right"], ["join"]]);
    const ring = layersOf([
      { name: "a", needs: ["b"] },
      { name: "b", needs: ["a"] },
    ]);
    expect(ring.flat()).toHaveLength(2);
  });

  it.each([
    ["a: [", /./],
    ["steps: {}", /no steps/],
    ["- a", /not a key of a mapping/],
    ["steps:\n\ta: { run: x }", /tab/],
    ["steps:\n  a: { run: x }\n---\nsteps: {}", /more than one YAML document/],
    ["steps:\n  a: { run: x, needs: [b }", /./],
    ["steps:\n  a: { needs: nope }", /waits for nope/],
    ["steps:\n  a: 3", /step a is not a mapping/],
    ["x: &r [1]\nsteps:\n  a: *r", /./],
  ])("says why %j cannot be drawn", (text, why) => {
    const read = readRunway(text);
    expect(read.ok).toBe(false);
    expect(read.ok ? "" : read.message).toMatch(why);
  });

  it("reads the format of the server's own file", () => {
    const read = readRunway(file);
    expect(read.ok && read.definition.blocks.map((b) => b.steps.map((s) => s.name))).toEqual([
      ["test"],
      ["scan"],
      ["publish"],
    ]);
    expect(read.ok && read.definition.starts).toEqual(["push"]);
    expect(read.ok && read.definition.name).toBe("build");
    expect(read.ok && read.definition.blocks[0]?.steps[0]?.description).toBe("Run the unit tests");
  });

  const fixtures = path.join(process.cwd(), "..", "modules", "pipelines", "definition", "testdata", "valid");
  const names = readdirSync(fixtures).filter((f) => f.endsWith(".yaml"));

  it("has the server's own valid files to read", () => {
    expect(names.length).toBeGreaterThan(5);
  });

  it.each(names)("draws the same steps in the same rows as the server reads from %s", (name) => {
    const text = readFileSync(path.join(fixtures, name), "utf8");
    const normal = JSON.parse(readFileSync(path.join(fixtures, name.replace(/\.yaml$/, ".json")), "utf8")) as {
      steps: { name: string; needs: string[] }[];
    };
    const want = layersOf(normal.steps).map((row) => row.map((s) => s.name).sort());
    const read = readRunway(text);
    expect(read.ok ? read.definition.blocks.map((b) => b.steps.map((s) => s.name).sort()) : read.message).toEqual(want);
  });

  it("reads comments, quotes, lists with dashes and text blocks the way the format writes them", () => {
    const read = readRunway(
      [
        "# a comment",
        'pipeline: "quoted"  # another',
        "on:",
        "  push: { branches: [main] }",
        "  pull_request:",
        "steps:",
        "  one:",
        "    description: 'Say: hello # not a comment'",
        "    run: |",
        "      needs: nothing",
        "      - not a list",
        "  two:",
        "    needs:",
        "      - one",
        "    when:",
        "      if: a == 'b'",
        "    run: x",
        '  three: { needs: [one, "two"], run: y }',
        "",
      ].join("\n"),
    );
    expect(read.ok && read.definition.blocks.map((b) => b.steps.map((s) => s.name))).toEqual([
      ["one"],
      ["two"],
      ["three"],
    ]);
    expect(read.ok && read.definition.starts).toEqual(["push", "pull_request"]);
    expect(read.ok && read.definition.name).toBe("quoted");
    expect(read.ok && read.definition.blocks[0]?.steps[0]?.description).toBe("Say: hello # not a comment");
    expect(read.ok && read.definition.blocks[1]?.steps[0]?.when).toBe("only on a condition");
  });

  it("says when a step runs after a failure, and draws it below what it waits for", () => {
    const read = readRunway(
      [
        "steps:",
        "  - { name: build, image: registry.example/tool:1, run: x }",
        "  - parallel:",
        "      - { name: tell, when: failed, run: x }",
        "      - { name: publish, run: x }",
        "  - name: clean",
        "    when:",
        "      after: always",
        "      if: flight.branch == 'main'",
        "    run: x",
        "",
      ].join("\n"),
    );
    expect(read.ok && read.graph.steps.map((s) => s.needs)).toEqual([[], ["build"], ["build"], ["tell", "publish"]]);
    const drawn = read.ok ? read.definition.blocks.flatMap((b) => b.steps.map((s) => s.when)) : [];
    expect(drawn).toEqual([null, "only after a failure", null, "always, also after a failure; only on a condition"]);
    const other = readRunway("steps:\n  a: { run: x, when: never }\n");
    expect(other.ok ? "" : other.message).toMatch(/when the step a runs/);
    const alone = readRunway("steps:\n  a: { run: x, when: failed }\n");
    expect(alone.ok ? "" : alone.message).toMatch(/no step comes before a/);
  });

  it("refuses a step written twice and a needs that is not a name", () => {
    const twice = readRunway("steps:\n  a: { run: x }\n  a: { run: y }\n");
    expect(twice.ok ? "" : twice.message).toMatch(/written twice/);
    const odd = readRunway("steps:\n  a: { run: x, needs: { b: c } }\n");
    expect(odd.ok ? "" : odd.message).toMatch(/needs of the step a are not/);
  });
});

describe("the page of a pipeline", () => {
  it("shows its name, the runway drawn from its file, the file to edit, and a link to it in the repository", async () => {
    const sent = await openPipeline("/pipelines/payments?view=both");
    expect(await screen.findByRole("heading", { level: 1, name: "payments" })).toBeTruthy();
    const runway = await screen.findByRole("region", { name: "Runway of build" });
    expect(
      within(runway)
        .getAllByText(/^(test|scan|publish)$/)
        .map((n) => n.textContent),
    ).toEqual(["test", "scan", "publish"]);
    expect(within(runway).getByText("Starts on push")).toBeTruthy();
    expect((screen.getByLabelText("The file") as HTMLTextAreaElement).value).toContain("go test ./...");
    const edit = screen.getByRole("link", { name: /open \.launchway\/pipeline\.yaml in payments/ });
    expect(edit.getAttribute("href")).toBe("/repositories/payments?ref=main&file=.launchway%2Fpipeline.yaml");
    expect(screen.queryByRole("button", { name: /save/i })).toBeNull();
    await waitFor(() => expect(requests(sent, "/pipelines/validate")).toHaveLength(1));
    expect(requests(sent, "/pipelines/validate")[0]).toMatchObject({
      body: { definition: file, path: ".launchway/pipeline.yaml", pipeline: "payments" },
    });
    // The server refuses a key on a check.
    expect(sent.find((r) => r.route.includes("/pipelines/validate"))?.headers.get("Idempotency-Key")).toBeNull();
  });

  it("lists the runs newest first, each a link with its state in words and no icon", async () => {
    await openPipeline("/pipelines/payments?tab=runs");
    const list = await screen.findByRole("list", { name: "Runs of payments, newest first" });
    const rows = within(list).getAllByRole("link");
    expect(rows.map((r) => r.textContent?.slice(0, 5))).toEqual(["Run 8", "Run 7"]);
    expect(rows[0]?.getAttribute("href")).toBe(runAddress("payments", 8, flight(8).id));
    expect(rows[0]?.textContent).toContain("Failed, started by the system, release/1, 3f2a1b4c");
    expect(rows[1]?.textContent).toContain("Passed, started by a person, main, 3f2a1b4c, 2 min 5 s");
    expect(list.querySelector("svg, img, .pill")).toBeNull();
  });

  it("never lists a run that went on without a failed step as a plain success", () => {
    expect(stateWords({ status: "succeeded", allowed_failures: 2 })).toBe("Passed, 2 failed (allowed)");
    expect(stateWords({ status: "succeeded", allowed_failures: 0 })).toBe("Passed");
  });

  it("names a run of a pull request by the pull request, and any other by its ref", () => {
    const pull_request = { number: 12, head: sha, into: "main", base: sha, proposed: false };
    expect(refWords({ ref: "refs/launchway/pull/12/merge", pull_request })).toBe("pull request #12 into main");
    expect(refWords({ ref: "release/1" })).toBe("release/1");
  });

  it("reads older runs by the cursor the server gave", async () => {
    const sent = await openPipeline("/pipelines/payments?tab=runs", {
      [`GET ${org}/pipelines/payments/flights?limit=25`]: {
        status: 200,
        body: { items: [flight(8)], next_cursor: "c2" },
      },
      [`GET ${org}/pipelines/payments/flights?limit=25&cursor=c2`]: { status: 200, body: { items: [flight(7)] } },
    });
    fireEvent.click(await screen.findByRole("button", { name: "Show older runs" }));
    await screen.findByRole("link", { name: /Run 7/ });
    expect(requests(sent, "cursor=c2")).toHaveLength(1);
    expect(screen.getAllByRole("link", { name: /^Run \d/ })).toHaveLength(2);
  });

  it("says there is no run yet", async () => {
    await openPipeline("/pipelines/payments?tab=runs", {
      [`GET ${org}/pipelines/payments/flights?limit=25`]: { status: 200, body: { items: [] } },
    });
    expect(await screen.findByText("No run yet")).toBeTruthy();
  });

  it("says so, with the reason, when the runway cannot show the file, and keeps the file to edit", async () => {
    await openPipeline("/pipelines/payments", {
      [`GET ${repoBlob}`]: { status: 200, body: blob("steps:\n  a: { needs: nope }\n") },
    });
    expect(await screen.findByText(/The runway cannot show this file: the step a waits for nope/)).toBeTruthy();
    expect(screen.queryByRole("region", { name: /Runway of/ })).toBeNull();
    expect((screen.getByLabelText("The file") as HTMLTextAreaElement).value).toContain("nope");
  });

  it("names the permission when the file may not be read, and says it is not found when it is not there", async () => {
    await openPipeline("/pipelines/payments", { [`GET ${repoBlob}`]: problem(403, "forbidden") });
    expect(await screen.findByText(/needs the git\.read permission/)).toBeTruthy();
    cleanup();
    await openPipeline("/pipelines/payments", { [`GET ${repoBlob}`]: problem(404, "not_found") });
    expect(await screen.findByRole("heading", { name: "The pipeline file was not found" })).toBeTruthy();
    expect(screen.getByRole("link", { name: /open \.launchway\/pipeline\.yaml in payments/ })).toBeTruthy();
  });

  it("does not draw a runway of more steps than a person can read, and shows the file", async () => {
    const many = `steps:\n${Array.from({ length: 201 }, (_, i) => `  s${i}: { run: x }`).join("\n")}\n`;
    await openPipeline("/pipelines/payments", { [`GET ${repoBlob}`]: { status: 200, body: blob(many) } });
    expect(await screen.findByText(/more than 200 steps, more than the picture draws/)).toBeTruthy();
  });

  it("refuses a file longer than the server reads before it reads its text, and names the limit", async () => {
    await openPipeline("/pipelines/payments", {
      [`GET ${repoBlob}`]: { status: 200, body: blob(file, { size: 262_145, truncated: true, content: undefined }) },
    });
    expect(await screen.findByText(/262,145 bytes long and the longest the server reads is 262,144/)).toBeTruthy();
    expect(screen.queryByRole("region", { name: /Runway of/ })).toBeNull();
  });

  it("names a pipeline whose file writes no name as the server does, from the file's path", async () => {
    const nightly = ".launchway/pipelines/nightly.yaml";
    await openPipeline("/pipelines/payments", {
      [`GET ${org}/pipelines/payments`]: { status: 200, body: pipeline({ definition_path: nightly }) },
      [`GET ${org}/git/repositories/payments/blob?ref=main&path=.launchway%2Fpipelines%2Fnightly.yaml`]: {
        status: 200,
        body: blob("steps:\n  a: { image: x, run: y }\n", { path: nightly }),
      },
    });
    expect(await screen.findByRole("region", { name: "Runway of nightly" })).toBeTruthy();
    cleanup();
    await openPipeline("/pipelines/payments", {
      [`GET ${repoBlob}`]: { status: 200, body: blob("steps:\n  a: { image: x, run: y }\n") },
    });
    expect(await screen.findByRole("region", { name: "Runway of default" })).toBeTruthy();
  });

  it("says a file the server shows only the start of, or a binary one, is not drawn", async () => {
    await openPipeline("/pipelines/payments", {
      [`GET ${repoBlob}`]: { status: 200, body: blob(file, { truncated: true }) },
    });
    expect(await screen.findByText(/The runway is not drawn/)).toBeTruthy();
  });

  it("says a pipeline is not found, or may not be read", async () => {
    await openPipeline("/pipelines/payments", { [`GET ${org}/pipelines/payments`]: problem(404, "not_found") });
    expect(await screen.findByRole("heading", { name: "This pipeline was not found" })).toBeTruthy();
    cleanup();
    await openPipeline("/pipelines/payments", { [`GET ${org}/pipelines/payments`]: problem(403, "forbidden") });
    expect(await screen.findByText(/needs the pipelines\.read permission/)).toBeTruthy();
  });

  it("shows the file a Station read, its runway, its commit and the run it came from", async () => {
    const sent = await openPipeline("/pipelines/payments", {
      ...away,
      [fileRoute]: { status: 200, body: stationFile() },
    });
    expect(await screen.findByRole("region", { name: "Runway of payments" })).toBeTruthy();
    expect(screen.getByRole("link", { name: "run 7" })).toBeTruthy();
    expect(screen.getByTitle(sha).textContent).toBe(sha.slice(0, 8));
    expect(screen.getByText(/edited in its own repository/)).toBeTruthy();
    expect(screen.queryByRole("button", { name: /Save/ })).toBeNull();
    expect(requests(sent, "/blob")).toHaveLength(0);
  });

  it("lists the problems of a file elsewhere, and draws no runway from one that does not read", async () => {
    await openPipeline("/pipelines/payments", {
      ...away,
      [fileRoute]: {
        status: 200,
        body: stationFile({
          commit: undefined,
          read_at: undefined,
          check: {
            valid: false,
            problems: [{ line: 3, message: "steps is empty.", suggestion: "Add a step." }, { message: "no name" }],
          },
        }),
      },
    });
    const list = await screen.findByRole("list", { name: "Problems in the file" });
    expect(list.textContent).toBe("Line 3: steps is empty. Add a step.no name");
    expect(screen.queryByRole("region", { name: /Runway of/ })).toBeNull();
  });

  it("says in one sentence that no run has read the file, with one button that runs it", async () => {
    const sent = await openPipeline("/pipelines/payments", {
      ...away,
      [`GET ${org}/pipelines/payments/flights?limit=25`]: { status: 200, body: { items: [] } },
      [fileRoute]: problem(404, "not_found"),
      [`POST ${org}/pipelines/payments/flights`]: { status: 201, body: flight(1) },
    });
    expect(await screen.findByText("No run has read this pipeline's file yet.")).toBeTruthy();
    expect(screen.queryByRole("button", { name: "Start a run at main" })).toBeNull();
    fireEvent.click(screen.getByRole("button", { name: "Run now" }));
    await waitFor(() => expect(sent.some((s) => s.route === `POST ${org}/pipelines/payments/flights`)).toBe(true));
  });

  it("says a file elsewhere may not be read", async () => {
    await openPipeline("/pipelines/payments?tab=definition", { ...away, [fileRoute]: problem(403, "forbidden") });
    expect(await screen.findByText(/needs the pipelines\.read permission/)).toBeTruthy();
  });

  it.each([
    "https://git.example.com/acme/..",
    "https://git.example.com/acme/.",
    "https://git.example.com/acme/a b.git",
    "",
  ])(
    "does not look up a repository whose address gives no name the contract allows (%j): a Station's reading is shown",
    async (url) => {
      const sent = await openPipeline("/pipelines/payments?ref=main2&tab=definition", {
        [`GET ${org}/pipelines/payments`]: { status: 200, body: pipeline({ repository_url: url }) },
      });
      expect(await screen.findByText(/edited in its own repository/)).toBeTruthy();
      expect(screen.queryByText(/broken|RangeError/)).toBeNull();
      expect(sent.some((s) => s.route.includes("/git/"))).toBe(false);
      expect(screen.queryByRole("region", { name: /Runway of/ })).toBeNull();
    },
  );

  it("isolates each name from the file in a Name of its own: the steps, their descriptions, the refs and the commits", async () => {
    const odd = "\u202Eevil";
    await openPipeline("/pipelines/payments", {
      [`GET ${repoBlob}`]: {
        status: 200,
        body: blob(`steps:\n  a:\n    description: "${odd}"\n    run: x\n  b: { run: y, needs: a }\n`),
      },
      [`GET ${org}/pipelines/payments/flights?limit=25`]: {
        status: 200,
        body: { items: [flight(8, { ref: odd })] },
      },
    });
    const runway = await screen.findByRole("region", { name: "Runway of default" });
    const inBdi = (text: string) => [...runway.querySelectorAll("bdi")].map((b) => b.textContent).includes(text);
    expect(inBdi("a")).toBe(true);
    expect(inBdi("b")).toBe(true);
    expect(inBdi(odd)).toBe(true);
    expect(screen.getAllByText(/A name here holds hidden or direction-changing characters/)).toHaveLength(1);
    fireEvent.click(screen.getByRole("link", { name: /^Runs/ }));
    expect(screen.getByText(/A name here holds hidden or direction-changing characters/)).toBeTruthy();
    const row = within(await screen.findByRole("list", { name: "Runs of payments, newest first" })).getAllByRole(
      "link",
    )[0];
    const names = [...(row?.querySelectorAll("bdi") ?? [])].map((b) => b.textContent);
    expect(names).toEqual(expect.arrayContaining([odd, "3f2a1b4c", "started by a person"]));
    expect(row?.textContent).toContain(`started by a person, ${odd}, 3f2a1b4c`);
  });

  it("is quiet about an archived pipeline: it says so and offers no run", async () => {
    await openPipeline("/pipelines/payments", {
      [`GET ${org}/pipelines/payments`]: { status: 200, body: pipeline({ archived: true }) },
    });
    expect(await screen.findByText("Archived")).toBeTruthy();
    expect(screen.queryByRole("button", { name: "Start a run" })).toBeNull();
  });

  it.each(["..", ".", "a b", "%2e%2e", "-x", "a/b"])(
    "shows %j as not found without asking the server",
    async (name) => {
      const sent = await openPipeline("/pipelines/x", {}, name);
      expect(await screen.findByRole("heading", { name: "Pipeline not found" })).toBeTruthy();
      expect(sent.some((s) => s.route.includes("/pipelines/") || s.route.includes("/blob"))).toBe(false);
    },
  );
});

describe("starting a run", () => {
  const refs = `${org}/git/repositories/payments/refs`;
  const found = (...names: string[]): Reply => ({ status: 200, body: { items: names.map((name) => ({ name })) } });
  const lookup = (kind: "branch" | "tag", q: string, reply: Reply) => ({
    [`GET ${refs}?kind=${kind}&limit=100&q=${encodeURIComponent(q)}`]: reply,
  });
  const started = {
    [`POST ${org}/pipelines/payments/flights`]: { status: 201, body: flight(9, { status: "queued" }) },
  };

  it("offers no start to who the server says may not run the pipeline", async () => {
    await openPipeline("/pipelines/payments?ref=nowhere&tab=runs", {
      [`GET ${org}/pipelines/payments`]: { status: 200, body: pipeline({ can: { run: false } }) },
    });
    expect(await screen.findByRole("heading", { level: 1, name: "payments" })).toBeTruthy();
    await screen.findByRole("link", { name: /Run 7/ });
    expect(screen.queryByRole("button", { name: /Start a run/ })).toBeNull();
    expect(screen.queryByRole("note")).toBeNull();
  });

  it("starts at the default branch and opens the run, and the button names the ref", async () => {
    const sent = await openPipeline("/pipelines/payments", started);
    fireEvent.click(await screen.findByRole("button", { name: "Start a run at main" }));
    await waitFor(() => expect(window.location.pathname).toBe("/pipelines/payments/runs/9"));
    const post = sent.find((s) => s.route === `POST ${org}/pipelines/payments/flights`);
    expect(post?.body).toEqual({});
    expect(post?.headers.get("X-Launchway-CSRF")).toBe("1");
    expect(post?.headers.get("Idempotency-Key")).toBeTruthy();
    expect(window.location.search).toBe(`?flight=${flight(9).id}`);
    expect(requests(sent, "/refs")).toHaveLength(0);
  });

  it("starts at the ref of the address once the repository is found to have that branch", async () => {
    const sent = await openPipeline("/pipelines/payments?ref=release%2F1", {
      ...started,
      ...lookup("branch", "release/1", found("release/10", "release/1")),
    });
    const button = await screen.findByRole("button", { name: "Start a run at release/1" });
    expect(screen.getByRole("button", { name: "Branch or tag: release/1" })).toBeTruthy();
    expect(screen.queryByRole("note")).toBeNull();
    fireEvent.click(button);
    await waitFor(() => expect(sent.some((s) => s.route === `POST ${org}/pipelines/payments/flights`)).toBe(true));
    expect(sent.find((s) => s.route === `POST ${org}/pipelines/payments/flights`)?.body).toEqual({ ref: "release/1" });
  });

  it("finds a tag of that name when no branch has it", async () => {
    await openPipeline("/pipelines/payments?ref=v1.2", {
      ...lookup("branch", "v1.2", found()),
      ...lookup("tag", "v1.2", found("v1.2")),
    });
    expect(await screen.findByRole("button", { name: "Start a run at v1.2" })).toBeTruthy();
  });

  it("does not offer a run until the ref of the address is known to be there", async () => {
    const held: { answer?: (r: Response) => void } = {};
    window.history.replaceState(null, "", "/pipelines/payments?ref=late");
    fakeServer({ ...asMember, ...pipelineRoutes });
    const real = globalThis.fetch;
    vi.stubGlobal("fetch", (url: string, init: RequestInit) =>
      url.includes("/refs?")
        ? new Promise<Response>((resolve) => {
            held.answer = resolve;
          })
        : real(url, init),
    );
    await memberSession.read();
    render(
      <Params value={{ pipeline: "payments" }}>
        <ServerPipeline />
      </Params>,
    );
    await screen.findByRole("heading", { level: 1, name: "payments" });
    expect(screen.queryByRole("button", { name: /Start a run/ })).toBeNull();
    await waitFor(() => expect(held.answer).toBeDefined());
    held.answer?.(
      new Response(JSON.stringify({ items: [{ name: "late" }] }), {
        status: 200,
        headers: { "Content-Type": "application/json" },
      }),
    );
    expect(await screen.findByRole("button", { name: "Start a run at late" })).toBeTruthy();
  });

  it("ignores a ref the repository does not have, says so, and starts at the default branch", async () => {
    const sent = await openPipeline("/pipelines/payments?ref=nothing-here", {
      ...started,
      ...lookup("branch", "nothing-here", found("nothing-here-either")),
      ...lookup("tag", "nothing-here", found()),
    });
    expect((await screen.findByRole("note")).textContent).toMatch(
      /asks for the ref nothing-here, which is not a branch or a tag/,
    );
    fireEvent.click(await screen.findByRole("button", { name: "Start a run at main" }));
    await waitFor(() => expect(sent.some((s) => s.route === `POST ${org}/pipelines/payments/flights`)).toBe(true));
    expect(sent.find((s) => s.route === `POST ${org}/pipelines/payments/flights`)?.body).toEqual({});
  });

  it("ignores a ref it cannot check, and a ref that is not one at all", async () => {
    await openPipeline("/pipelines/payments?ref=x", {
      [`GET ${org}/pipelines/payments`]: { status: 200, body: pipeline({ repository_id: undefined }) },
      [`GET ${org}/pipelines/payments/file`]: { status: 200, body: stationFile() },
    });
    expect(await screen.findByRole("button", { name: "Start a run at main" })).toBeTruthy();
    expect(screen.getByRole("note").textContent).toMatch(/ref x/);
    cleanup();
    const sent = await openPipeline("/pipelines/payments?ref=..%2F..%20x");
    expect(await screen.findByRole("button", { name: "Start a run at main" })).toBeTruthy();
    expect(screen.getByRole("button", { name: "Branch or tag: main" })).toBeTruthy();
    expect(screen.getByRole("note").textContent).toMatch(/\.\.\/\.\. x/);
    expect(requests(sent, "/refs")).toHaveLength(0);
  });

  it("ignores a ref when the list of refs may not be read", async () => {
    await openPipeline("/pipelines/payments?ref=other", lookup("branch", "other", problem(403, "forbidden")));
    expect(await screen.findByRole("button", { name: "Start a run at main" })).toBeTruthy();
    expect(screen.getByRole("note").textContent).toMatch(/ref other/);
  });

  it("names the permission when a person may not start a run", async () => {
    await openPipeline("/pipelines/payments", {
      [`POST ${org}/pipelines/payments/flights`]: problem(403, "forbidden"),
    });
    fireEvent.click(await screen.findByRole("button", { name: "Start a run at main" }));
    expect(await screen.findByText(/needs the pipelines\.run permission/)).toBeTruthy();
    expect(screen.getByRole("heading", { name: "Your role does not let you start a run" })).toBeTruthy();
    expect(window.location.pathname).toBe("/pipelines/payments");
  });

  it("shows the server's own words when it refuses the run, and plain words for any other failure", async () => {
    await openPipeline("/pipelines/payments", {
      [`POST ${org}/pipelines/payments/flights`]: {
        status: 422,
        body: {
          type: "urn:launchway:problem:unprocessable",
          title: "unprocessable",
          status: 422,
          code: "unprocessable",
          detail: "the pipeline file has a step that waits for itself",
          request_id: "req-1",
        },
      },
    });
    fireEvent.click(await screen.findByRole("button", { name: "Start a run at main" }));
    expect(await screen.findByText("the pipeline file has a step that waits for itself")).toBeTruthy();
    expect(screen.queryByText(/pipelines\.run permission/)).toBeNull();
    cleanup();
    await openPipeline("/pipelines/payments", { [`POST ${org}/pipelines/payments/flights`]: problem(500, "internal") });
    fireEvent.click(await screen.findByRole("button", { name: "Start a run at main" }));
    expect(await screen.findByText("Something went wrong on the server")).toBeTruthy();
    expect(screen.queryByText(/pipelines\.run permission/)).toBeNull();
  });

  it("does not start a second run while the first is being asked for", async () => {
    const sent = await openPipeline("/pipelines/payments", started);
    const button = await screen.findByRole("button", { name: "Start a run at main" });
    fireEvent.click(button);
    fireEvent.click(button);
    await waitFor(() => expect(window.location.pathname).toBe("/pipelines/payments/runs/9"));
    expect(requests(sent, `POST ${org}/pipelines/payments/flights`)).toHaveLength(1);
  });
});

describe("the page of a run", () => {
  it("shows its state in words, who started it, the commit, the steps in order with their state and time, and artifacts", async () => {
    await openRun();
    expect(await screen.findByRole("heading", { level: 1, name: "Run 7" })).toBeTruthy();
    expect(await screen.findByText(/^Started by a person\. It took /)).toBeTruthy();
    expect(screen.getByRole("region", { name: "How this run stands" }).textContent).toContain("2 of 3 steps passed.");
    const runway = await screen.findByRole("region", { name: "Runway of payments" });
    const names = within(runway)
      .getAllByText(/^(test|scan|publish)$/)
      .map((n) => n.textContent);
    expect(names).toEqual(["test", "scan", "publish"]);
    expect(within(runway).getByText("Failed, exit code 2, 30 s")).toBeTruthy();
    expect(within(runway).getAllByText("Passed, 30 s")).toHaveLength(2);
    expect(runway.querySelector(".rw-start")?.textContent).toBe("Run 7 at main");
    const about = screen.getByRole("heading", { name: "This run" }).closest("section") as HTMLElement;
    expect(within(about).getByText("3f2a1b4c")).toBeTruthy();
    expect(within(about).getByText("2 min 5 s")).toBeTruthy();
    expect(
      within(about)
        .getByRole("link", { name: /at 3f2a1b4c$/ })
        .getAttribute("href"),
    ).toMatch(/^\/repositories\/payments\?ref=3f2a1b4c[0-9a-f]+&file=/);
    expect(screen.getByRole("link", { name: "payments" }).getAttribute("href")).toBe("/pipelines/payments");
  });

  it("opens the log of the step that failed, and another step's log when it is chosen", async () => {
    const sent = await openRun();
    expect(await screen.findByRole("heading", { name: "Log of scan" })).toBeTruthy();
    expect((await screen.findByRole("region", { name: "Output of scan" })).textContent).toBe("scan failed");
    expect(requests(sent, "/steps/test/log-text")).toHaveLength(0);
    fireEvent.click(screen.getByRole("button", { name: /^test/ }));
    expect((await screen.findByRole("region", { name: "Output of test" })).textContent).toBe("all ok");
    expect(screen.getByRole("button", { name: /^test/ }).getAttribute("aria-pressed")).toBe("true");
  });

  describe("finding a run by its number", () => {
    const numbered = `GET ${org}/pipelines/payments/flights/by-number`;
    const open = (address: string, number: string, routes: Record<string, Reply | readonly Reply[]> = {}) =>
      openRun(address, routes, { pipeline: "payments", number });
    const sixth = {
      [`${numbered}/6`]: { status: 200, body: flight(6, { status: "failed" }) },
      [`GET ${org}/flights/${flight(6).id}/steps?limit=200`]: { status: 200, body: { items: [] } },
      [`GET ${org}/flights/${flight(6).id}/artifacts?limit=50`]: { status: 200, body: { items: [] } },
    };

    it("reads the run by its number when the address carries no id, and no list of runs", async () => {
      const sent = await open("/pipelines/payments/runs/7", "7", {
        [`${numbered}/7`]: { status: 200, body: flight(7, { status: "canceled", cause: "superseded" }) },
      });
      expect(await screen.findByRole("heading", { level: 1, name: "Run 7" })).toBeTruthy();
      expect(await screen.findByText(/It ended because:/)).toBeTruthy();
      expect(requests(sent, "/flights/by-number/7")).toHaveLength(1);
      expect(requests(sent, "/flights?limit=")).toHaveLength(0);
    });

    it("reads by the number when the id in the address is a run that is not there", async () => {
      const sent = await open(`/pipelines/payments/runs/7?flight=${fid}`, "7", {
        [`GET ${org}/flights/${fid}`]: problem(404, "not_found"),
        [`${numbered}/7`]: { status: 200, body: flight(7) },
      });
      expect(await screen.findByRole("heading", { level: 1, name: "Run 7" })).toBeTruthy();
      expect(requests(sent, "/flights/by-number/7")).toHaveLength(1);
    });

    it("reads by the number when the id in the address is another run's, or another pipeline's", async () => {
      await open(`/pipelines/payments/runs/6?flight=${fid}`, "6", sixth);
      expect(await screen.findByRole("heading", { name: "This run failed" })).toBeTruthy();
      cleanup();
      const other = { ...flight(6), pipeline_id: "0190a1b2-c3d4-7e5f-8a9b-0c1d2e3f4a81" };
      await open(`/pipelines/payments/runs/6?flight=${fid}`, "6", {
        ...sixth,
        [`GET ${org}/flights/${fid}`]: { status: 200, body: other },
      });
      expect(await screen.findByRole("heading", { name: "This run failed" })).toBeTruthy();
    });

    it("says a run is not found when the pipeline has none with the number", async () => {
      await open("/pipelines/payments/runs/3", "3", { [`${numbered}/3`]: problem(404, "not_found") });
      expect(await screen.findByRole("heading", { name: "This run was not found" })).toBeTruthy();
    });
  });

  it("names the permission when a run may not be read, and offers to try again", async () => {
    await openRun(undefined, { [`GET ${org}/flights/${fid}`]: problem(403, "forbidden") });
    expect(await screen.findByText(/needs the pipelines\.read permission/)).toBeTruthy();
    expect(screen.getByRole("button", { name: "Try again" })).toBeTruthy();
  });

  it("says when a run has no steps yet, and why", async () => {
    await openRun(undefined, {
      [`GET ${org}/flights/${fid}`]: {
        status: 200,
        body: flight(7, {
          status: "queued",
          wait: "Waiting for a Station of the pool to read the definition at the ref.",
          started_at: undefined,
          finished_at: undefined,
          commit: undefined,
        }),
      },
      [`GET ${org}/flights/${fid}/steps?limit=200`]: { status: 200, body: { items: [] } },
    });
    expect(await screen.findByText(/This run has no steps yet/)).toBeTruthy();
    expect(screen.getByText(/Waiting for a Station of the pool/)).toBeTruthy();
    expect(screen.getByText("Not read yet")).toBeTruthy();
  });

  it("shows the problems of a file that could not be planned", async () => {
    await openRun(undefined, {
      [`GET ${org}/flights/${fid}`]: {
        status: 200,
        body: flight(7, {
          status: "failed",
          cause: "definition_invalid",
          problems: [{ severity: "error", code: "x", message: "needs a step", line: 4 }],
        }),
      },
      [`GET ${org}/flights/${fid}/steps?limit=200`]: { status: 200, body: { items: [] } },
    });
    expect(await screen.findByText("Error at line 4: needs a step")).toBeTruthy();
    // a problem of a run is not always one of its file: a log that was not kept is listed here too
    expect(screen.getByRole("list", { name: "Problems with this run" })).toBeTruthy();
    expect(screen.getByText("definition_invalid")).toBeTruthy();
  });

  it("does not read the log of a step that has not started, and says a skipped or log-less step has none", async () => {
    const sent = await openRun(undefined, {
      [`GET ${org}/flights/${fid}/steps?limit=200`]: {
        status: 200,
        body: { items: [step("test", "queued", { has_log: false, started_at: undefined, finished_at: undefined })] },
      },
    });
    expect(await screen.findByText(/has not started, so it has no log yet/)).toBeTruthy();
    expect(requests(sent, "log-text")).toHaveLength(0);
    cleanup();
    await openRun(undefined, {
      [`GET ${org}/flights/${fid}/steps?limit=200`]: {
        status: 200,
        body: { items: [step("test", "succeeded", { has_log: false })] },
      },
    });
    expect(await screen.findByText("This step kept no log.")).toBeTruthy();
  });

  it("links an artifact to the contract's download address and never offers one that is gone", async () => {
    await openRun(undefined, {
      [`GET ${org}/flights/${fid}/artifacts?limit=50`]: {
        status: 200,
        body: {
          items: [
            artifact("dist"),
            artifact("old", { attempt: 2, id: "0190a1b2-c3d4-7e5f-8a9b-0c1d2e3f4ab1", expired: true }),
            artifact("odd", { id: "0190a1b2-c3d4-7e5f-8a9b-0c1d2e3f4ab2", quarantined: true }),
          ],
          source: "step output",
          untrusted: true,
        },
      },
    });
    const list = await screen.findByRole("list", { name: "Artifacts of this run" });
    const links = within(list).getAllByRole("link");
    expect(links).toHaveLength(1);
    expect(links[0]?.getAttribute("href")).toBe(`${org}/flights/${fid}/artifacts/${aid}`);
    expect(links[0]?.getAttribute("href")).not.toMatch(/token|key|\?/);
    expect(within(list).getByText("Expired")).toBeTruthy();
    expect(within(list).getByText("Set apart")).toBeTruthy();
    expect(within(list).getAllByText(/2 files, 10 KiB/)).toHaveLength(3);
    expect(within(list).getAllByText(/, try 2, 2 files/)).toHaveLength(1);
  });

  const merge = "3".repeat(40);
  const runFile = `GET ${org}/pipelines/payments/file?flight=7`;
  const pipelineFileLink = async () =>
    (await screen.findByRole("link", { name: /pipeline\.yaml at/ })).getAttribute("href");

  it("links the file of a run at the run's commit, without asking for it", async () => {
    const sent = await openRun();
    expect(await pipelineFileLink()).toContain(sha);
    expect(requests(sent, "/payments/file")).toHaveLength(0);
  });

  it.each([
    ["the target's commit", "2".repeat(40)],
    ["the change's own", "1".repeat(40)],
  ])("links the file of a pull request run where the server says it was read: at %s", async (_, readAt) => {
    const pulled = flight(7, {
      ref: "refs/launchway/pull/12/merge",
      commit: merge,
      pull_request: { number: 12, head: "1".repeat(40), base: "2".repeat(40), into: "main", proposed: false },
    });
    await openRun(undefined, {
      [`GET ${org}/flights/${fid}`]: { status: 200, body: pulled },
      [runFile]: { status: 200, body: stationFile({ commit: readAt }) },
    });
    const href = await pipelineFileLink();
    expect(href).toContain(readAt);
    expect(href).not.toContain(merge);
  });

  it("says there are no artifacts", async () => {
    await openRun(undefined, {
      [`GET ${org}/flights/${fid}/artifacts?limit=50`]: {
        status: 200,
        body: { items: [], source: "step output", untrusted: true },
      },
    });
    expect(await screen.findByText("No artifacts")).toBeTruthy();
  });

  it.each([
    ["..", "7"],
    ["payments", "0"],
    ["payments", "abc"],
    ["payments", "1e3"],
    ["payments", "07"],
    ["payments", "../7"],
    ["a b", "7"],
  ])("shows %j run %j as not found without asking the server", async (name, number) => {
    const sent = await openRun("/pipelines/x/runs/1", {}, { pipeline: name, number });
    expect(await screen.findByRole("heading", { name: "Run not found" })).toBeTruthy();
    expect(sent.some((s) => s.route.includes("/v1/organizations"))).toBe(false);
  });

  it("does not use a flight id in the address that is not an id", async () => {
    const sent = await openRun("/pipelines/payments/runs/7?flight=..%2F..%2Fx", {
      [`GET ${org}/pipelines/payments/flights/by-number/7`]: { status: 200, body: flight(7) },
    });
    expect(await screen.findByRole("heading", { level: 1, name: "Run 7" })).toBeTruthy();
    expect(sent.some((s) => s.route.includes("flights/.."))).toBe(false);
    expect(requests(sent, "/flights/by-number/7")).toHaveLength(1);
  });
});

describe("asking again for a start that was not answered", () => {
  const post = `POST ${org}/pipelines/payments/flights`;
  const keys = (sent: { route: string; headers: Headers }[]) =>
    sent.filter((s) => s.route === post).map((s) => s.headers.get("Idempotency-Key"));
  const press = async (times: number, sent: { route: string }[]) => {
    fireEvent.click(await screen.findByRole("button", { name: "Start a run at main" }));
    await waitFor(() => expect(requests(sent, `POST ${org}/pipelines/payments/flights`)).toHaveLength(times));
    await pause(20);
  };

  it("sends one key until the server says yes or no, and a new one for the next start", async () => {
    const sent = await openPipeline("/pipelines/payments", {
      [post]: [
        problem(503, "unavailable"),
        problem(409, "conflict"),
        problem(422, "unprocessable"),
        { status: 201, body: flight(9, { status: "queued" }) },
      ],
    });
    for (let n = 1; n <= 4; n += 1) {
      await press(n, sent);
    }
    const [first, again, refused, fresh] = keys(sent);
    expect(first).toBeTruthy();
    expect(again).toBe(first);
    expect(refused).toBe(first);
    expect(fresh).not.toBe(first);
  });
});

describe("the runs of a pipeline while its page is open", () => {
  const runs = `GET ${org}/pipelines/payments/flights?limit=25`;
  const page = (items: object[], next?: string): Reply => ({
    status: 200,
    body: { items, ...(next === undefined ? {} : { next_cursor: next }) },
  });

  it("shows a run started since, and keeps the older runs that were read", async () => {
    await openPipeline("/pipelines/payments?tab=runs", {
      [runs]: [page([flight(7)], "c2"), page([flight(7)], "c2"), page([flight(8), flight(7)], "c2")],
      [`${runs}&cursor=c2`]: page([flight(6)]),
    });
    fireEvent.click(await screen.findByRole("button", { name: "Show older runs" }));
    expect(await screen.findByRole("link", { name: /Run 6/ })).toBeTruthy();
    expect(await screen.findByRole("link", { name: /Run 8/ })).toBeTruthy();
    expect(screen.getAllByRole("link", { name: /Run \d/ }).map((a) => a.textContent?.slice(0, 5))).toEqual([
      "Run 8",
      "Run 7",
      "Run 6",
    ]);
  });

  it("reads the list from the start when more runs came than one read holds, leaving no silent gap", async () => {
    await openPipeline("/pipelines/payments?tab=runs", { [runs]: [page([flight(7)]), page([flight(40), flight(39)])] });
    expect(await screen.findByRole("link", { name: /Run 40/ })).toBeTruthy();
    await pause(100);
    expect(screen.queryByRole("link", { name: /Run 7/ })).toBeNull();
  });

  it("offers to try again when the runs could not be read", async () => {
    await openPipeline("/pipelines/payments?tab=runs", { [runs]: [problem(503, "unavailable"), page([flight(7)])] });
    fireEvent.click(await screen.findByRole("button", { name: "Try again" }));
    expect(await screen.findByRole("link", { name: /Run 7/ })).toBeTruthy();
  });
});

describe("a run page that was not all read", () => {
  const artifacts = `GET ${org}/flights/${fid}/artifacts?limit=50`;
  const none: Reply = { status: 200, body: { items: [], source: "step output", untrusted: true } };

  it("offers to try the log again", async () => {
    await openRun(undefined, {
      [`GET ${org}/flights/${fid}/steps/scan/log-text?attempt=1&tail=65536`]: [
        problem(503, "unavailable"),
        { status: 200, body: logText("scan failed\n") },
      ],
    });
    fireEvent.click(await screen.findByRole("button", { name: "Try again" }));
    expect((await screen.findByRole("region", { name: "Output of scan" })).textContent).toContain("scan failed");
  });

  it("offers to try the artifacts again", async () => {
    await openRun(undefined, { [artifacts]: [problem(503, "unavailable"), none] });
    fireEvent.click(await screen.findByRole("button", { name: "Try again" }));
    expect(await screen.findByText("No step of this run kept files.")).toBeTruthy();
  });

  it("does not say a run that is going kept no files", async () => {
    await openRun(undefined, {
      [`GET ${org}/flights/${fid}`]: { status: 200, body: flight(7, { status: "running", finished_at: undefined }) },
      [artifacts]: none,
    });
    expect(await screen.findByRole("heading", { name: "No artifacts yet" })).toBeTruthy();
    expect(screen.queryByText("No step of this run kept files.")).toBeNull();
  });

  it("stays on the log it shows when another step would now be shown first", async () => {
    const running = { status: "running", finished_at: undefined };
    await openRun(undefined, {
      [`GET ${org}/flights/${fid}`]: { status: 200, body: flight(7, running) },
      [`GET ${org}/flights/${fid}/steps?limit=200`]: [
        { status: 200, body: { items: [step("test", "running", { finished_at: undefined })] } },
        { status: 200, body: { items: [step("test", "succeeded"), step("scan", "failed", { needs: ["test"] })] } },
      ],
    });
    expect(await screen.findByRole("region", { name: "Output of test" })).toBeTruthy();
    await pause(200);
    expect(screen.getByRole("region", { name: "Output of test" })).toBeTruthy();
    expect(screen.queryByRole("region", { name: "Output of scan" })).toBeNull();
  });

  it("heads what the Station could not read as the repository's trouble, not the file's", async () => {
    await openRun(undefined, {
      [`GET ${org}/flights/${fid}`]: {
        status: 200,
        body: flight(7, {
          status: "failed",
          problems: [{ severity: "error", code: "unreachable", message: "the Git server could not be reached" }],
        }),
      },
    });
    expect(await screen.findByRole("list", { name: "Why the repository could not be read" })).toBeTruthy();
    expect(screen.queryByRole("list", { name: "Problems with this run" })).toBeNull();
  });
});

describe("the log of a step", () => {
  const scan = `${org}/flights/${fid}/steps/scan/log-text?attempt=1`;
  const tail = `GET ${scan}&tail=65536`;

  it("draws what the code printed as text, never markup, with escapes removed and hidden characters named", async () => {
    const hostile = '<img src=x onerror="alert(1)"><script>alert(2)</script>';
    // As the server sends it: each escape, bell and carriage return a program printed is a U+FFFD.
    const text = `\uFFFD[31mred\uFFFD[0m ok\n\uFFFD[1mbold\n${hostile}\n\uFFFD]0;title\uFFFDafter\nback\uFFFD\u202Eevil\n`;
    await openRun(undefined, { [tail]: { status: 200, body: logText(text) } });
    const out = await screen.findByRole("region", { name: "Output of scan" });
    await waitFor(() => expect(out.textContent).toContain("red ok"));
    expect(out.textContent).toContain(hostile);
    expect(out.textContent).not.toMatch(/\[31m|\[1m|\]0;|title/);
    expect(out.textContent).toContain("bold");
    expect(out.querySelector("img, script")).toBeNull();
    expect(screen.getByText(/hidden or direction-changing/)).toBeTruthy();
  });

  it("draws at most a bounded number of lines of a log of six hundred thousand, and says how many are held", async () => {
    const big = "line\n".repeat(600_000);
    await openRun(undefined, { [tail]: { status: 200, body: logText(big, { size: 5_000_000, complete: false }) } });
    const out = await screen.findByRole("region", { name: "Output of scan" });
    await waitFor(() => expect(out.querySelectorAll("li").length).toBeGreaterThan(0));
    expect(out.querySelectorAll("li")).toHaveLength(2000);
    expect(screen.getByText(/The last 2,000 of 600,000 lines held are shown/)).toBeTruthy();
    fireEvent.click(screen.getByRole("button", { name: "Show more lines" }));
    await waitFor(() => expect(out.querySelectorAll("li")).toHaveLength(4000));
  });

  it("says a log holds hidden characters, in words about a log and not a file", async () => {
    await openRun(undefined, { [tail]: { status: 200, body: logText("a\u2060b\nplain\n") } });
    expect(await screen.findByText("This log holds hidden or direction-changing characters.")).toBeTruthy();
    expect(screen.queryByText(/This file holds/)).toBeNull();
    cleanup();
    await openRun(undefined, { [tail]: { status: 200, body: logText("a\u{E0041}b\n") } });
    expect(await screen.findByText(/This log holds hidden/)).toBeTruthy();
    cleanup();
    await openRun(undefined, { [tail]: { status: 200, body: logText("nothing odd\n") } });
    await screen.findByText("nothing odd");
    expect(screen.queryByText(/hidden or direction-changing/)).toBeNull();
  });

  it("shows exactly 2,000 lines of a log of 2,001, and a button for the one more", async () => {
    const lines = Array.from({ length: 2001 }, (_, i) => `line ${i + 1}`).join("\n");
    await openRun(undefined, { [tail]: { status: 200, body: logText(`${lines}\n`) } });
    const out = await screen.findByRole("region", { name: "Output of scan" });
    await waitFor(() => expect(out.querySelectorAll("li").length).toBeGreaterThan(0));
    expect(out.querySelectorAll("li")).toHaveLength(2000);
    expect(out.textContent).not.toContain("line 1line 2");
    expect(out.querySelector("li")?.textContent).toBe("line 2");
    expect(screen.getByText(/The last 2,000 of 2,001 lines held are shown/)).toBeTruthy();
    fireEvent.click(screen.getByRole("button", { name: "Show more lines" }));
    await waitFor(() => expect(out.querySelectorAll("li")).toHaveLength(2001));
    expect(screen.queryByRole("button", { name: "Show more lines" })).toBeNull();
  });

  it("shows all of a log of 2,000 lines and no button", async () => {
    const lines = Array.from({ length: 2000 }, (_, i) => `line ${i + 1}`).join("\n");
    await openRun(undefined, { [tail]: { status: 200, body: logText(`${lines}\n`) } });
    const out = await screen.findByRole("region", { name: "Output of scan" });
    await waitFor(() => expect(out.querySelectorAll("li")).toHaveLength(2000));
    expect(screen.queryByRole("button", { name: "Show more lines" })).toBeNull();
  });

  it("reads the last piece first and the piece before it when asked, and says so", async () => {
    const sent = await openRun(undefined, {
      [tail]: { status: 200, body: logText("later\n", { offset: 100000, next_offset: 100006, size: 100006 }) },
      [`GET ${scan}&offset=34464&length=65536`]: {
        status: 200,
        body: logText("earlier\n", { offset: 34464, next_offset: 34472, size: 100006 }),
      },
    });
    const out = await screen.findByRole("region", { name: "Output of scan" });
    expect(await screen.findByText(/before its byte 100,000 is not shown/)).toBeTruthy();
    fireEvent.click(screen.getByRole("button", { name: "Show earlier" }));
    await waitFor(() => expect(out.textContent).toBe("later"));
    await waitFor(() => expect(requests(sent, "offset=34464&length=65536")).toHaveLength(1));
    expect(await screen.findByText(/before its byte 34,464 is not shown/)).toBeTruthy();
  });

  it("says a log is partial when the Station did not close it, and complete when it did", async () => {
    await openRun(undefined, { [tail]: { status: 200, body: logText("x\n", { complete: false }) } });
    expect(await screen.findByText(/did not close this log, so it may be partial/)).toBeTruthy();
    cleanup();
    await openRun();
    expect(await screen.findByText(/The log is complete/)).toBeTruthy();
  });

  it("names the permission when a log may not be read, and says an empty log is empty", async () => {
    await openRun(undefined, { [tail]: problem(403, "forbidden") });
    expect(await screen.findByText(/needs the pipelines\.read permission/)).toBeTruthy();
    cleanup();
    await openRun(undefined, { [tail]: { status: 200, body: logText("") } });
    expect(await screen.findByText("This log is empty.")).toBeTruthy();
  });
});

describe("following a log while a step runs", () => {
  const scan = `${org}/flights/${fid}/steps/scan/log-text?attempt=1`;
  const running = {
    [`GET ${org}/flights/${fid}`]: { status: 200, body: flight(7, { status: "running", finished_at: undefined }) },
    [`GET ${org}/flights/${fid}/steps?limit=200`]: {
      status: 200,
      body: {
        items: [
          step("test", "succeeded"),
          step("scan", "running", { needs: ["test"], finished_at: undefined, log_complete: false }),
        ],
      },
    },
  };
  const first = (text: string, extra: object = {}) => ({
    [`GET ${scan}&tail=65536`]: { status: 200, body: logText(text, { complete: false, ...extra }) },
  });
  const more = (from: number, text: string, extra: object = {}) => ({
    [`GET ${scan}&offset=${from}&length=65536`]: {
      status: 200,
      body: logText(text, { offset: from, next_offset: from + text.length, size: from + text.length, ...extra }),
    },
  });
  const hide = (hidden: boolean) => {
    Object.defineProperty(document, "hidden", { configurable: true, get: () => hidden });
    document.dispatchEvent(new Event("visibilitychange"));
  };
  afterEach(() => {
    Reflect.deleteProperty(document, "hidden");
  });

  it("asks as calmly as the contract's logs allow: seconds apart, not a stream", async () => {
    const real = await vi.importActual<typeof import("./poll.ts")>("./poll.ts");
    expect(real.logEvery).toBeGreaterThanOrEqual(2000);
    expect(real.stepsEvery).toBeGreaterThanOrEqual(3000);
    expect(real.catchUp).toBeGreaterThanOrEqual(200);
  });

  it("appends new output as it comes, then stops asking when the log ends", async () => {
    const sent = await openRun(undefined, {
      ...running,
      ...first("one\n"),
      ...more(4, "two\n", { complete: false }),
      ...more(8, "three\n", { complete: true }),
    });
    const out = await screen.findByRole("region", { name: "Output of scan" });
    expect(screen.getByText(/This step is running/)).toBeTruthy();
    await waitFor(() => expect(out.textContent).toBe("onetwothree"));
    await waitFor(() => expect(screen.getByText(/The log is complete/)).toBeTruthy());
    const asked = requests(sent, "offset=").length;
    expect(asked).toBe(2);
    await pause(300);
    expect(requests(sent, "offset=")).toHaveLength(asked);
  });

  it("pauses while the tab is hidden and goes on when it is shown", async () => {
    hide(true);
    const sent = await openRun(undefined, { ...running, ...first("one\n"), ...more(4, "two\n", { complete: false }) });
    await screen.findByRole("region", { name: "Output of scan" });
    await pause(300);
    expect(requests(sent, "offset=")).toHaveLength(0);
    expect(requests(sent, "/steps?limit=200")).toHaveLength(1);
    act(() => hide(false));
    await waitFor(() => expect(requests(sent, "offset=")).toHaveLength(1));
  });

  it("stops when the page is left", async () => {
    const sent = await openRun(undefined, { ...running, ...first("one\n"), ...more(4, "two\n", { complete: false }) });
    await screen.findByRole("region", { name: "Output of scan" });
    cleanup();
    const before = sent.length;
    await pause(300);
    expect(sent).toHaveLength(before);
  });

  it("waits as long as the server asks when it says to slow down, and says it is trying again", async () => {
    const sent = await openRun(undefined, {
      ...running,
      ...first("one\n"),
      [`GET ${scan}&offset=4&length=65536`]: [
        problem(429, "rate_limited", 1),
        { status: 200, body: logText("two\n", { offset: 4, next_offset: 8, size: 8, complete: true }) },
      ],
    });
    const out = await screen.findByRole("region", { name: "Output of scan" });
    expect(await screen.findByText(/could not be read.*Trying again/)).toBeTruthy();
    expect(requests(sent, "offset=")).toHaveLength(1);
    await pause(600);
    expect(requests(sent, "offset=")).toHaveLength(1);
    await waitFor(() => expect(out.textContent).toBe("onetwo"), { timeout: 3000 });
    expect(screen.queryByText(/Trying again/)).toBeNull();
  });

  it("tries again after a failed read when the server named no wait", async () => {
    const sent = await openRun(undefined, {
      ...running,
      ...first("one\n"),
      [`GET ${scan}&offset=4&length=65536`]: [
        problem(503, "unavailable"),
        { status: 200, body: logText("two\n", { offset: 4, next_offset: 8, size: 8, complete: true }) },
      ],
    });
    const out = await screen.findByRole("region", { name: "Output of scan" });
    await waitFor(() => expect(out.textContent).toBe("onetwo"));
    expect(requests(sent, "offset=")).toHaveLength(2);
  });

  it("reads the run again while it runs, follows a step that has not started once it has, and stops when the run ends", async () => {
    const steps = `GET ${org}/flights/${fid}/steps?limit=200`;
    const sent = await openRun(undefined, {
      [`GET ${org}/flights/${fid}`]: [
        { status: 200, body: flight(7, { status: "running", finished_at: undefined }) },
        { status: 200, body: flight(7) },
      ],
      [steps]: [
        {
          status: 200,
          body: { items: [step("scan", "queued", { has_log: false, started_at: undefined, finished_at: undefined })] },
        },
        { status: 200, body: { items: [step("scan", "succeeded")] } },
      ],
      ...first("done\n", { complete: true }),
    });
    expect(await screen.findByText(/has not started, so it has no log yet/)).toBeTruthy();
    expect(screen.getByText("Started by a person.")).toBeTruthy();
    expect(screen.getByRole("region", { name: "How this run stands" }).textContent).toContain("Running");
    expect((await screen.findByRole("region", { name: "Output of scan" })).textContent).toBe("done");
    await pause(300);
    expect(requests(sent, `/flights/${fid}/steps?limit=200`)).toHaveLength(2);
    // The line under the title stands with the rest of the page, not with the first read.
    expect(screen.getByText(/^Started by a person\. It took /)).toBeTruthy();
    expect(screen.getByRole("region", { name: "How this run stands" }).textContent).not.toContain("is running");
  });
});

describe("the pages as they are loaded", () => {
  it("opens the pipeline and the run when first wanted", async () => {
    window.history.replaceState(null, "", "/pipelines/payments");
    fakeServer({ ...asMember, ...pipelineRoutes, ...runRoutes() });
    await memberSession.read();
    render(
      <Params value={{ pipeline: "payments", number: "7" }}>
        <LazyPipeline />
      </Params>,
    );
    expect(await screen.findByRole("heading", { level: 1, name: "payments" })).toBeTruthy();
    cleanup();
    window.history.replaceState(null, "", `/pipelines/payments/runs/7?flight=${fid}`);
    render(
      <Params value={{ pipeline: "payments", number: "7" }}>
        <LazyRun />
      </Params>,
    );
    expect(await screen.findByRole("heading", { level: 1, name: "Run 7" })).toBeTruthy();
  });

  it("opens the sample page of a run when first wanted, which has nothing to show when sample data is off", async () => {
    fakeServer({ ...asMember });
    await memberSession.read();
    render(
      <Params value={{ pipeline: "payments", number: "7" }}>
        <LazySampleRun />
      </Params>,
    );
    expect(await screen.findByRole("heading", { name: /Run not found|Pipeline not found/ })).toBeTruthy();
  });
});

function Probe() {
  usePoller(
    () => Promise.reject(new TypeError("a bug")),
    true,
    5,
    () => undefined,
  );
  return <p>probe</p>;
}

describe("the help of the small parts", () => {
  it("throws on to the error boundary what is not the server's answer", async () => {
    const quiet = vi.spyOn(console, "error").mockImplementation(() => undefined);
    render(
      <ErrorBoundary fallback={(e) => <p>broken: {String(e)}</p>}>
        <Probe />
      </ErrorBoundary>,
    );
    expect(await screen.findByText(/broken: TypeError: a bug/)).toBeTruthy();
    quiet.mockRestore();
  });

  it("lets go of the oldest pieces of a log held past the bound, and keeps the newest", () => {
    const piece = (n: number): Chunk => ({ from: n, to: n + 1, text: "x".repeat(1_000_001) });
    const held = [piece(0), piece(1), piece(2)];
    expect(trimmed(held).map((c) => c.from)).toEqual([2]);
    expect(trimmed(held.slice(0, 1))).toHaveLength(1);
    expect(trimmed([{ from: 0, to: 1, text: "a" }])).toHaveLength(1);
    expect(
      joined([
        { from: 0, to: 1, text: "a" },
        { from: 1, to: 2, text: "b" },
      ]),
    ).toBe("ab");
  });

  it("takes the newest attempt of each step", () => {
    const steps = [step("a", "failed"), { ...step("a", "running"), attempt: 2 }, step("b", "succeeded")];
    expect(latestAttempts(steps as Parameters<typeof latestAttempts>[0]).map((s) => `${s.step}${s.attempt}`)).toEqual([
      "a2",
      "b1",
    ]);
  });
});

describe("more of what the server answers", () => {
  it("reads every page of the steps and says when it stopped reading", async () => {
    const list = `GET ${org}/flights/${fid}/steps?limit=200`;
    const pages: Record<string, Reply> = {
      [list]: { status: 200, body: { items: [step("a", "succeeded")], next_cursor: "p2" } },
    };
    for (let n = 2; n <= 5; n += 1) {
      pages[`${list}&cursor=p${n}`] = {
        status: 200,
        body: { items: [step(`s${n}`, "succeeded")], next_cursor: `p${n + 1}` },
      };
    }
    pages[`${list}&cursor=p2`] = { status: 200, body: { items: [step("b", "succeeded")], next_cursor: "p3" } };
    await openRun(undefined, pages);
    expect(await screen.findByText(/more step attempts than the page reads; the first 5 are shown/)).toBeTruthy();
  });

  it("shows the try of a step that was tried again", async () => {
    await openRun(undefined, {
      [`GET ${org}/flights/${fid}/steps?limit=200`]: {
        status: 200,
        body: { items: [step("scan", "failed"), { ...step("scan", "failed", { exit_code: 1 }), attempt: 2 }] },
      },
      [`GET ${org}/flights/${fid}/steps/scan/log-text?attempt=2&tail=65536`]: { status: 200, body: logText("again\n") },
    });
    expect(await screen.findByRole("heading", { name: /^Log of scan\s*, try 2$/ })).toBeTruthy();
  });

  it("reads more artifacts by the cursor", async () => {
    const sent = await openRun(undefined, {
      [`GET ${org}/flights/${fid}/artifacts?limit=50`]: {
        status: 200,
        body: { items: [artifact("one")], next_cursor: "n2", source: "step output", untrusted: true },
      },
      [`GET ${org}/flights/${fid}/artifacts?limit=50&cursor=n2`]: {
        status: 200,
        body: {
          items: [artifact("two", { id: "0190a1b2-c3d4-7e5f-8a9b-0c1d2e3f4ab3" })],
          source: "step output",
          untrusted: true,
        },
      },
    });
    fireEvent.click(await screen.findByRole("button", { name: "Show more" }));
    await screen.findAllByText("two");
    expect(requests(sent, "cursor=n2")).toHaveLength(1);
  });

  it("says the server's own words for a failure it has no better words for, and a log that is not found", async () => {
    await openRun(undefined, {
      [`GET ${org}/flights/${fid}/artifacts?limit=50`]: problem(500, "internal"),
      [`GET ${org}/flights/${fid}/steps/scan/log-text?attempt=1&tail=65536`]: problem(404, "not_found"),
    });
    expect(await screen.findByRole("heading", { name: "This log was not found" })).toBeTruthy();
    expect(await screen.findByRole("heading", { name: "Something went wrong on the server" })).toBeTruthy();
  });

  it("offers to check again when a running step has sent no output yet", async () => {
    const scan = `GET ${org}/flights/${fid}/steps/scan/log-text?attempt=1&tail=65536`;
    await openRun(undefined, {
      [`GET ${org}/flights/${fid}`]: { status: 200, body: flight(7, { status: "running", finished_at: undefined }) },
      [`GET ${org}/flights/${fid}/steps?limit=200`]: {
        status: 200,
        body: { items: [step("scan", "running", { finished_at: undefined, log_complete: false })] },
      },
      [scan]: [problem(404, "not_found"), { status: 200, body: logText("hello\n", { complete: false }) }],
    });
    fireEvent.click(await screen.findByRole("button", { name: "Check again" }));
    expect((await screen.findByRole("region", { name: "Output of scan" })).textContent).toBe("hello");
  });

  it("shows the tries of a step, what became of the last one, and the log of the one that is chosen", async () => {
    const first = step("scan", "failed", { id: "0190a1b2-c3d4-7e5f-8a9b-0c1d2e3f4ab1", exit_code: 2 });
    const last = step("scan", "failed", {
      id: "0190a1b2-c3d4-7e5f-8a9b-0c1d2e3f4ab2",
      attempt: 2,
      exit_code: 3,
      failure_allowed: true,
      explanation: "The Flight goes on without this step.",
    });
    const log = (n: number) => `GET ${org}/flights/${fid}/steps/scan/log-text?attempt=${n}&tail=65536`;
    const sent = await openRun(undefined, {
      [`GET ${org}/flights/${fid}`]: { status: 200, body: flight(7, { status: "succeeded", allowed_failures: 1 }) },
      [`GET ${org}/flights/${fid}/steps?limit=200`]: {
        status: 200,
        body: { items: [first, last, step("test", "succeeded")] },
      },
      [log(1)]: { status: 200, body: logText("first try\n") },
      [log(2)]: { status: 200, body: logText("second try\n", { attempt: 2 }) },
    });
    expect(await screen.findByText("The Flight goes on without this step.")).toBeTruthy();
    expect(screen.getByText(/1 of 2 steps passed. 1 failed, which the pipeline allows./)).toBeTruthy();
    expect(screen.getAllByText(/Failed, allowed to fail, exit code 3/).length).toBeGreaterThan(0);
    fireEvent.click(screen.getByRole("button", { name: "Try 1" }));
    expect(await screen.findByText("first try")).toBeTruthy();
    expect(screen.getByText(/Failed, exit code 2/)).toBeTruthy();
    expect(requests(sent, "/log-text?attempt=1")).toHaveLength(1);
  });

  it("says when the next try of a step comes", async () => {
    const soon = new Date(Date.now() + 600_000).toISOString();
    await openRun(undefined, {
      [`GET ${org}/flights/${fid}/steps?limit=200`]: {
        status: 200,
        body: {
          items: [
            step("scan", "pending", {
              attempt: 2,
              not_before: soon,
              has_log: false,
              started_at: undefined,
              finished_at: undefined,
            }),
          ],
        },
      },
    });
    expect(await screen.findByText(/The next try is queued/)).toBeTruthy();
    expect(screen.getAllByText(/Try 2: after a pause/).length).toBeGreaterThan(0);
  });

  it("says a skipped step has no log, and shows why it was skipped", async () => {
    await openRun(undefined, {
      [`GET ${org}/flights/${fid}/steps?limit=200`]: {
        status: 200,
        body: {
          items: [
            step("test", "succeeded"),
            step("scan", "skipped", { needs: ["test"], skip_kind: "upstream", has_log: false }),
            step("publish", "canceled", { needs: ["scan"], has_log: false }),
            step("upload", "canceled", { needs: ["scan"], exit_code: 143 }),
          ],
        },
      },
    });
    expect(await screen.findByText("Skipped: a step before it did not pass")).toBeTruthy();
    expect(screen.getAllByText("Canceled").length).toBeGreaterThan(0);
    expect(screen.getByText("Canceled, exit code 143")).toBeTruthy();
    fireEvent.click(screen.getByRole("button", { name: /^scan/ }));
    expect(await screen.findByText("This step was skipped, so it has no log.")).toBeTruthy();
  });

  it("names a cancel and the reason, and says how a step that was skipped for its condition stands", async () => {
    await openRun(undefined, {
      [`GET ${org}/flights/${fid}`]: {
        status: 200,
        body: flight(7, { status: "canceled", cancel_requested: true, cancel_reason: "no longer needed" }),
      },
      [`GET ${org}/flights/${fid}/steps?limit=200`]: {
        status: 200,
        body: { items: [step("a", "skipped", { skip_kind: "condition", has_log: false })] },
      },
    });
    expect(await screen.findByText(/A cancel was asked for/)).toBeTruthy();
    expect(screen.getByText("no longer needed")).toBeTruthy();
    expect(screen.getByText("Skipped: its condition was not met")).toBeTruthy();
  });

  it("reads the log of the run's only step when nothing failed or runs: the last one", async () => {
    await openRun(undefined, {
      [`GET ${org}/flights/${fid}/steps?limit=200`]: { status: 200, body: { items: [step("test", "succeeded")] } },
    });
    expect(await screen.findByRole("heading", { name: "Log of test" })).toBeTruthy();
    expect(await screen.findByText("all ok")).toBeTruthy();
  });

  it("draws a step that waits and one that has only one in a row", async () => {
    await openRun(undefined, {
      [`GET ${org}/flights/${fid}`]: { status: 200, body: flight(7, { status: "running", finished_at: undefined }) },
      [`GET ${org}/flights/${fid}/steps?limit=200`]: {
        status: 200,
        body: {
          items: [
            step("a", "succeeded"),
            step("b", "queued", { needs: ["a"], has_log: false, started_at: undefined, finished_at: undefined }),
            step("c", "pending", { needs: ["a"], has_log: false, started_at: undefined, finished_at: undefined }),
          ],
        },
      },
    });
    const runway = await screen.findByRole("region", { name: "Runway of payments" });
    expect(within(runway).getAllByText("Waiting for a Station").length).toBeGreaterThan(0);
    expect(within(runway).getByText("Together")).toBeTruthy();
  });
});

describe("where a step runs", () => {
  it("names the pool, the labels and the Station, and says what a queued step waits for", async () => {
    await openRun(undefined, {
      [`GET ${org}/flights/${fid}/steps?limit=200`]: {
        status: 200,
        body: {
          items: [
            step("test", "queued", {
              pool: "cloud",
              labels: ["gpu"],
              wait: 'No connected Station of the pool "cloud" has the label "gpu".',
            }),
          ],
        },
      },
    });
    expect(await screen.findByText('No connected Station of the pool "cloud" has the label "gpu".')).toBeTruthy();
    expect(screen.getByText(/labels gpu/).textContent).toContain("cloud");
  });
});
