import { render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { App } from "../../App";
import { installServer } from "../../test/mockApi";
import { projectFixtures } from "../../test/projectFixtures";
import { me } from "../../test/fixtures";

// The Projects list and a Project's page of cards, drawn whole over the mock server.
let calls: { method: string; path: string; body?: unknown }[] = [];
const json = (v: unknown, status = 200) => new Response(JSON.stringify(v), { status, headers: { "Content-Type": "application/json" } });

function serve(overrides: Record<string, unknown> = {}, extra: (method: string, path: string, body: unknown) => Response | undefined = () => undefined, who = me({ admin: true })) {
  installServer({ ...projectFixtures(), ...overrides }, who);
  const base = globalThis.fetch;
  calls = [];
  vi.stubGlobal("fetch", vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
    const method = init?.method ?? "GET";
    const body = init?.body ? JSON.parse(String(init.body)) : undefined;
    calls.push({ method, path: String(input), body });
    return extra(method, String(input).split("?")[0], body) ?? base(input, init);
  }));
}
async function open(path: string) {
  history.replaceState(null, "", path);
  render(<App />);
  await waitFor(() => screen.getByRole("main"), { timeout: 8000 });
}
beforeEach(() => { HTMLCanvasElement.prototype.getContext = (() => null) as never; try { localStorage.clear(); } catch { /* none */ } });
afterEach(() => { vi.unstubAllGlobals(); });

describe("the Projects list", () => {
  it("shows each application service with its owner, health and PCI tag, and counts the tabs", async () => {
    serve();
    await open("/units");
    const row = (await screen.findByRole("link", { name: "Payments API" })).closest("li") as HTMLElement;
    expect(within(row).getByText("PCI scope")).toBeInTheDocument();
    expect(within(row).getByText("ada")).toBeInTheDocument();
    expect(within(row).getByText("Failing")).toBeInTheDocument();
    expect(screen.getByRole("tab", { name: "All 3" })).toBeInTheDocument();
    expect(screen.getByRole("tab", { name: "Mine 1" })).toBeInTheDocument();
    expect(screen.getByRole("tab", { name: "PCI scope 1" })).toBeInTheDocument();
    expect(screen.getByText(/Showing 1 to 3 of 3/)).toBeInTheDocument();
  });

  it("filters by tab and by business application, keeping both in the address", async () => {
    serve();
    await open("/units");
    await userEvent.click(await screen.findByRole("tab", { name: "PCI scope 1" }));
    expect(location.search).toBe("?tab=pci");
    expect(screen.queryByRole("link", { name: "Storefront" })).not.toBeInTheDocument();
    await userEvent.click(screen.getByRole("tab", { name: "All 3" }));
    await userEvent.selectOptions(screen.getByLabelText("Business application"), "Web");
    expect(location.search).toContain("app=Web");
    expect(screen.getByRole("link", { name: "Storefront" })).toBeInTheDocument();
    expect(screen.queryByRole("link", { name: "Payments API" })).not.toBeInTheDocument();
  });

  it("sorts by name and keeps a star in this browser", async () => {
    serve();
    await open("/units?sort=name");
    await screen.findByRole("link", { name: "Payments API" });
    const names = screen.getAllByRole("link").filter((a) => a.closest(".pj-row")).map((a) => a.textContent);
    expect(names).toEqual(["Loyalty", "Payments API", "Storefront"]);
    await userEvent.click(screen.getByRole("button", { name: "Star Storefront" }));
    await userEvent.click(screen.getByRole("tab", { name: "Starred 1" }));
    expect(screen.getAllByRole("link").filter((a) => a.closest(".pj-row")).map((a) => a.textContent)).toEqual(["Storefront"]);
  });

  it("makes a Project in the built-in inventory with a name and an owner", async () => {
    serve({}, (m, p) => (m === "POST" && p === "/api/v1/units" ? json({ name: "ops" }, 201) : m === "PUT" && p === "/api/v1/units/ops/service" ? json({}) : undefined));
    await open("/units");
    await userEvent.click(await screen.findByRole("button", { name: /New (unit|squadron|team|project)/i }));
    await userEvent.type(await screen.findByLabelText("Name"), "ops");
    await userEvent.type(screen.getByLabelText(/^Owner/), "ada");
    await userEvent.click(screen.getByRole("button", { name: /Create/i }));
    await waitFor(() => expect(location.pathname).toBe("/units/ops"));
    expect(calls.find((c) => c.method === "PUT")?.body).toMatchObject({ owner: "ada" });
  });

  it("makes a Project from an application service in the CMDB, and will not offer one already bound", async () => {
    serve({ "/api/v1/inventory": { ...(projectFixtures()["/api/v1/inventory"] as object), connection: { provider: "servicenow", last_synced_at: Date.now() - 120000, has_secret: true } } },
      (m, p) => (m === "POST" && p === "/api/v1/inventory/import" ? json({ project: "payments-console" }, 201) : undefined));
    await open("/units");
    expect(await screen.findByText(/servicenow is in charge of the inventory, last synced 2m ago/)).toBeInTheDocument();
    await userEvent.click(screen.getByRole("button", { name: /New (unit|squadron|team|project)/i }));
    const bound = await screen.findByRole("radio", { name: /Payments API/ });
    expect(bound).toBeDisabled();
    await userEvent.click(await screen.findByRole("radio", { name: /Payments Console/ }));
    await userEvent.click(screen.getByRole("button", { name: /Create/i }));
    await waitFor(() => expect(calls.find((c) => c.path === "/api/v1/inventory/import")?.body).toEqual({ cmdb_id: "APM0004230" }));
  });

  it("connects a CMDB: the credentials go once, and the sync says what it left alone", async () => {
    serve({}, (m, p) => m === "PUT" && p === "/api/v1/inventory/connection" ? json({ provider: "servicenow", has_secret: true, last_synced_at: 0 })
      : m === "POST" && p === "/api/v1/inventory/sync" ? json({ provider: "servicenow", services: 3, available: 1, components: 8, created: 2, pushed: 1, conflicts: 1 }) : undefined);
    await open("/units");
    await userEvent.click(await screen.findByRole("button", { name: "Connect a CMDB" }));
    await userEvent.click(await screen.findByRole("radio", { name: /ServiceNow CMDB/ }));
    await userEvent.type(screen.getByLabelText("Instance address"), "https://acme.service-now.com");
    await userEvent.type(screen.getByLabelText("User name"), "svc-launchway");
    await userEvent.type(screen.getByLabelText("Password"), "pw-typed-in-the-test");
    await userEvent.click(screen.getByRole("button", { name: "Save and sync now" }));
    expect(await screen.findByText(/1 differences left alone/)).toBeInTheDocument();
    const put = calls.find((c) => c.method === "PUT")?.body as { provider: string; config: { instance: string }; secret: { username: string; password: string } };
    expect(put.provider).toBe("servicenow");
    expect(put.config.instance).toBe("https://acme.service-now.com");
    expect(put.secret.username).toBe("svc-launchway");
    expect(screen.getByLabelText("Password")).toHaveValue("");
  });

  it("hides the buttons from a person who may not, and says why", async () => {
    serve({ "/api/v1/inventory": { ...(projectFixtures()["/api/v1/inventory"] as object), may_manage: false, why: "Only administrators make these." } }, undefined, me({ admin: false }));
    await open("/units");
    expect(await screen.findByText("Only administrators make these.")).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "Connect a CMDB" })).not.toBeInTheDocument();
  });
});

describe("a Project's page", () => {
  it("shows its facts, the components with their CMDB ids, and what is launched where", async () => {
    serve();
    await open("/units/payments");
    expect(await screen.findByRole("heading", { level: 1, name: "Payments API" })).toBeInTheDocument();
    expect(screen.getByText("payments-oncall")).toBeInTheDocument();
    expect(screen.getByText("APM0004211")).toBeInTheDocument();
    const matrix = screen.getByRole("region", { name: /^Launches by (environment|Airfield)/ });
    expect(within(matrix).getByText("v2.4.1")).toBeInTheDocument();
    expect(within(matrix).getByText("not allowed")).toBeInTheDocument();
    expect(within(matrix).getByRole("rowheader", { name: /card-sdk/ })).toHaveTextContent("shared");
    expect(screen.getByText("shared with storefront")).toBeInTheDocument();
    expect(screen.getByText("CI CI-01")).toBeInTheDocument();
    expect(screen.getByText("PCI scope")).toBeInTheDocument();
    expect(screen.getByText(/INC0098812/)).toBeInTheDocument();
    expect(screen.getByText("100% of 1 linked changes")).toBeInTheDocument();
    expect(screen.getByText("Deploy frequency")).toBeInTheDocument();
    expect(screen.getByText("9")).toBeInTheDocument();
  });

  it("opens the Squadron's own settings from the Settings button", async () => {
    serve();
    await open("/units/payments");
    await screen.findByRole("heading", { level: 1, name: "Payments API" });
    expect(within(screen.getByRole("main")).getByRole("link", { name: "Settings" })).toHaveAttribute("href", "/units/payments/settings");
  });

  it("assigns suggested components, with the reason, and adds a rule that keeps assigning", async () => {
    serve({}, (m, p) => (m === "POST" && p === "/api/v1/inventory/components/cmp_new/assign" ? json({}) : m === "POST" && p === "/api/v1/inventory/rules" ? json({ rule: { id: "rul_2", kind: "cmdb", pattern: "APM0004211", project: "payments" } }, 201) : undefined));
    await open("/units/payments");
    await userEvent.click(await screen.findByRole("button", { name: "Assign repositories and pipelines" }));
    const box = await screen.findByRole("list", { name: /^Repositories under no / });
    const items = within(box).getAllByRole("listitem");
    expect(items[0]).toHaveTextContent("payments-webhooks");
    expect(items[0]).toHaveTextContent("Suggested: the repository's service file names this application service");
    await userEvent.click(within(items[0]).getByRole("checkbox"));
    await userEvent.click(screen.getByRole("button", { name: "Assign 1 component" }));
    await waitFor(() => expect(calls.find((c) => c.path === "/api/v1/inventory/components/cmp_new/assign")?.body).toEqual({ project: "payments", home: false }));
  });

  it("shows what a file proposed as waiting for confirmation, and confirms or refuses it", async () => {
    serve({}, (m, p) => (m === "POST" && (p === "/api/v1/inventory/components/cmp_evil/confirm" || p === "/api/v1/inventory/components/cmp_evil/unassign") ? json({}) : undefined));
    await open("/units/payments");
    await userEvent.click(await screen.findByRole("button", { name: "Assign repositories and pipelines" }));
    const box = await screen.findByRole("list", { name: "Waiting for confirmation" });
    expect(within(box).getByText("evil-repo")).toBeInTheDocument();
    expect(within(box).getByText(/proposed by its file/)).toBeInTheDocument();
    await userEvent.click(within(box).getByRole("button", { name: "Confirm" }));
    await waitFor(() => expect(calls.find((c) => c.path === "/api/v1/inventory/components/cmp_evil/confirm")?.body).toEqual({ project: "payments" }));
    expect(screen.queryByRole("list", { name: "Waiting for confirmation" })).not.toBeInTheDocument();
  });

  it("leaves the PCI flag to an administrator", async () => {
    serve({ "/api/v1/units/payments/inventory": { ...(projectFixtures()["/api/v1/units/payments/inventory"] as object), may_edit: true, may_manage: false } }, undefined, me({ admin: false }));
    await open("/units/payments");
    await userEvent.click(await screen.findByRole("button", { name: "Edit facts" }));
    expect(await screen.findByRole("checkbox", { name: /In PCI scope/ })).toBeDisabled();
  });

  it("adds a rule from the dialog, with the application service id ready to use", async () => {
    serve({}, (m, p) => (m === "POST" && p === "/api/v1/inventory/rules" ? json({ rule: { id: "rul_2", kind: "cmdb", pattern: "APM0004211", project: "payments" } }, 201) : undefined));
    await open("/units/payments");
    await userEvent.click(await screen.findByRole("button", { name: "Assign repositories and pipelines" }));
    await userEvent.click(await screen.findByRole("tab", { name: /^Rules/ }));
    expect(screen.getByLabelText("Pattern")).toHaveValue("APM0004211");
    await userEvent.click(screen.getByRole("button", { name: "Add the rule" }));
    await waitFor(() => expect(calls.find((c) => c.method === "POST")?.body).toEqual({ kind: "cmdb", pattern: "APM0004211", project: "payments" }));
  });

  it("sets where a component may launch", async () => {
    serve({}, (m, p) => (m === "PUT" && p === "/api/v1/inventory/components/cmp_sdk" ? json({}) : undefined));
    await open("/units/payments");
    const row = (await screen.findByRole("rowheader", { name: /card-sdk/ })).closest("tr") as HTMLElement;
    await userEvent.click(within(row).getByRole("button", { name: "Where it may launch" }));
    await userEvent.click(await screen.findByRole("checkbox", { name: "staging" }));
    await userEvent.click(screen.getByRole("button", { name: "Save" }));
    await waitFor(() => expect(calls.find((c) => c.method === "PUT")?.body).toEqual({ allowed_environments: ["staging"] }));
  });

  it("offers the evidence pack for the period, as a download", async () => {
    serve();
    await open("/units/payments");
    const link = await screen.findByRole("link", { name: /Export evidence pack of payments as a zip/ });
    expect(link.getAttribute("href")).toMatch(/^\/api\/v1\/units\/payments\/evidence\?format=zip&from=\d{4}-\d\d-\d\d&to=\d{4}-\d\d-\d\d$|^\/api\/v1\/units\/payments\/evidence\?from=.*&to=.*&format=zip$/);
  });

  it("gives the reason, and no buttons, to a person who may not edit", async () => {
    serve({ "/api/v1/units/payments/inventory": { ...(projectFixtures()["/api/v1/units/payments/inventory"] as object), may_edit: false, may_manage: false, why: "Only an administrator or the owner may change this." } }, undefined, me({ admin: false }));
    await open("/units/payments");
    expect(await screen.findByText("Only an administrator or the owner may change this.")).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "Assign repositories and pipelines" })).not.toBeInTheDocument();
    expect(screen.queryByRole("link", { name: /Export evidence pack/ })).not.toBeInTheDocument();
  });

  it("says plainly that a Project does not exist", async () => {
    serve({}, (_m, p) => (p === "/api/v1/units/ghost/inventory" ? json({ error: "There is no Project called ghost." }, 404) : undefined));
    await open("/units/ghost");
    expect(await screen.findByText(/There is no .* called ghost/)).toBeInTheDocument();
  });
});
