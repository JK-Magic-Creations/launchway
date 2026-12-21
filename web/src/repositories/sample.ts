// Sample data for a development instance (VITE_SAMPLE_DATA=1). Never part of a production build.
import type { BranchView, Check } from "../kit/branch.ts";
import type { Branch, PullRequest, RepositoriesSource, Repository } from "./model.ts";

const minute = 60_000;
function ago(minutes: number): string {
  return new Date(Date.now() - minutes * minute).toISOString();
}

const ok = (words: string): Check => ({ words, tone: "ok" });
const bad = (words: string): Check => ({ words, tone: "bad" });
const warn = (words: string): Check => ({ words, tone: "warn" });
const quiet = (words: string): Check => ({ words, tone: "neutral" });
const author = "Riley Chen";

function view(
  name: string,
  pipelines: readonly (readonly [string, Check])[],
  tests: BranchView["tests"],
  security: BranchView["security"],
  live: BranchView["live"],
  pulls: BranchView["pulls"],
): BranchView {
  return { name, pipelines: pipelines.map(([pipeline, c]) => ({ pipeline, ...c })), tests, security, live, pulls };
}

function branch(b: {
  name: string;
  subject: string;
  minutes: number;
  behind: number;
  ahead: number;
  view: BranchView;
  pull?: number;
  change?: Check;
  isDefault?: boolean;
  stale?: boolean;
  findings?: boolean;
}): Branch {
  return {
    name: b.name,
    isDefault: b.isDefault ?? false,
    commit: {
      subject: b.subject,
      author,
      sha: `${(0x7aa1e02 + b.minutes).toString(16).slice(0, 7)}`,
      at: ago(b.minutes),
    },
    behind: b.behind,
    ahead: b.ahead,
    view: b.view,
    mine: true,
    stale: b.stale ?? false,
    findings: b.findings ?? false,
    pull: b.pull ?? null,
    securityChange: b.change ?? null,
  };
}

const two = ["build and test", "deploy"] as const;

const branches: readonly Branch[] = [
  branch({
    name: "main",
    subject: "Cart: reconnect after a dropped connection",
    minutes: 1440,
    behind: 0,
    ahead: 0,
    isDefault: true,
    findings: true,
    view: view(
      "main",
      [
        [two[0], ok("Passed")],
        [two[1], ok("Passed")],
      ],
      { coverage: "84.2%", coverageCheck: ok("Met the gate"), line: "1,284 passed · 0 failed · 3 skipped · gate 80%" },
      { pills: [warn("1 high"), quiet("2 medium")], line: "scanned at 7aa1e02 · 2 hours ago" },
      { environment: "Production", check: ok("Healthy"), line: "build 213 · 3 commits behind main" },
      { title: "3 open", line: "1 ready to merge · 1 waiting on you" },
    ),
  }),
  branch({
    name: "feature/saved-carts",
    subject: "Cart: merge saved carts",
    minutes: 120,
    behind: 2,
    ahead: 7,
    pull: 41,
    change: ok("Fixes 1 high from main"),
    view: view(
      "feature/saved-carts",
      [
        [two[0], { words: "Running", tone: "info" }],
        [two[1], quiet("Not run")],
      ],
      { coverage: "85.1%", coverageCheck: ok("Met the gate"), line: "+0.9 against main · new code 93%" },
      { pills: [quiet("2 medium")], line: "fixes 1 high from main" },
      { environment: "Development", check: ok("Healthy"), line: "build 214" },
      { title: "#41 Saved carts", line: "2 of 3 checks · waiting on you" },
    ),
  }),
  branch({
    name: "feature/coupon-import",
    subject: "Import: parse coupon files",
    minutes: 4320,
    behind: 11,
    ahead: 3,
    pull: 39,
    findings: true,
    change: bad("Adds 1 critical"),
    view: view(
      "feature/coupon-import",
      [
        [two[0], bad("Failed")],
        [two[1], quiet("Not run")],
      ],
      { coverage: "79.4%", coverageCheck: bad("Below the gate"), line: "−4.8 against main · 2 tests failed" },
      { pills: [bad("1 critical"), warn("1 high")], line: "adds 1 critical: a new dependency" },
      null,
      { title: "#39 Coupon import", line: "blocked: failing check, critical finding" },
    ),
  }),
  branch({
    name: "fix/tax-rounding",
    subject: "Tax: round each line the same way",
    minutes: 300,
    behind: 0,
    ahead: 1,
    pull: 42,
    findings: true,
    change: quiet("Same as main"),
    view: view(
      "fix/tax-rounding",
      [
        [two[0], ok("Passed")],
        [two[1], quiet("Not run")],
      ],
      { coverage: "84.3%", coverageCheck: ok("Met the gate"), line: "+0.1 against main · new code 100%" },
      { pills: [warn("1 high"), quiet("2 medium")], line: "same as main" },
      null,
      { title: "#42 Tax rounding", line: "ready to merge" },
    ),
  }),
  branch({
    name: "release/1.4",
    subject: "Release 1.4",
    minutes: 30_000,
    behind: 38,
    ahead: 0,
    findings: true,
    change: ok("1 high fixed on main since"),
    view: view(
      "release/1.4",
      [
        [two[0], ok("Passed")],
        [two[1], ok("Passed")],
      ],
      { coverage: "82.0%", coverageCheck: ok("Met the gate"), line: "1,190 passed" },
      { pills: [warn("2 high"), quiet("3 medium")], line: "1 high fixed on main since" },
      null,
      null,
    ),
  }),
  branch({
    name: "spike/offline-sync",
    subject: "Try: offline cart",
    minutes: 86_000,
    behind: 96,
    ahead: 14,
    stale: true,
    view: view(
      "spike/offline-sync",
      [
        [two[0], quiet("Not run")],
        [two[1], quiet("Not run")],
      ],
      null,
      null,
      null,
      null,
    ),
  }),
];

const pulls: readonly PullRequest[] = [
  {
    number: 39,
    title: "Coupon import from files",
    from: "feature/coupon-import",
    into: "main",
    author,
    mine: true,
    openedAt: ago(8640),
    files: 9,
    added: 410,
    removed: 12,
    state: "blocked",
    signals: [bad("1 of 3 checks failed"), bad("Adds 1 critical"), bad("Coverage −4.8, below the gate")],
    touches: "Adds a dependency to the checkout-api image",
    waitsFor: "Fix the failing test and the critical finding",
  },
  {
    number: 41,
    title: "Saved carts",
    from: "feature/saved-carts",
    into: "main",
    author,
    mine: true,
    openedAt: ago(2880),
    files: 24,
    added: 1180,
    removed: 96,
    state: "waiting",
    signals: [warn("2 of 3 checks passed"), ok("Fixes 1 high"), ok("Coverage +0.9")],
    touches: "Changes the checkout-mobile image and the checkout API's saved-cart route",
    waitsFor: "Waiting on you: one check is still running",
  },
  {
    number: 42,
    title: "Tax rounding",
    from: "fix/tax-rounding",
    into: "main",
    author,
    mine: true,
    openedAt: ago(300),
    files: 3,
    added: 41,
    removed: 9,
    state: "ready",
    signals: [ok("3 of 3 checks passed"), quiet("Security same as main"), ok("Coverage +0.1")],
    touches: "Changes the checkout-api image only",
    waitsFor: "Ready to merge",
  },
];

const clone = (name: string) => ({
  https: `https://git.example.com/acme/${name}.git`,
  ssh: `ssh://git@git.example.com/acme/${name}.git`,
});

function plain(name: string, summary: string, project: string | null, latest: Check, minutes: number): Repository {
  const view0 = view(
    "main",
    [["build", latest]],
    { coverage: "81.0%", coverageCheck: ok("Met the gate"), line: "310 passed · gate 80%" },
    { pills: [quiet("No findings above low")], line: "scanned 3 hours ago" },
    null,
    null,
  );
  return {
    name,
    summary,
    visibility: "private",
    starred: false,
    product: null,
    project: project === null ? null : { id: project.toLowerCase(), name: project },
    owner: author,
    mirror: null,
    size: "4 MB · 120 commits · 1 branch",
    languages: [{ name: "TypeScript", percent: 100 }],
    pipelines: [{ name: "build", file: "launchway.yml", trigger: "on every push", latest, run: "run 12" }],
    gates: [{ id: "g", title: "Coverage at least 80%", detail: "main is at 81.0%", met: true, from: "project" }],
    files: [{ name: "README.md", kind: "file", subject: "Docs", when: "2 weeks ago" }],
    readme: { title: name, text: summary, commands: "make test" },
    clone: clone(name),
    branches: [
      branch({ name: "main", subject: "Latest change", minutes, behind: 0, ahead: 0, isDefault: true, view: view0 }),
    ],
    pulls: [],
    latest,
    lastPush: ago(minutes),
  };
}

const home: Repository = {
  name: "checkout-api",
  summary: "The checkout API: one back end for every storefront screen.",
  visibility: "private",
  starred: true,
  product: "Storefront",
  project: { id: "checkout", name: "Checkout" },
  owner: author,
  mirror: { to: "an external Git host", state: ok("In step") },
  size: "38 MB · 412 commits · 6 branches · 9 tags",
  languages: [
    { name: "Go", percent: 82 },
    { name: "SQL", percent: 11 },
    { name: "Shell", percent: 7 },
  ],
  pipelines: [
    {
      name: "build and test",
      file: "launchway.yml",
      trigger: "on every push",
      latest: ok("Passed"),
      run: "run 214 · 4m 10s",
    },
    {
      name: "deploy",
      file: "launchway.deploy.yml",
      trigger: "on main, with approval",
      latest: ok("Passed"),
      run: "run 88 · yesterday",
    },
  ],
  gates: [
    { id: "cov", title: "Coverage at least 80%", detail: "main is at 84.2%", met: true, from: "project" },
    {
      id: "new",
      title: "New code covered at least 90%",
      detail: "checked on every pull request",
      met: true,
      from: "repository",
    },
    {
      id: "sec",
      title: "No new critical or high findings",
      detail: "blocks the merge, not the push",
      met: true,
      from: "project",
    },
    { id: "all", title: "Every pipeline passes", detail: "build and test · deploy", met: true, from: "repository" },
  ],
  files: [
    { name: "cmd", kind: "folder", subject: "Serve: graceful shutdown waits for open streams", when: "3 days ago" },
    { name: "internal", kind: "folder", subject: "Cart: reconnect after a dropped connection", when: "yesterday" },
    { name: "migrations", kind: "folder", subject: "Orders: line totals", when: "1 week ago" },
    { name: "deploy", kind: "folder", subject: "Chart: liveness probe on the API port", when: "2 weeks ago" },
    {
      name: "launchway.yml",
      kind: "file",
      subject: 'Pipeline "build and test": cache the module download',
      when: "4 days ago",
    },
    {
      name: "launchway.deploy.yml",
      kind: "file",
      subject: 'Pipeline "deploy": approval before production',
      when: "2 weeks ago",
    },
    { name: "go.mod", kind: "file", subject: "Update golang.org/x/net", when: "2 days ago" },
    { name: "README.md", kind: "file", subject: "Docs: how to run it locally", when: "3 weeks ago" },
  ],
  readme: {
    title: "checkout-api",
    text: "The checkout API serves carts, orders and payments to the storefront apps.",
    commands: "make run  ·  make test",
  },
  clone: clone("checkout-api"),
  branches,
  pulls,
  latest: ok("Passed"),
  lastPush: ago(1440),
};

const all: readonly Repository[] = [
  home,
  plain("identity", "Identity service and its configuration.", "Identity", ok("Passed"), 25),
  plain("delivery-config", "Delivery configuration.", "Delivery", ok("Passed"), 180),
  plain("checkout", "Web and mobile apps.", "Checkout", ok("Passed"), 1500),
  plain("catalog", "The catalog API.", "Catalog", bad("Failed"), 60),
  plain("reports-console", "Reports console.", "Reports", quiet("No run"), 4320),
  plain("identity-ops", "Identity operations.", "Identity", quiet("No pipeline"), 3000),
  plain("delivery-docs", "The docs site.", "Delivery", ok("Passed"), 600),
  plain("scratch-notes", "Notes that belong to no project.", null, quiet("No pipeline"), 20_000),
];

export const sampleRepositories: RepositoriesSource = { repositories: () => Promise.resolve(all) };
