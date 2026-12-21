// The shapes the Projects pages read. They follow the proposal in the API proposal for Projects and the repository pages: an Organization
// holds products (the business applications of a configuration database), a product holds projects (application services), a
// project holds components of many kinds, and typed relationships join them. Nothing here is written by the pages: no operation
// of the server gives it yet, so a page reads it only through a ProjectsSource (source.ts).

type Importance = "critical" | "high" | "medium" | "low";

/** Where a record of the configuration database lives: the built-in inventory, or a system the Organization connected. */
type Cmdb = { readonly linked: boolean; readonly system: string };

export type Product = {
  readonly id: string;
  readonly name: string;
  readonly mark: string;
  readonly summary: string;
  readonly owner: string;
  readonly importance: Importance;
  readonly cmdb: Cmdb;
};

export type ComponentKind = "repository" | "pipeline" | "image" | "database" | "namespace" | "outside service";

/** How a component came to be in the project: it is the project's own ("home"), it was found by a build or a deployment, or a
 * person added it. A component may sit in several projects; "home" names the one that owns it. */
type Origin = "home" | "found" | "by hand";

export type Component = {
  readonly id: string;
  readonly name: string;
  readonly kind: ComponentKind;
  readonly detail: string;
  readonly origin: Origin;
  /** What it is doing now, in words: "Passed", "Healthy", "Not ours". */
  readonly state: { readonly words: string; readonly tone: "neutral" | "ok" | "warn" | "bad" };
};

/** A link between two components of the project that a build or a deployment recorded. */
export type ComponentLink = {
  readonly from: string;
  readonly to: string;
  readonly label: string;
  readonly dashed?: boolean;
};

export type Run = {
  readonly id: string;
  readonly pipeline: string;
  readonly status: "passed" | "failed" | "running";
  readonly branch: string;
  readonly commit: string;
  /** How long it took, or the step it failed or is at. */
  readonly note: string;
  readonly at: string;
};

export type Severity = "critical" | "high" | "medium" | "low";

export type Finding = {
  readonly id: string;
  readonly severity: Severity;
  readonly title: string;
  /** The component it was found in, and where that runs. */
  readonly where: string;
  readonly componentId: string;
  readonly openFor: string;
};

export type Security = {
  readonly counts: Readonly<Record<Severity, number>>;
  readonly top: readonly Finding[];
  readonly secrets: string;
  readonly signed: { readonly done: number; readonly total: number };
  readonly licenses: string;
  readonly scannedAt: string;
};

export type Environment = {
  readonly name: string;
  readonly detail: string;
  readonly health: "healthy" | "attention" | "failing";
  readonly words: string;
};

/** A typed relationship to something outside the project or of another project; the kind is one of the built-in kinds or the
 * Organization's own word. */
export type Relationship = {
  readonly id: string;
  readonly kind: string;
  readonly direction: "depends on" | "used by";
  readonly other: string;
  readonly note: string;
};

export type Project = {
  readonly id: string;
  readonly name: string;
  readonly mark: string;
  readonly summary: string;
  readonly productId: string | null;
  readonly owner: string;
  readonly mine: boolean;
  readonly starred: boolean;
  readonly archived: boolean;
  readonly importance: Importance;
  readonly importanceNote: string;
  readonly tags: readonly string[];
  readonly support: string;
  readonly cmdb: Cmdb;
  readonly runsIn: string;
  readonly urls: readonly string[];
  readonly lastActivity: { readonly at: string; readonly what: string };
  readonly week: { readonly passed: number; readonly failed: number };
  readonly components: readonly Component[];
  readonly connections: readonly ComponentLink[];
  readonly runs: readonly Run[];
  readonly environments: readonly Environment[];
  readonly security: Security;
  readonly relationships: readonly Relationship[];
};

/** Everything the Projects pages show, read at once. */
export type Portfolio = {
  readonly products: readonly Product[];
  readonly projects: readonly Project[];
  /** Repositories that are in no project yet. */
  readonly unsorted: number;
};

export type ProjectsSource = {
  readonly portfolio: (signal: AbortSignal) => Promise<Portfolio>;
};
