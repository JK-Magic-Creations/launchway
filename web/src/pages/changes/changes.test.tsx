import { render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { App } from "../../App";
import { installServer } from "../../test/mockApi";
import { projectFixtures } from "../../test/projectFixtures";
import { me } from "../../test/fixtures";

// The change pages, the incident pages and the Business applications page, over the mock server.
let calls: { method: string; path: string; body?: unknown }[] = [];
const json = (v: unknown, status = 200) => new Response(JSON.stringify(v), { status, headers: { "Content-Type": "application/json" } });
const NOW = 1794646800000;
const change = (over: Record<string, unknown> = {}) => ({ id: "chg_1", provider: "builtin", project: "payments", repository: "pay-api", environment: "production", tier: "production", version: "1.2.0", previous_version: "1.1.0",
  commit: "0123456789abcdef", branch: "main", summary: "Launch pay-api 1.2.0 to production", why: "Round the totals", type: "normal", mode: "required", receipt: false, state: "awaiting_clearance",
  risk_score: 50, risk_level: "medium", risk_reasons: [{ rule: "Tests failed or missing", weight: 40, why: "change.tests != passed" }], starter: "ann", authors: ["ann", "zed@x.test"],
  evidence: { facts: { files_changed: 3, tests: "none", known_range: true }, steps: [{ step: "build", status: "succeeded" }], unmapped_authors: ["zed@x.test"] }, needed: 1,
  source: "launch", created_at: NOW, run_id: "run_1", run_number: 4, ...over });
const incident = (over: Record<string, unknown> = {}) => ({ id: "inc_1", title: "Checkout returns 500", severity: "P1", state: "open", draft: false, source: "manual", repository: "pay-api", project: "payments", environment: "production", opened_at: NOW, ...over });

function serve(extra: Record<string, unknown> = {}, handle: (method: string, path: string, body: unknown) => Response | undefined = () => undefined) {
  installServer({ ...projectFixtures(), ...extra }, me({ admin: true }));
  const base = globalThis.fetch;
  calls = [];
  vi.stubGlobal("fetch", vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
    const method = init?.method ?? "GET";
    const body = init?.body ? JSON.parse(String(init.body)) : undefined;
    calls.push({ method, path: String(input), body });
    return handle(method, String(input).split("?")[0], body) ?? base(input, init);
  }));
}
async function open(path: string) {
  history.replaceState(null, "", path);
  render(<App />);
  await waitFor(() => screen.getByRole("main"), { timeout: 8000 });
}
beforeEach(() => { HTMLCanvasElement.prototype.getContext = (() => null) as never; try { localStorage.clear(); } catch { /* none */ } });
afterEach(() => { vi.unstubAllGlobals(); });

describe("the change pages", () => {
  it("lists changes with their state and risk, and the calendar draws the windows and freezes", async () => {
    serve({ "/api/v1/changes": [change(), change({ id: "chg_2", state: "closed_success", receipt: true, summary: "Launch web 9.0.0 to production" })],
      "/api/v1/change-calendar": { from: NOW, to: NOW + 1, environments: [{ name: "production", tier: "production", change: "required", window: { words: "mon, tue, 09:00 to 16:00 UTC" }, hold: { kind: "freeze", why: "a freeze on production" } }],
        freezes: [{ id: "frz_1", environment: "production", starts_at: NOW, ends_at: NOW + 86400000, reason: "Holiday freeze" }], changes: [change()] } });
    await open("/changes/records");
    const row = (await screen.findByRole("link", { name: "Launch pay-api 1.2.0 to production" }, { timeout: 6000 })).closest("li") as HTMLElement;
    expect(within(row).getByText("awaiting clearance")).toBeInTheDocument();
    expect(within(row).getByText("medium risk 50")).toBeInTheDocument();
    expect(screen.getByText("receipt")).toBeInTheDocument();
    await userEvent.click(screen.getByRole("link", { name: "Calendar" }));
    expect(await screen.findByText("Holiday freeze", {}, { timeout: 6000 })).toBeInTheDocument();
    expect(screen.getByText(/held now: a freeze on production/)).toBeInTheDocument();
    expect(screen.getByText(/open mon, tue, 09:00 to 16:00 UTC/)).toBeInTheDocument();
  });

  it("shows one change with why its risk is what it is, who made it, and Clearance buttons that call the approval routes", async () => {
    serve({ "/api/v1/changes/chg_1": { change: change(), events: [{ seq: 1, at: NOW, kind: "assessed", actor: "ann", detail: "normal change" }], approvals: [], open: true, needs_review: false } },
      (method, path) => (method === "POST" && path.startsWith("/api/v1/changes/chg_1/") ? json({ done: true }) : undefined));
    await open("/changes/chg_1");
    expect(await screen.findByText("Why this risk", {}, { timeout: 6000 })).toBeInTheDocument();
    expect(screen.getByText("Tests failed or missing")).toBeInTheDocument();
    expect(screen.getAllByText(/zed@x.test/).length).toBeGreaterThan(0);
    expect(screen.getByText("not known as people")).toBeInTheDocument();
    await userEvent.type(screen.getByLabelText("Comment"), "checked");
    await userEvent.click(screen.getByRole("button", { name: "Approve" }));
    await waitFor(() => expect(calls.some((c) => c.method === "POST" && c.path === "/api/v1/changes/chg_1/approve" && (c.body as { comment: string }).comment === "checked")).toBe(true));
  });
});

describe("the incident pages", () => {
  it("lists drafts apart from open incidents", async () => {
    serve({ "/api/v1/incidents": [incident(), incident({ id: "inc_2", title: "Verification failed", draft: true, source: "verification" })] });
    await open("/incidents");
    expect(await screen.findByRole("link", { name: "Checkout returns 500" }, { timeout: 6000 })).toBeInTheDocument();
    expect(screen.getByText("draft")).toBeInTheDocument();
  });

  it("offers the likely cause and a rollback that waits for a second tap", async () => {
    serve({ "/api/v1/incidents/inc_1": { incident: incident(), events: [], causes: [{ change_id: "chg_1", score: 90, strong: true, reason: "launched 10m0s before it opened", state: "suggested" }],
      rollback: { available: true, change: "chg_1", environment: "production", from_version: "1.2.0", to_version: "1.1.0", risk: "production goes back to 1.1.0" } } },
      (method, path) => (method === "POST" && path.startsWith("/api/v1/incidents/inc_1/") ? json({ ok: true }) : undefined));
    await open("/incidents/inc_1");
    expect(await screen.findByText("likely cause", {}, { timeout: 6000 })).toBeInTheDocument();
    await userEvent.click(screen.getByRole("button", { name: "Confirm as the cause" }));
    await waitFor(() => expect(calls.some((c) => c.path === "/api/v1/incidents/inc_1/link" && (c.body as { change: string }).change === "chg_1")).toBe(true));
    await userEvent.click(screen.getByRole("button", { name: "Roll back…" }));
    expect(calls.some((c) => c.path.endsWith("/rollback"))).toBe(false); // one tap asks; nothing is rolled back yet
    await userEvent.click(screen.getByRole("button", { name: "Roll back to 1.1.0" }));
    await waitFor(() => expect(calls.some((c) => c.path === "/api/v1/incidents/inc_1/rollback")).toBe(true));
  });
});

describe("Business applications", () => {
  it("counts each application's Projects, change failures and open incidents", async () => {
    serve({ "/api/v1/changes": [change({ state: "closed_failed", created_at: Date.now() - 1000 }), change({ id: "chg_9", state: "closed_success", created_at: Date.now() - 2000 })],
      "/api/v1/incidents": [incident()] });
    await open("/units/business-applications");
    const row = (await screen.findByText("Card Payments", {}, { timeout: 6000 })).closest("li") as HTMLElement;
    expect(within(row).getByRole("link", { name: "Payments API" })).toBeInTheDocument();
    expect(within(row).getByText("2 changes")).toBeInTheDocument();
    expect(within(row).getByText("50% failed or rolled back")).toBeInTheDocument();
    expect(within(row).getByText("1 open incident")).toBeInTheDocument();
  });
});
