// Sample data for a development instance (VITE_SAMPLE_DATA=1): a fictional Organization's retail, platform and reporting projects, so the pages
// can be judged with realistic content before any server operation gives it. Nothing here reaches a production build.
import type {
  Component,
  ComponentKind,
  ComponentLink,
  Environment,
  Finding,
  Portfolio,
  Product,
  Project,
  ProjectsSource,
  Run,
  Security,
} from "./model.ts";

const minute = 60_000;

/** ago is the moment the given number of minutes before the page was read. */
function ago(minutes: number): string {
  return new Date(Date.now() - minutes * minute).toISOString();
}

const cmdb = { linked: true, system: "Built-in inventory" } as const;
const ok = { words: "Healthy", tone: "ok" } as const;

function part(
  id: string,
  name: string,
  kind: ComponentKind,
  detail: string,
  origin: Component["origin"],
  state: Component["state"],
): Component {
  return { id, name, kind, detail, origin, state };
}

const passed = { words: "Passed", tone: "ok" } as const;

const products: readonly Product[] = [
  {
    id: "retail-apps",
    name: "Storefront",
    mark: "HA",
    summary: "Everything customers use to browse and buy.",
    owner: "Riley Chen",
    importance: "high",
    cmdb,
  },
  {
    id: "platform",
    name: "Platform",
    mark: "PL",
    summary: "What the other products are built, stored and run on.",
    owner: "Riley Chen",
    importance: "critical",
    cmdb,
  },
  {
    id: "insights",
    name: "Insights",
    mark: "IN",
    summary: "Reports and dashboards for the stores.",
    owner: "Riley Chen",
    importance: "medium",
    cmdb,
  },
];

const checkoutComponents: readonly Component[] = [
  part("checkout", "checkout", "repository", "Web and mobile apps · last push 2 hours ago", "home", passed),
  part(
    "checkout-api",
    "checkout-api",
    "repository",
    "The checkout API, a back-end service · last push yesterday",
    "home",
    passed,
  ),
  part("checkout-mobile", "checkout-mobile", "repository", "Mobile app · last push 20 minutes ago", "home", {
    words: "Running",
    tone: "warn",
  }),
  part("checkout-docs", "checkout-docs", "repository", "Design notes · last push 9 days ago", "home", {
    words: "No pipeline",
    tone: "neutral",
  }),
  part("checkout-build", "build and test", "pipeline", "checkout · run 214 passed", "found", passed),
  part("checkout-deploy", "build · deploy", "pipeline", "checkout-api · run 88 passed", "found", passed),
  part("checkout-mobile-build", "build", "pipeline", "checkout-mobile · running", "found", {
    words: "Running",
    tone: "warn",
  }),
  part("checkout-dev-deploy", "deploy to development", "pipeline", "checkout-api · waiting for approval", "found", {
    words: "Waiting",
    tone: "warn",
  }),
  part("checkout-lint", "check", "pipeline", "checkout-docs · last run 9 days ago", "found", passed),
  part("checkout-web-image", "checkout-web", "image", "sha256:4c1e… · signed", "found", passed),
  part("checkout-api-image", "checkout-api", "image", "1 high finding · signed", "found", {
    words: "1 high finding",
    tone: "bad",
  }),
  part("checkout-mobile-image", "checkout-mobile", "image", "Not deployed yet", "found", {
    words: "Not deployed",
    tone: "neutral",
  }),
  part(
    "checkout-db",
    "checkout-db",
    "database",
    "PostgreSQL 17 · seen by the deploy Station in namespace checkout",
    "found",
    ok,
  ),
  part("checkout-ns", "checkout", "namespace", "cluster prod · Production · 3 workloads", "found", ok),
  part("payments", "Payments provider", "outside service", "Shared with Catalog (its home project)", "by hand", {
    words: "Not ours",
    tone: "neutral",
  }),
];

const checkoutConnections: readonly ComponentLink[] = [
  { from: "checkout", to: "checkout-build", label: "builds" },
  { from: "checkout-api", to: "checkout-deploy", label: "builds" },
  { from: "checkout-mobile", to: "checkout-mobile-build", label: "builds" },
  { from: "checkout-build", to: "checkout-web-image", label: "made into" },
  { from: "checkout-deploy", to: "checkout-api-image", label: "made into" },
  { from: "checkout-mobile-build", to: "checkout-mobile-image", label: "made into" },
  { from: "checkout-web-image", to: "checkout-ns", label: "deployed to" },
  { from: "checkout-api-image", to: "checkout-ns", label: "deployed to" },
  { from: "checkout-ns", to: "checkout-db", label: "uses" },
];

const checkoutFindings: readonly Finding[] = [
  {
    id: "cve-2026-31337",
    severity: "high",
    title: "CVE-2026-31337 in libexpat 2.6.2",
    where: "image checkout-api · fixed in 2.6.4 · running in Production",
    componentId: "checkout-api-image",
    openFor: "4 days open",
  },
  {
    id: "dep-x-net",
    severity: "medium",
    title: "Dependency out of date: golang.org/x/net",
    where: "repository checkout-api · an update is ready to merge",
    componentId: "checkout-api",
    openFor: "2 days open",
  },
];

const checkoutSecurity: Security = {
  counts: { critical: 0, high: 1, medium: 2, low: 7 },
  top: checkoutFindings,
  secrets: "none found",
  signed: { done: 3, total: 3 },
  licenses: "allowed",
  scannedAt: ago(120),
};

const checkoutRuns: readonly Run[] = [
  {
    id: "r-checkout-mobile",
    pipeline: "checkout-mobile · build",
    status: "running",
    branch: "feature/saved-carts",
    commit: "5c1d2aa",
    note: "step 3 of 6",
    at: ago(1),
  },
  {
    id: "r-checkout-214",
    pipeline: "checkout · build and test",
    status: "passed",
    branch: "main",
    commit: "91be0c4",
    note: "4m 10s",
    at: ago(120),
  },
  {
    id: "r-checkout-88",
    pipeline: "checkout-api · deploy to development",
    status: "passed",
    branch: "main",
    commit: "7aa1e02",
    note: "1m 22s",
    at: ago(1440),
  },
];

const checkoutEnvironments: readonly Environment[] = [
  { name: "Production", detail: "build 213 · 3 parts", health: "healthy", words: "Healthy" },
  { name: "Development", detail: "build 214 · waiting for approval", health: "attention", words: "Waiting" },
];

const catalogComponents: readonly Component[] = [
  part("catalog", "catalog", "repository", "The tracker · last push 1 hour ago", "home", {
    words: "Failed",
    tone: "bad",
  }),
  part("catalog-sync", "catalog-sync", "repository", "Bank sync jobs · last push 3 days ago", "home", passed),
  part("catalog-build", "build and test", "pipeline", "catalog · step test failed", "found", {
    words: "Failed",
    tone: "bad",
  }),
  part("catalog-payments-sync", "payments-sync", "pipeline", "catalog-sync · failed 6 times", "found", {
    words: "Failed",
    tone: "bad",
  }),
  part("catalog-web-image", "catalog-web", "image", "sha256:b09a… · signed", "found", passed),
  part("catalog-sync-image", "catalog-sync", "image", "sha256:77d2… · signed", "found", passed),
  part("catalog-db", "catalog-db", "database", "PostgreSQL 17 · namespace catalog", "found", ok),
  part("catalog-ns", "catalog", "namespace", "cluster prod · Production · 2 workloads", "found", {
    words: "1 job failing",
    tone: "bad",
  }),
  part("catalog-payments", "Payments provider", "outside service", "Card payments for orders", "home", {
    words: "Credentials expired",
    tone: "warn",
  }),
];

const catalogConnections: readonly ComponentLink[] = [
  { from: "catalog", to: "catalog-build", label: "builds" },
  { from: "catalog-sync", to: "catalog-payments-sync", label: "builds" },
  { from: "catalog-build", to: "catalog-web-image", label: "made into" },
  { from: "catalog-payments-sync", to: "catalog-sync-image", label: "made into" },
  { from: "catalog-web-image", to: "catalog-ns", label: "deployed to" },
  { from: "catalog-sync-image", to: "catalog-ns", label: "deployed to" },
  { from: "catalog-ns", to: "catalog-db", label: "uses" },
  { from: "catalog-sync-image", to: "catalog-payments", label: "calls", dashed: true },
];

function repositories(names: readonly string[], detail: string): Component[] {
  return names.map((n) => part(n, n, "repository", detail, "home", passed));
}

const deliveryComponents: readonly Component[] = [
  ...repositories(
    ["delivery-config", "delivery-scripts", "delivery-cli", "delivery-docs", "delivery-agent"],
    "Platform code",
  ),
  part("dl-check", "full check", "pipeline", "delivery-config · run 412 passed", "found", passed),
  part("dl-docs", "docs site", "pipeline", "delivery-docs · run 77 passed", "found", passed),
  part("dl-image", "delivery-server", "image", "sha256:98a7… · signed", "found", passed),
  part("dl-db", "delivery-db", "database", "PostgreSQL 17 · namespace delivery", "found", ok),
  part("dl-ns", "delivery", "namespace", "cluster prod · Production · 4 workloads", "found", ok),
];

const deliveryConnections: readonly ComponentLink[] = [
  { from: "delivery-config", to: "dl-check", label: "builds" },
  { from: "delivery-docs", to: "dl-docs", label: "builds" },
  { from: "dl-check", to: "dl-image", label: "made into" },
  { from: "dl-image", to: "dl-ns", label: "deployed to" },
  { from: "dl-ns", to: "dl-db", label: "uses" },
];

const identityComponents: readonly Component[] = [
  ...repositories(
    [
      "identity",
      "identity-ops",
      "identity-network",
      "identity-backups",
      "identity-dns",
      "identity-monitoring",
      "identity-secrets",
      "identity-docs",
      "identity-images",
    ],
    "Identity configuration",
  ),
  part("hl-deploy", "deploy", "pipeline", "identity · run 73 passed", "found", passed),
  part("hl-ns", "prod cluster", "namespace", "71 applications · Production", "found", {
    words: "5 need a look",
    tone: "warn",
  }),
];

const identityConnections: readonly ComponentLink[] = [
  { from: "identity", to: "hl-deploy", label: "builds" },
  { from: "hl-deploy", to: "hl-ns", label: "deployed to" },
];

const reportsComponents: readonly Component[] = [
  ...repositories(
    ["reports-console", "reports-bridge-a", "reports-bridge-b", "reports-journal", "reports-alerts", "reports-docs"],
    "Reports software",
  ),
  part("reports-db", "reports-db", "database", "PostgreSQL 17 · namespace reports", "found", ok),
  part("reports-ns", "reports", "namespace", "cluster prod · Production · 3 workloads", "found", ok),
];

const reportsConnections: readonly ComponentLink[] = [{ from: "reports-ns", to: "reports-db", label: "uses" }];

function quietSecurity(medium: number, low: number, top: readonly Finding[] = []): Security {
  return {
    counts: { critical: 0, high: 0, medium, low },
    top,
    secrets: "none found",
    signed: { done: 2, total: 2 },
    licenses: "allowed",
    scannedAt: ago(300),
  };
}

const person = "Riley Chen";

const projects: readonly Project[] = [
  {
    id: "checkout",
    name: "Checkout",
    mark: "B",
    summary: "The storefront cart and payment flow: web and mobile apps and the API.",
    productId: "retail-apps",
    owner: person,
    mine: true,
    starred: true,
    archived: false,
    importance: "high",
    importanceNote: "used by every order",
    tags: ["app", "mobile", "retail"],
    support: "Platform team (Riley)",
    cmdb,
    runsIn: 'cluster "prod" · namespace checkout',
    urls: ["App", "Runbook", "Design doc"],
    lastActivity: { at: ago(120), what: "push by Riley" },
    week: { passed: 17, failed: 1 },
    components: checkoutComponents,
    connections: checkoutConnections,
    runs: checkoutRuns,
    environments: checkoutEnvironments,
    security: checkoutSecurity,
    relationships: [
      { id: "rel-1", kind: "depends on", direction: "depends on", other: "Delivery", note: "sign-in" },
      { id: "rel-2", kind: "runs on", direction: "depends on", other: "Identity · PostgreSQL", note: "database host" },
      { id: "rel-3", kind: "depends on", direction: "depends on", other: "Payments provider", note: "outside service" },
      {
        id: "rel-4",
        kind: "used by",
        direction: "used by",
        other: "Reports",
        note: "shows stock levels in the storefront",
      },
      {
        id: "rel-5",
        kind: "runs on",
        direction: "depends on",
        other: 'cluster "prod" · namespace checkout',
        note: "where it runs",
      },
    ],
  },
  {
    id: "catalog",
    name: "Catalog",
    mark: "F",
    summary: "Product catalog service and its nightly sync jobs.",
    productId: "retail-apps",
    owner: person,
    mine: true,
    starred: true,
    archived: false,
    importance: "high",
    importanceNote: "orders depend on its prices",
    tags: ["app", "money"],
    support: "Platform team (Riley)",
    cmdb,
    runsIn: 'cluster "prod" · namespace catalog',
    urls: ["App", "Runbook"],
    lastActivity: { at: ago(60), what: "run failed" },
    week: { passed: 11, failed: 2 },
    components: catalogComponents,
    connections: catalogConnections,
    runs: [
      {
        id: "r-fin-a41",
        pipeline: "catalog · build and test",
        status: "failed",
        branch: "main",
        commit: "a41c09e",
        note: 'step "test" failed',
        at: ago(60),
      },
      {
        id: "r-fin-sync",
        pipeline: "catalog-sync · payments-sync",
        status: "failed",
        branch: "main",
        commit: "c10e3d2",
        note: 'step "sync" failed',
        at: ago(12),
      },
      {
        id: "r-fin-b",
        pipeline: "catalog · build and test",
        status: "passed",
        branch: "main",
        commit: "e55b10a",
        note: "3m 05s",
        at: ago(2880),
      },
    ],
    environments: [{ name: "Production", detail: "build 98 · 2 parts", health: "failing", words: "1 job failing" }],
    security: quietSecurity(1, 4),
    relationships: [
      {
        id: "rel-f1",
        kind: "depends on",
        direction: "depends on",
        other: "Payments provider",
        note: "outside service",
      },
      { id: "rel-f2", kind: "used by", direction: "used by", other: "Checkout", note: "shares Payments provider" },
    ],
  },
  {
    id: "delivery",
    name: "Delivery",
    mark: "L",
    summary: "Build, release and deployment tooling for every product.",
    productId: "platform",
    owner: person,
    mine: true,
    starred: true,
    archived: false,
    importance: "critical",
    importanceNote: "everything else is released with it",
    tags: ["platform"],
    support: "Platform team (Riley)",
    cmdb,
    runsIn: 'cluster "prod" · namespace delivery',
    urls: ["App", "Docs", "Design doc"],
    lastActivity: { at: ago(25), what: "deploy by Riley" },
    week: { passed: 40, failed: 2 },
    components: deliveryComponents,
    connections: deliveryConnections,
    runs: [
      {
        id: "r-lw-412",
        pipeline: "delivery-config · full check",
        status: "passed",
        branch: "main",
        commit: "98a720f",
        note: "11m 02s",
        at: ago(180),
      },
      {
        id: "r-lw-77",
        pipeline: "delivery-docs · docs site",
        status: "passed",
        branch: "main",
        commit: "3be91c4",
        note: "2m 40s",
        at: ago(600),
      },
    ],
    environments: [{ name: "Production", detail: "build 412 · 4 parts", health: "healthy", words: "Healthy" }],
    security: quietSecurity(0, 3),
    relationships: [{ id: "rel-l1", kind: "used by", direction: "used by", other: "Checkout", note: "sign-in" }],
  },
  {
    id: "identity",
    name: "Identity",
    mark: "H",
    summary: "Sign-in, accounts and access control.",
    productId: "platform",
    owner: person,
    mine: true,
    starred: false,
    archived: false,
    importance: "critical",
    importanceNote: "every product signs in through it",
    tags: ["infrastructure"],
    support: "Platform team (Riley)",
    cmdb,
    runsIn: 'cluster "prod"',
    urls: ["Runbook"],
    lastActivity: { at: ago(25), what: "push by Riley" },
    week: { passed: 6, failed: 0 },
    components: identityComponents,
    connections: identityConnections,
    runs: [
      {
        id: "r-hl-73",
        pipeline: "identity · deploy",
        status: "passed",
        branch: "main",
        commit: "73f64e2",
        note: "1m 48s",
        at: ago(25),
      },
    ],
    environments: [{ name: "Production", detail: "71 apps", health: "attention", words: "5 need a look" }],
    security: quietSecurity(0, 2),
    relationships: [{ id: "rel-h1", kind: "used by", direction: "used by", other: "Checkout", note: "database host" }],
  },
  {
    id: "scratch",
    name: "Scratch",
    mark: "S",
    summary: "Notes and experiments that belong to no product yet.",
    productId: null,
    owner: person,
    mine: false,
    starred: false,
    archived: false,
    importance: "low",
    importanceNote: "nothing depends on it",
    tags: [],
    support: "Platform team (Riley)",
    cmdb,
    runsIn: "nowhere yet",
    urls: [],
    lastActivity: { at: ago(20_000), what: "push by Riley" },
    week: { passed: 0, failed: 0 },
    components: [
      part("scratch-notes", "scratch-notes", "repository", "Notes", "home", { words: "No pipeline", tone: "neutral" }),
    ],
    connections: [],
    runs: [],
    environments: [],
    security: quietSecurity(0, 0),
    relationships: [],
  },
  {
    id: "reports",
    name: "Reports",
    mark: "R",
    summary: "Reporting console, data bridges and the report journal.",
    productId: "insights",
    owner: person,
    mine: true,
    starred: false,
    archived: false,
    importance: "medium",
    importanceNote: "weekly reports",
    tags: ["app", "hardware"],
    support: "Platform team (Riley)",
    cmdb,
    runsIn: 'cluster "prod" · namespace reports',
    urls: ["Console"],
    lastActivity: { at: ago(4320), what: "push by Riley" },
    week: { passed: 0, failed: 0 },
    components: reportsComponents,
    connections: reportsConnections,
    runs: [],
    environments: [{ name: "Production", detail: "3 workloads", health: "healthy", words: "Healthy" }],
    security: quietSecurity(0, 1),
    relationships: [
      {
        id: "rel-r1",
        kind: "depends on",
        direction: "depends on",
        other: "Checkout",
        note: "shows stock levels in the storefront",
      },
    ],
  },
];

/** sampleSource answers every read with the same sample portfolio; its times are relative to when the page loaded. */
export const sampleSource: ProjectsSource = {
  portfolio: (): Promise<Portfolio> => Promise.resolve({ products, projects, unsorted: 32 }),
};
