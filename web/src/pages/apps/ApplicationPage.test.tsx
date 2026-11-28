import { render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { beforeEach, describe, expect, it, vi } from "vitest";
import type { DeploymentView } from "../../api";
import type { AccessView } from "../../accessApi";
import { MeContext } from "../../auth";
import { InstallationProvider } from "../../guided/facts";
import { environment, me } from "../../test/fixtures";
import { launchTree } from "../../test/launchFixtures";

vi.mock("../../api", async (orig) => {
  const real = await orig<typeof import("../../api")>();
  return { ...real, api: { ...real.api, projects: vi.fn().mockResolvedValue([]), runs: vi.fn().mockResolvedValue([]), runners: vi.fn().mockResolvedValue([]), environments: vi.fn(), deployments: vi.fn().mockResolvedValue([]) } };
});
vi.mock("../../configApi", async (orig) => ({ ...(await orig<typeof import("../../configApi")>()), configApi: { libraries: vi.fn().mockResolvedValue([]) } }));
vi.mock("../../launchApi", async (orig) => ({ ...(await orig<typeof import("../../launchApi")>()), launchApi: { tree: vi.fn(), logs: vi.fn().mockResolvedValue({ lines: [] }), streamUrl: vi.fn(() => "/x") } }));
vi.mock("../../accessApi", async (orig) => ({ ...(await orig<typeof import("../../accessApi")>()), accessApi: { view: vi.fn(), events: vi.fn(), describe: vi.fn(), open: vi.fn(), close: vi.fn(), input: vi.fn(), streamUrl: vi.fn(() => "/s"), sessions: vi.fn(), recordingHref: vi.fn(), grants: vi.fn() } }));
vi.mock("../../togglesApi", async (orig) => ({ ...(await orig<typeof import("../../togglesApi")>()), togglesApi: { list: vi.fn(), setState: vi.fn(), create: vi.fn() } }));
vi.mock("../../variablesApi", async (orig) => ({ ...(await orig<typeof import("../../variablesApi")>()), variablesApi: { project: vi.fn() } }));

import { api } from "../../api";
import { accessApi } from "../../accessApi";
import { launchApi } from "../../launchApi";
import { togglesApi } from "../../togglesApi";
import { variablesApi } from "../../variablesApi";
import { ApplicationPage } from "./ApplicationPage";

const dep = (env: string, version: string): DeploymentView => ({
  id: "dep_" + env, run_id: "run_" + env, run_number: 7, project: "shop-api", step: "deploy", environment: env, service: "api", target: "t", application: "shop-" + env, mode: "argocd",
  version, commit: "abcdef1234567", branch: "main", changed: true, phase: "healthy", detail: "", opened_at: Date.now() - 60_000, holding: false, observed_at: Date.now(), observer: "d1",
  snapshot: { app: { found: true, sync: "Synced", health: "Healthy", source: 0, automated: false, revision: "abc", resources: [{ kind: "Deployment", name: "api", namespace: "shop", found: true, sync: "Synced", health: "Healthy" }] } },
}) as unknown as DeploymentView;

const access = (o: Partial<AccessView> = {}): AccessView => ({ view: true, forward: false, shell: false, debug: false, production: false, reason_needed: false, record: true, idle_seconds: 600, max_seconds: 3600, why: {
  "access.shell": "access.shell is off for you on environment dev: an administrator grants it in workload_access.grants", "access.forward": "access.forward is off for you on environment dev", ...{} }, ...o });

function show(tab = "", acc: AccessView = access(), perRun?: (run: string) => AccessView) {
  const m = me();
  vi.mocked(api.environments).mockResolvedValue([
    environment({ name: "dev", projects: ["shop-api"], services: [{ project: "shop-api", service: "api", waiting: [], last: dep("dev", "1.4.0") }] }),
    environment({ name: "prod", protected: true, projects: ["shop-api"], services: [{ project: "shop-api", service: "api", waiting: [], last: dep("prod", "1.3.0") }] }),
  ]);
  vi.mocked(accessApi.view).mockImplementation(async (r) => perRun?.(r) ?? acc);
  vi.mocked(accessApi.grants).mockResolvedValue({ grants: [{ group: "devs", permissions: ["access.view", "access.shell"], environments: ["dev-*", "dev"], production_exact: ["dev"] }], limits: { idle_seconds: 600, max_seconds: 3600, sessions_per_user: 3, record: true, recording_retention_days: 90, forward_window_seconds: 1800 } });
  vi.mocked(launchApi.tree).mockResolvedValue(launchTree());
  history.pushState(null, "", `/units/shop/applications/shop-api/api?env=dev${tab ? "&tab=" + tab : ""}`);
  render(<MeContext.Provider value={m}><InstallationProvider me={m} approvals={[]}><ApplicationPage unit="shop" repo="shop-api" service="api" /></InstallationProvider></MeContext.Provider>);
}

beforeEach(() => { localStorage.clear(); vi.clearAllMocks(); });

describe("an application's page", () => {
  it("names the version, the Flight and the change that launched it, and picks an environment", async () => {
    show();
    expect(await screen.findByRole("heading", { level: 1, name: "api" })).toBeInTheDocument();
    const facts = await screen.findByTestId("launched");
    expect(within(facts).getByText("1.4.0")).toBeInTheDocument();
    expect(within(facts).getByText(/^abcdef/)).toBeInTheDocument();
    const picker = screen.getByLabelText("Environment");
    expect(within(picker).getAllByRole("option").map((o) => o.textContent)).toEqual(["dev", "prod"]);
    await userEvent.setup().selectOptions(picker, "prod");
    expect(await screen.findByText(/production: stricter rules apply/)).toBeInTheDocument();
    expect(within(screen.getByTestId("launched")).getByText("1.3.0")).toBeInTheDocument();
  });
  it("turns off the terminal and the port with the reason when there is no grant", async () => {
    show();
    const pods = await screen.findByTestId("pods");
    const term = within(pods).getAllByRole("button", { name: "Terminal" })[0];
    expect(term).toBeDisabled();
    expect(term).toHaveAttribute("title", expect.stringContaining("access.shell is off for you"));
    expect(within(pods).getAllByRole("button", { name: "Port-forward" })[0]).toBeDisabled();
    expect(within(pods).getAllByRole("button", { name: "Logs" })[0]).toBeEnabled();
    expect(screen.getByText(/Open a terminal in a pod:/)).toBeInTheDocument();
  });
  it("turns the terminal on where the grant allows it, and says the stricter rule on production", async () => {
    show("", access({ shell: true, forward: true, production: true, reason_needed: true }));
    const pods = await screen.findByTestId("pods");
    expect(within(pods).getAllByRole("button", { name: "Terminal" })[0]).toBeEnabled();
    expect(within(pods).getAllByRole("button", { name: "Port-forward" })[0]).toBeEnabled();
    expect(screen.getByText(/needs a grant that names dev exactly/)).toBeInTheDocument();
  });
  it("opens a pod's port as a link that goes to a new tab, asking why on production", async () => {
    show("", access({ forward: true, production: true, reason_needed: true }));
    vi.mocked(accessApi.open).mockResolvedValue({ id: "s1", kind: "forward", expires_at: Date.now() + 600_000, read_only: false, recorded: false, url: "https://pods.example/access/f/open/tok" });
    const user = userEvent.setup();
    await user.click(within(await screen.findByTestId("pods")).getAllByRole("button", { name: "Port-forward" })[0]);
    const dlg = await screen.findByRole("dialog");
    await user.type(within(dlg).getByLabelText("Port in the pod"), "{Control>}a{/Control}8080");
    await user.type(within(dlg).getByLabelText("Why do you need it?"), "check the health page");
    await user.click(within(dlg).getByRole("button", { name: "Open the port" }));
    const link = await within(dlg).findByRole("link", { name: /Open port 8080 in a new tab/ });
    expect(link).toHaveAttribute("href", "https://pods.example/access/f/open/tok");
    expect(link).toHaveAttribute("target", "_blank");
    expect(link).toHaveAttribute("rel", expect.stringContaining("noopener"));
    expect(accessApi.open).toHaveBeenCalledWith("run_dev", "dep_dev", expect.objectContaining({ kind: "forward", mode: "http", port: 8080, reason: "check the health page" }));
  });
  it("lists feature toggles of this environment and saves a change with a reason", async () => {
    vi.mocked(togglesApi.list).mockResolvedValue({ project: "shop-api", environments: ["dev", "prod"], waiting: [], toggles: [{
      key: "checkout-v2", type: "boolean", kind: "release", description: "new checkout", level: "project", salt: "", default: false, safe_value: false, client_visible: false, owner: "", tags: [], version: 1, created_at: 1, created_by: "sam", updated_at: 1, updated_by: "sam", inherited: false, stale: [],
      environments: [{ environment: "dev", configured: true, mode: "on", serves: "true", version: 1, waiting: 0, state: { on: true, off_value: false, fallthrough: { value: true } } }],
    }] } as never);
    vi.mocked(togglesApi.setState).mockResolvedValue({ change: { id: 5 }, waiting: false } as never);
    show("toggles");
    const list = await screen.findByTestId("toggles");
    expect(within(list).getByText("checkout-v2")).toBeInTheDocument();
    const user = userEvent.setup();
    await user.click(within(list).getByRole("button", { name: /Edit/ }));
    const dlg = await screen.findByRole("dialog");
    const save = within(dlg).getByRole("button", { name: "Save the change" });
    expect(save).toBeDisabled();
    await user.type(within(dlg).getByLabelText("Why"), "ramp up");
    await user.click(save);
    await waitFor(() => expect(togglesApi.setState).toHaveBeenCalledWith("shop-api", "checkout-v2", "dev", expect.objectContaining({ reason: "ramp up" })));
  });
  it("shows secrets as references and never as values", async () => {
    vi.mocked(variablesApi.project).mockResolvedValue({ rule: "", level: "project", words: {}, variables: [
      { name: "DB_PASSWORD", type: "secret", value: "SHOULD-NEVER-SHOW", display: "vault:kv/shop#db", description: "", set_here: true, can_override: true, from: { kind: "level", level: "project", scope: "shop-api" }, chain: [], why: "set at project" },
      { name: "LOG_LEVEL", type: "string", value: "info", display: "info", set_here: true, can_override: true, from: { kind: "level", level: "project" }, chain: [], why: "" },
    ] } as never);
    show("secrets");
    const list = await screen.findByTestId("secrets");
    expect(within(list).getByText("vault:kv/shop#db")).toBeInTheDocument();
    expect(within(list).queryByText("LOG_LEVEL")).toBeNull();
    expect(document.body.textContent).not.toContain("SHOULD-NEVER-SHOW");
  });
  it("compares two environments' configuration", async () => {
    vi.mocked(variablesApi.project).mockImplementation(async (_n, e) => ({ rule: "", level: "project", words: {}, variables: [
      { name: "REPLICAS", type: "number", value: 1, display: e === "dev" ? "1" : "4", set_here: true, can_override: true, from: { kind: "level" }, chain: [], why: "" },
      { name: "SAME", type: "string", value: "x", display: "x", set_here: true, can_override: true, from: { kind: "level" }, chain: [], why: "" },
    ] }) as never);
    show("configuration");
    const t = await screen.findByTestId("compare");
    expect(within(t).getByText("REPLICAS")).toBeInTheDocument();
    expect(within(t).queryByText("SAME")).toBeNull();
    expect(within(t).getByText("4")).toBeInTheDocument();
  });
  it("shows what the person may do in each environment on the Access tab", async () => {
    show("access", access(), (r) => (r === "run_prod" ? access({ production: true, shell: false }) : access({ shell: true, shell_read_only: true })));
    const t = await screen.findByTestId("access");
    await waitFor(() => expect(within(t).getByText("watch only")).toBeInTheDocument());
    expect(within(t).getByText("production")).toBeInTheDocument();
  });
});
