// What the Applications pages work out from the installation's state: one application is one service of one Repository, seen
// in every environment it has been launched to. Pure functions, tested without a browser.

import type { EnvironmentView, UnitView } from "../../api";
import type { ProjectInventory } from "../../projectsApi";
import { needsLook, type AppRow } from "../../guided/derive";

/** The runtimes an application can run on. Every launch today goes to Kubernetes through Argo CD. */
export type Runtime = "kubernetes";
export const RUNTIME_WORD: Record<Runtime, string> = { kubernetes: "Kubernetes" };

export interface AppCell {
  environment: string;
  target: string;
  protected: boolean;
  unit: UnitView;
  version: string;
  app?: AppRow;
  /** Argo CD says the cluster differs from Git. */
  drifted: boolean;
  /** Not healthy: degraded, missing, failed to sync, or the last launch failed. */
  unhealthy: boolean;
}

export interface Application {
  key: string;
  /** The Repository the service is built from. */
  repo: string;
  service: string;
  runtime: Runtime;
  cells: AppCell[];
}

/** The Repositories of a Project, as the names the launches use for them. */
export function reposOf(inv: Pick<ProjectInventory, "components"> | null): Set<string> {
  return new Set((inv?.components ?? []).filter((c) => c.kind === "repository").map((c) => c.ref));
}

export const appKey = (repo: string, service: string) => `${repo}/${service}`;

/** The address of one application's page, with an environment chosen when one is given. */
export function applicationHref(unit: string, repo: string, service: string, environment?: string): string {
  const e = encodeURIComponent;
  return `/units/${e(unit)}/applications/${e(repo)}/${e(service)}${environment ? "?env=" + e(environment) : ""}`;
}
export const applicationsHref = (unit: string) => `/units/${encodeURIComponent(unit)}/applications`;

/** The applications of the given Repositories (every Repository when none is given), each with one cell per environment it was launched to. */
export function applicationsOf(envs: EnvironmentView[], apps: AppRow[], repos?: Set<string> | null): Application[] {
  const byName = new Map(apps.map((a) => [a.name, a]));
  const out = new Map<string, Application>();
  for (const env of envs) {
    for (const u of env.services) {
      if (repos && !repos.has(u.project)) continue;
      if (!u.last && !u.current) continue;
      const k = appKey(u.project, u.service);
      let a = out.get(k);
      if (!a) { a = { key: k, repo: u.project, service: u.service, runtime: "kubernetes", cells: [] }; out.set(k, a); }
      const app = u.last?.application ? byName.get(u.last.application) : undefined;
      const failed = u.last?.verdict === "failed" || u.last?.verdict === "rollback_failed";
      a.cells.push({
        environment: env.name, target: env.target, protected: !!env.protected, unit: u,
        version: u.last?.version ?? "", app,
        drifted: app?.sync === "OutOfSync",
        unhealthy: failed || (app ? needsLook(app) && app.sync !== "OutOfSync" : false),
      });
    }
  }
  return [...out.values()].sort((x, y) => x.repo.localeCompare(y.repo) || x.service.localeCompare(y.service));
}

export type AppFilter = "all" | "unhealthy" | "drifted";

export function matches(a: Application, f: AppFilter, q: string): boolean {
  if (q && !`${a.repo} ${a.service}`.toLowerCase().includes(q.toLowerCase())) return false;
  if (f === "unhealthy") return a.cells.some((c) => c.unhealthy);
  if (f === "drifted") return a.cells.some((c) => c.drifted);
  return true;
}

/** The environments of every application together, in the order the installation lists them. */
export function environmentsOf(list: Application[], order: EnvironmentView[]): string[] {
  const seen = new Set(list.flatMap((a) => a.cells.map((c) => c.environment)));
  return order.map((e) => e.name).filter((n) => seen.has(n));
}

/** Variables that differ between two environments, for the Configuration tab: a name present in one, or with another value. */
export interface VarDiff { name: string; left?: string; right?: string; kind: "same" | "different" | "only-left" | "only-right" }
export function compareVariables(left: { name: string; display: string }[], right: { name: string; display: string }[]): VarDiff[] {
  const l = new Map(left.map((v) => [v.name, v.display]));
  const r = new Map(right.map((v) => [v.name, v.display]));
  const names = [...new Set([...l.keys(), ...r.keys()])].sort();
  return names.map((name) => {
    const a = l.get(name), b = r.get(name);
    const kind: VarDiff["kind"] = a === undefined ? "only-right" : b === undefined ? "only-left" : a === b ? "same" : "different";
    return { name, left: a, right: b, kind };
  });
}

// ---- who may open a terminal or a port where ----

/** A pattern as a grant writes it: * and ? only (path.Match on the server). */
export function globMatch(pattern: string, s: string): boolean {
  const re = new RegExp("^" + pattern.replace(/[.+^${}()|\\]/g, "\\$&").replace(/\*/g, "[^/]*").replace(/\?/g, "[^/]") + "$");
  return re.test(s);
}
export const isPattern = (s: string) => /[*?[\\]/.test(s);

/** A production environment: one marked protected, or whose name says prod. The same rule as the server's. */
export const isProduction = (name: string, prot: boolean) => prot || name.toLowerCase().includes("prod");

interface GrantLike { permissions: string[]; environments: string[]; projects?: string[] }

/** The permissions a grant gives in an environment: on a production environment, forward, shell and debug count only when the grant names it exactly. */
export function grantReach(g: GrantLike, repo: string, environment: string, production: boolean): string[] {
  if (g.projects?.length && !g.projects.some((p) => globMatch(p, repo))) return [];
  return g.permissions.filter((p) => g.environments.some((e) => (production && p !== "access.view" ? !isPattern(e) && e === environment : globMatch(e, environment))));
}
