import type { Tone } from "../kit/RowList.tsx";
import type { Component, ComponentKind, Portfolio, Product, Project, Severity } from "./model.ts";

/** A result in words and a tone: the words carry the meaning, the tone only helps. */
export type Result = { readonly words: string; readonly tone: Tone };

export const severities: readonly Severity[] = ["critical", "high", "medium", "low"];

export const kindWords: Readonly<Record<ComponentKind, string>> = {
  repository: "Repository",
  pipeline: "Pipeline",
  image: "Image",
  database: "Database",
  namespace: "Namespace",
  "outside service": "Outside service",
};

const pluralWords: Readonly<Record<ComponentKind, string>> = {
  repository: "repositories",
  pipeline: "pipelines",
  image: "images",
  database: "databases",
  namespace: "namespaces",
  "outside service": "outside services",
};

const singularWords: Readonly<Record<ComponentKind, string>> = {
  repository: "repository",
  pipeline: "pipeline",
  image: "image",
  database: "database",
  namespace: "namespace",
  "outside service": "outside service",
};

/** kindCounts counts the project's components by kind, in a fixed order, leaving out the kinds it has none of. */
export function kindCounts(
  components: readonly Component[],
): readonly { readonly kind: ComponentKind; readonly count: number; readonly words: string }[] {
  const order: readonly ComponentKind[] = [
    "repository",
    "pipeline",
    "image",
    "database",
    "namespace",
    "outside service",
  ];
  return order
    .map((kind) => ({ kind, count: components.filter((c) => c.kind === kind).length }))
    .filter((k) => k.count > 0)
    .map((k) => ({ ...k, words: k.count === 1 ? singularWords[k.kind] : pluralWords[k.kind] }));
}

export function countOf(project: Project, kind: ComponentKind): number {
  return project.components.filter((c) => c.kind === kind).length;
}

/** build says how the project's builds are doing, from its newest run. */
export function build(project: Project): Result {
  if (countOf(project, "pipeline") === 0) {
    return { words: "No pipeline", tone: "neutral" };
  }
  const newest = project.runs[0];
  if (newest === undefined) {
    return { words: "No runs yet", tone: "neutral" };
  }
  return newest.status === "failed" ? { words: "Failing", tone: "bad" } : { words: "Passing", tone: "ok" };
}

/** live says how what runs is doing: the worst of its environments. */
export function live(project: Project): Result {
  const worst =
    project.environments.find((e) => e.health === "failing") ??
    project.environments.find((e) => e.health === "attention");
  if (project.environments.length === 0) {
    return { words: "Not deployed", tone: "neutral" };
  }
  if (worst === undefined) {
    return { words: "Healthy", tone: "ok" };
  }
  return { words: worst.words, tone: worst.health === "failing" ? "bad" : "warn" };
}

/** needsAttention is true for a project whose newest run failed or whose environment is not healthy. */
export function needsAttention(project: Project): boolean {
  return build(project).tone === "bad" || live(project).tone === "bad" || live(project).tone === "warn";
}

export function projectsOf(portfolio: Portfolio, product: Product): readonly Project[] {
  return portfolio.projects.filter((p) => p.productId === product.id);
}

/** securityOf adds up the findings of several projects. */
export function securityOf(projects: readonly Project[]): Readonly<Record<Severity, number>> {
  const total: Record<Severity, number> = { critical: 0, high: 0, medium: 0, low: 0 };
  for (const p of projects) {
    for (const s of severities) {
      total[s] += p.security.counts[s];
    }
  }
  return total;
}

/** worstSeverity is the most serious severity that has a finding, or null when there is none. */
export function worstSeverity(counts: Readonly<Record<Severity, number>>): Severity | null {
  return severities.find((s) => counts[s] > 0) ?? null;
}

export function weekOf(projects: readonly Project[]): { readonly passed: number; readonly failed: number } {
  return {
    passed: projects.reduce((n, p) => n + p.week.passed, 0),
    failed: projects.reduce((n, p) => n + p.week.failed, 0),
  };
}

export function originCounts(project: Project): { readonly found: number; readonly byHand: number } {
  return {
    found: project.components.filter((c) => c.origin !== "by hand").length,
    byHand: project.components.filter((c) => c.origin === "by hand").length,
  };
}

/** A part of the list: the projects of one product, or the ones in none. */
type Group = { readonly id: string; readonly product: Product | null; readonly projects: readonly Project[] };

/** groupByProduct puts each project under its product, in the order of the products, and the projects in no product last. */
export function groupByProduct(portfolio: Portfolio, shown: readonly Project[]): readonly Group[] {
  const groups: Group[] = portfolio.products
    .map((product) => ({ id: product.id, product, projects: shown.filter((p) => p.productId === product.id) }))
    .filter((g) => g.projects.length > 0);
  const loose = shown.filter((p) => p.productId === null);
  return loose.length === 0 ? groups : [...groups, { id: "none", product: null, projects: loose }];
}

export type Filter = "all" | "mine" | "starred" | "attention" | "archived";

/** filterProjects keeps the projects of one tab and the ones whose name, owner, summary or tags hold every word typed. Archived
 * projects are shown only in their own tab. */
export function filterProjects(projects: readonly Project[], tab: Filter, query: string): readonly Project[] {
  const words = query
    .toLowerCase()
    .split(/\s+/)
    .filter((w) => w !== "");
  return projects.filter((p) => {
    const inTab =
      tab === "archived"
        ? p.archived
        : !p.archived &&
          (tab === "all" ||
            (tab === "mine" && p.mine) ||
            (tab === "starred" && p.starred) ||
            (tab === "attention" && needsAttention(p)));
    const text = `${p.name} ${p.owner} ${p.summary} ${p.tags.join(" ")}`.toLowerCase();
    return inTab && words.every((w) => text.includes(w));
  });
}

export type Sort = "activity" | "name";

export function sortProjects(projects: readonly Project[], by: Sort): readonly Project[] {
  const sorted = [...projects];
  if (by === "name") {
    sorted.sort((a, b) => a.name.localeCompare(b.name));
  } else {
    sorted.sort((a, b) => b.lastActivity.at.localeCompare(a.lastActivity.at));
  }
  return sorted;
}

/** A link between two named things: who depends on whom, in one direction. */
type Dependency = { readonly from: string; readonly to: string; readonly label: string };

/** dependenciesOf reads the project's relationships as arrows from the one that depends to the one depended on, so "Checkout
 * depends on Delivery" and "Delivery is used by Checkout" are one arrow, not two. */
export function dependenciesOf(project: Project): readonly Dependency[] {
  return project.relationships.map((r) =>
    r.direction === "depends on"
      ? { from: project.name, to: r.other, label: r.kind }
      : { from: r.other, to: project.name, label: "depends on" },
  );
}

export function uniqueDependencies(all: readonly Dependency[]): readonly Dependency[] {
  const seen = new Set<string>();
  return all.filter((d) => {
    const key = `${d.from}>${d.to}`;
    if (seen.has(key)) {
      return false;
    }
    seen.add(key);
    return true;
  });
}
