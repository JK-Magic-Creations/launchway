import { render, screen, waitFor } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { App } from "../App";
import { installServer } from "../test/mockApi";
import { scan } from "../test/axe";
import { launchTree } from "../test/launchFixtures";
import { environment } from "../test/fixtures";

// The Applications pages of a Project, one application's tabs, and the administrator's page of grants, scanned by axe-core in both themes.
const dep = (env: string, version: string): never => ({
  id: "dep_" + env, run_id: "run_" + env, run_number: 7, project: "payments-api", step: "deploy", environment: env, service: "api", target: "t", application: "pay-" + env, mode: "argocd", version, commit: "abcdef1234567", branch: "main",
  changed: true, phase: "healthy", detail: "", opened_at: Date.now() - 60_000, holding: false, observed_at: Date.now(), observer: "d1",
  snapshot: { app: { found: true, sync: env === "production" ? "OutOfSync" : "Synced", health: "Healthy", source: 0, automated: false, revision: "abc", resources: [{ kind: "Deployment", name: "api", namespace: "shop", found: true, sync: "Synced", health: "Healthy" }] } },
}) as never;
const access = { view: true, forward: true, shell: true, debug: false, production: false, reason_needed: false, record: true, idle_seconds: 600, max_seconds: 3600 };
const toggle = { key: "checkout-v2", type: "boolean", kind: "release", description: "new checkout", level: "project", salt: "", default: false, safe_value: false, client_visible: false, owner: "", tags: [], version: 1, created_at: 1, created_by: "sam", updated_at: 1, updated_by: "sam", inherited: false, stale: [],
  environments: [{ environment: "staging", configured: true, mode: "on", serves: "true", version: 1, waiting: 0, state: { on: true, off_value: false, fallthrough: { value: true } } }] };

describe.each(["light", "dark"])("the Applications pages, %s theme", (theme) => {
  beforeEach(() => { HTMLCanvasElement.prototype.getContext = (() => null) as never; document.documentElement.setAttribute("data-theme", theme); });
  afterEach(() => { document.documentElement.removeAttribute("data-theme"); vi.unstubAllGlobals(); });

  const open = async (path: string) => {
    installServer({
      "/api/v1/environments": [
        environment({ name: "staging", projects: ["payments-api"], services: [{ project: "payments-api", service: "api", waiting: [], last: dep("staging", "2.4.1") }] }),
        environment({ name: "production", protected: true, projects: ["payments-api"], services: [{ project: "payments-api", service: "api", waiting: [], last: dep("production", "2.4.0") }] }),
      ],
      "/api/v1/runs/run_staging/deployments/dep_staging/access": access,
      "/api/v1/runs/run_production/deployments/dep_production/access": { ...access, shell: false, production: true, reason_needed: true, why: { "access.shell": "access.shell on environment production, a production environment, needs a grant that names production exactly" } },
      "/api/v1/runs/run_staging/deployments/dep_staging/inspect": { ...launchTree(), run: "run_staging", deployment: "dep_staging", environment: "staging" },
      "/api/v1/runs/run_staging/deployments/dep_staging/inspect/events": { events: [{ pod: "shop-aaa-1", type: "Warning", reason: "BackOff", message: "Back-off restarting", count: 3, last: Date.now() - 5000 }] },
      "/api/v1/projects/payments-api/toggles": { project: "payments-api", environments: ["staging", "production"], waiting: [], toggles: [toggle] },
      "/api/v1/projects/payments-api/variables": { rule: "", level: "project", words: {}, variables: [{ name: "DB", type: "secret", value: "x", display: "vault:kv/pay#db", set_here: true, can_override: true, from: { kind: "level", level: "project" }, chain: [], why: "" }] },
      "/api/v1/access/grants": { grants: [{ group: "devs", permissions: ["access.view", "access.shell"], environments: ["staging", "dev-*"], production_exact: ["staging"] }], limits: { idle_seconds: 600, max_seconds: 3600, sessions_per_user: 3, record: true, recording_retention_days: 90, forward_window_seconds: 1800 } },
      "/api/v1/access/sessions": { sessions: [{ id: "s1", kind: "exec", actor: "ada", project: "payments-api", airfield: "staging", run_id: "run_staging", deployment: "dep_staging", state: "done", started_at: Date.now() - 1000 }] },
    });
    history.replaceState(null, "", path);
    render(<App />);
    await waitFor(() => screen.getByRole("main"), { timeout: 8000 });
  };
  const expectClean = async (what: string) => {
    await new Promise((r) => setTimeout(r, 200));
    const found = await scan(document.body, { page: true });
    expect(found, `${what} (${theme}):\n${found.map((f) => `${f.rule}: ${f.help}\n  ${f.nodes.join("\n  ")}`).join("\n")}`).toEqual([]);
  };

  it("the list of a Project's applications", async () => {
    await open("/units/payments/applications");
    await screen.findByTestId("applications", {}, { timeout: 8000 });
    await expectClean("list");
  }, 20000);
  it("an application's resources and pods", async () => {
    await open("/units/payments/applications/payments-api/api?env=staging");
    await screen.findByTestId("pods", {}, { timeout: 8000 });
    await expectClean("resources");
  }, 20000);
  it.each(["events", "toggles", "secrets", "configuration", "history", "metrics", "access"])("the %s tab", async (tab) => {
    await open(`/units/payments/applications/payments-api/api?env=staging&tab=${tab}`);
    await screen.findByRole("tabpanel", {}, { timeout: 8000 });
    await new Promise((r) => setTimeout(r, 400));
    await expectClean(tab);
  }, 20000);
  it("the administrator's page of grants", async () => {
    await open("/settings/access/workloads");
    await screen.findByTestId("grants-table", {}, { timeout: 8000 });
    await expectClean("grants");
  }, 20000);
});
