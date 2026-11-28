import { describe, expect, it } from "vitest";
import type { DeploymentView, EnvironmentView, UnitView } from "../../api";
import type { AppRow } from "../../guided/derive";
import { applicationHref, applicationsOf, compareVariables, globMatch, grantReach, isProduction, matches, reposOf } from "./model";

const dep = (o: Partial<DeploymentView> = {}): DeploymentView => ({ id: "d1", run_id: "r1", run_number: 1, project: "shop-api", step: "deploy", environment: "dev", service: "api", target: "t", application: "shop-dev", mode: "argocd", version: "1.0.0", changed: true, phase: "healthy", detail: "", opened_at: 1, holding: false, ...o }) as DeploymentView;
const unit = (project: string, service: string, last?: DeploymentView): UnitView => ({ project, service, waiting: [], last });
const env = (name: string, services: UnitView[], protectedEnv = false): EnvironmentView => ({ name, target: "t", queue: "q", projects: [], services, protected: protectedEnv });
const app = (o: Partial<AppRow>): AppRow => ({ name: "shop-dev", environment: "dev", project: "shop-api", service: "api", sync: "Synced", health: "Healthy", version: "1.0.0", run: null, observedAt: 1, target: "t", ...o }) as AppRow;

describe("applications of a project", () => {
  const envs = [
    env("dev", [unit("shop-api", "api", dep()), unit("other", "x", dep({ application: "o" }))]),
    env("prod", [unit("shop-api", "api", dep({ environment: "prod", application: "shop-prod", version: "0.9.0" }))], true),
  ];
  const apps = [app({}), app({ name: "shop-prod", environment: "prod", sync: "OutOfSync" })];
  it("groups one service across environments and leaves out the Repositories of other Projects", () => {
    const list = applicationsOf(envs, apps, new Set(["shop-api"]));
    expect(list).toHaveLength(1);
    expect(list[0].cells.map((c) => [c.environment, c.version, c.drifted, c.protected])).toEqual([["dev", "1.0.0", false, false], ["prod", "0.9.0", true, true]]);
  });
  it("filters by health, drift and name", () => {
    const [a] = applicationsOf(envs, apps, new Set(["shop-api"]));
    expect(matches(a, "drifted", "")).toBe(true);
    expect(matches(a, "unhealthy", "")).toBe(false);
    expect(matches(a, "all", "ap")).toBe(true);
    expect(matches(a, "all", "zzz")).toBe(false);
  });
  it("counts a failed launch as not healthy", () => {
    const failed = [env("dev", [unit("shop-api", "api", dep({ verdict: "failed" }))])];
    expect(applicationsOf(failed, [], null)[0].cells[0].unhealthy).toBe(true);
  });
  it("finds a Project's Repositories among its components and builds addresses", () => {
    expect([...reposOf({ components: [{ kind: "repository", ref: "shop-api" }, { kind: "pipeline", ref: "x/y" }] } as never)]).toEqual(["shop-api"]);
    expect(applicationHref("pay ments", "shop-api", "api", "prod")).toBe("/units/pay%20ments/applications/shop-api/api?env=prod");
  });
});

describe("configuration compared", () => {
  it("says what is the same, different and in only one", () => {
    const d = compareVariables([{ name: "A", display: "1" }, { name: "B", display: "x" }, { name: "C", display: "c" }], [{ name: "A", display: "1" }, { name: "B", display: "y" }, { name: "D", display: "d" }]);
    expect(d.map((x) => [x.name, x.kind])).toEqual([["A", "same"], ["B", "different"], ["C", "only-left"], ["D", "only-right"]]);
  });
});

describe("who may reach an environment", () => {
  it("matches patterns the way a grant writes them", () => {
    expect(globMatch("dev-*", "dev-eu")).toBe(true);
    expect(globMatch("dev-*", "prod")).toBe(false);
    expect(globMatch("prod-?", "prod-1")).toBe(true);
  });
  it("treats an environment named prod or marked protected as production", () => {
    expect(isProduction("prod-eu", false)).toBe(true);
    expect(isProduction("staging", true)).toBe(true);
    expect(isProduction("staging", false)).toBe(false);
  });
  it("lets a pattern reach production for reading but not for a shell", () => {
    const g = { permissions: ["access.view", "access.shell"], environments: ["*"] };
    expect(grantReach(g, "shop", "prod", true)).toEqual(["access.view"]);
    expect(grantReach(g, "shop", "dev", false)).toEqual(["access.view", "access.shell"]);
    expect(grantReach({ ...g, environments: ["prod"] }, "shop", "prod", true)).toEqual(["access.view", "access.shell"]);
    expect(grantReach({ ...g, projects: ["pay-*"] }, "shop", "dev", false)).toEqual([]);
  });
});
