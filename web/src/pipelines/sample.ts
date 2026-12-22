// Sample data for a development instance (VITE_SAMPLE_DATA=1): the owner's pipelines, as files with comments, and runs worked out from
// them. Never part of a production build.
import { type Definition, parseDefinition, refsOf, stepAt } from "./definition.ts";
import type { PipelineDetail, PipelineRow, PipelinesSource, Result, RunDetail, StepResult } from "./model.ts";

const minute = 60_000;
function ago(minutes: number): string {
  return new Date(Date.now() - minutes * minute).toISOString();
}

function deployFor(title: string, approval: boolean): string {
  const app = title.split(" ")[0];
  return approval
    ? `  - name: approval\n    kind: approval\n    approvers: owners\n  - name: deploy to production\n    kind: deploy\n    environment: production\n    app: ${app}\n`
    : `  - name: deploy to development\n    kind: deploy\n    environment: development\n    app: ${app}\n`;
}

function fileFor(title: string, deploy: boolean, approval = false): string {
  return `# ${title}: every push builds, tests, scans and, on main, pushes the image.
name: ${title}
on: [push, pull_request]
steps:
  - name: fetch the code
    kind: run
    command: git fetch
  # lint and test do not depend on each other
  - together:
      - name: lint
        kind: run
        command: make lint
      - name: test
        kind: test
        command: make test
        image: golang:1.26
        coverage: 80
  - name: build image
    kind: build
    image: ${title.split(" ")[0]}
  - name: no new critical or high findings
    kind: scan
    target: image
    fail_on: high
    from: project
  - name: push image
    kind: run
    command: make push
    when: only on main
${deploy ? deployFor(title, approval) : ""}`;
}

type Seed = {
  approval?: boolean;
  name: string;
  repo: string;
  project: string;
  starts: string;
  latestNumber: number;
  statuses: Result[];
  mine: boolean;
  minutes: number;
  deploy: boolean;
};

const seeds: readonly Seed[] = [
  {
    name: "checkout-build",
    repo: "checkout",
    project: "Checkout",
    starts: "every push and pull request",
    latestNumber: 214,
    statuses: ["running", "passed", "passed", "passed", "failed", "passed", "passed", "passed", "passed", "passed"],
    mine: true,
    minutes: 3,
    deploy: true,
  },
  {
    name: "catalog-build",
    repo: "catalog",
    project: "Catalog",
    starts: "every push",
    latestNumber: 98,
    statuses: ["failed", "passed", "passed", "failed", "passed", "passed", "passed", "passed", "passed", "passed"],
    mine: true,
    minutes: 60,
    deploy: false,
  },
  {
    name: "delivery-build",
    repo: "delivery-config",
    project: "Delivery",
    starts: "every push and pull request",
    latestNumber: 412,
    statuses: ["passed", "passed", "failed", "passed", "passed", "passed", "passed", "passed", "passed", "passed"],
    mine: true,
    minutes: 180,
    deploy: false,
  },
  {
    name: "identity-build",
    repo: "identity",
    project: "Identity",
    starts: "every push to main",
    latestNumber: 73,
    statuses: ["passed", "passed", "passed", "passed", "passed", "passed", "passed", "passed", "passed", "passed"],
    mine: true,
    minutes: 25,
    deploy: true,
  },
  {
    name: "delivery-docs-build",
    repo: "delivery-docs",
    project: "Delivery",
    starts: "every push to main",
    latestNumber: 0,
    statuses: [],
    mine: false,
    minutes: 0,
    deploy: false,
  },
  {
    name: "reports-console-build",
    repo: "reports-console",
    project: "Reports",
    starts: "every push",
    latestNumber: 12,
    statuses: ["waiting", "passed", "passed"],
    mine: false,
    minutes: 40,
    deploy: true,
    approval: true,
  },
];

const files = new Map(
  seeds.map((s) => [s.name, fileFor(s.name.replace("-build", " build and test"), s.deploy, s.approval === true)]),
);

function rowOf(s: Seed): PipelineRow {
  const newestFirst = s.statuses;
  return {
    name: s.name,
    repository: s.repo,
    file: "launchway.yml",
    project: s.project,
    starts: s.starts,
    mine: s.mine,
    latest:
      newestFirst[0] === undefined ? null : { status: newestFirst[0], number: s.latestNumber, at: ago(s.minutes) },
    strip: [...newestFirst].reverse().map((result, i) => ({ result, seconds: 120 + ((i * 47) % 90) })),
  };
}

function seedOf(name: string): Seed | undefined {
  return seeds.find((s) => s.name === name);
}

function statusOf(seed: Seed, number: number): Result {
  return seed.statuses[seed.latestNumber - number] ?? "passed";
}

const failedLog = [
  ["12:04:11", "make test", "plain"],
  ["12:04:12", "go test -race -cover ./...", "plain"],
  ["12:06:58", "ok    internal/cart     12.4s  coverage: 88.1%", "good"],
  ["12:07:02", "--- FAIL: TestImportReadsACouponFile (0.41s)", "bad"],
  ["12:07:02", "    import_test.go:88: got 3 items, want 4", "bad"],
  ["12:07:02", "--- FAIL: TestImportRefusesAnEmptyFile (0.02s)", "bad"],
  ["12:07:23", "coverage: 79.4% of lines (gate: 80%)", "plain"],
  ["12:07:23", "The step failed: 2 tests failed.", "bad"],
] as const;

type Base = Pick<StepResult, "name" | "locked" | "block" | "together">;

function runningStep(base: Base, i: number): StepResult {
  const state = i < 2 ? "ok" : i === 2 ? "running" : "waiting";
  return { ...base, state, note: state === "ok" ? "done" : state };
}

function waitingStep(base: Base, i: number, holdAt: number): StepResult {
  if (i < holdAt) {
    return { ...base, state: "ok", note: `${6 + i * 11} s` };
  }
  return i === holdAt
    ? { ...base, state: "waiting", note: "waiting for owners" }
    : { ...base, state: "waiting", note: "waiting" };
}

function failedStep(base: Base, i: number, failAt: number, upTo: boolean, failedName: string): StepResult {
  if (i === failAt) {
    return { ...base, state: "failed", note: "3m 12s, 2 tests failed" };
  }
  return upTo
    ? { ...base, state: "ok", note: `${4 + i * 9} s` }
    : { ...base, state: "skipped", note: `skipped: "${failedName}" failed` };
}

function stepResults(definition: Definition, status: Result): readonly StepResult[] {
  const refs = refsOf(definition);
  const failAt = Math.max(
    0,
    refs.findIndex((r) => stepAt(definition, r)?.kind === "test"),
  );
  const holdAt = refs.findIndex((r) => stepAt(definition, r)?.kind === "approval");
  const failedBlock = refs[failAt]?.block ?? 0;
  const failedName = stepAt(definition, refs[failAt] ?? { block: 0 })?.name ?? "";
  return refs.map((r, i): StepResult => {
    const step = stepAt(definition, r);
    const base = {
      name: step?.name ?? "",
      locked: step?.fromProject ?? false,
      block: r.block,
      together: r.sub !== undefined,
    };
    if (status === "running") {
      return runningStep(base, i);
    }
    if (status === "waiting") {
      return waitingStep(base, i, holdAt);
    }
    if (status !== "failed") {
      return { ...base, state: "ok", note: `${6 + i * 11} s` };
    }
    return failedStep(base, i, failAt, r.block <= failedBlock, failedName);
  });
}

function whyOf(steps: readonly StepResult[]): string | null {
  const failed = steps.find((s) => s.state === "failed");
  if (failed === undefined) {
    return null;
  }
  const skipped = steps.filter((s) => s.state === "skipped").map((s) => s.name);
  const tail =
    skipped.length === 0
      ? ""
      : ` ${skipped.join(", ")} ${skipped.length === 1 ? "was" : "were"} skipped because they come after it.`;
  return `2 tests failed, and coverage is 79.4%, below the 80% the gate asks.${tail}`;
}

const failedTests = [
  { name: "TestImportReadsACouponFile", detail: "got 3 items, want 4, new in this branch" },
  { name: "TestImportRefusesAnEmptyFile", detail: "failed 2 of the last 2 runs" },
];

function aboutOf(failing: boolean): RunDetail["about"] {
  return [
    { name: "Ran on", value: "Station runner-1, pool default" },
    { name: "File", value: "launchway.yml at 3fe91ab" },
    { name: "Secrets", value: failing ? "none given: not the default branch" : "REGISTRY_TOKEN, for push image" },
    { name: "Produced", value: "test report, coverage report" },
  ];
}

function reportsOf(hasTest: boolean, failing: boolean): Pick<RunDetail, "tests" | "coverage"> {
  if (!hasTest) {
    return { tests: null, coverage: null };
  }
  return {
    tests: { passed: 1284, failed: failing ? failedTests : [] },
    coverage: {
      percent: failing ? 79.4 : 84.2,
      gate: 80,
      against: failing ? "−4.8 against main, new code 41%" : "+0.2 against main",
    },
  };
}

function runOf(name: string, number: number): RunDetail | null {
  const seed = seedOf(name);
  const text = files.get(name);
  const parsed = text === undefined ? null : parseDefinition(text);
  if (seed === undefined || parsed === null || !parsed.ok) {
    return null;
  }
  const status = statusOf(seed, number);
  const failing = status === "failed";
  const steps = stepResults(parsed.definition, status);
  const failed = steps.find((s) => s.state === "failed");
  const hasTest = steps.some((s) => s.name === "test");
  return {
    pipeline: name,
    number,
    status,
    ref: failing ? "feature/coupon-import" : "main",
    commit: "3fe91ab",
    subject: failing ? "Import: parse coupon files" : "Latest change",
    startedBy: "Riley",
    at: ago(number === seed.latestNumber ? seed.minutes : seed.minutes + 600),
    took: failing ? "3m 40s" : "4m 10s",
    steps,
    why: whyOf(steps),
    log:
      failed === undefined
        ? null
        : { step: failed.name, lines: failedLog.map(([at, line, tone]) => ({ at, text: line, tone })) },
    ...reportsOf(hasTest, failing),
    about: aboutOf(failing),
  };
}

export const samplePipelines: PipelinesSource = {
  list: () => Promise.resolve(seeds.map(rowOf)),
  get: (name): Promise<PipelineDetail | null> => {
    const seed = seedOf(name);
    const text = files.get(name);
    return Promise.resolve(seed === undefined || text === undefined ? null : { row: rowOf(seed), text });
  },
  save: (name, text) => {
    files.set(name, text);
  },
  run: (name, number) => Promise.resolve(runOf(name, number)),
};
