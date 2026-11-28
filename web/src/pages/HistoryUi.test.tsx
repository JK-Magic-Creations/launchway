import { render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, describe, expect, it, vi } from "vitest";
import type { Me } from "../api";
import { MeContext } from "../auth";
import { ArchivedRunPage } from "./ArchivedRun";
import { AuditPage } from "./Audit";
import { HistorySettingsPage } from "./HistorySettings";
import { LogSearchPage } from "./LogSearch";
import { ConnectionsPage } from "./Connections";
import { ProjectOutsidePage } from "./ProjectOutside";
import { resetHostKinds } from "../hostKinds";
import { expectAccessible } from "../test/axe";

type Handler = (method: string, url: string, body: unknown) => { status?: number; body?: unknown; text?: string };
const calls: { method: string; url: string; body: unknown }[] = [];
function serve(h: Handler) {
  resetHostKinds();
  calls.length = 0;
  vi.stubGlobal("fetch", vi.fn(async (url: string, init?: RequestInit) => {
    const method = init?.method ?? "GET";
    const body = init?.body ? JSON.parse(String(init.body)) : undefined;
    calls.push({ method, url, body });
    const r = h(method, url, body);
    return new Response(r.text ?? JSON.stringify(r.body ?? {}), { status: r.status ?? 200, headers: { "Content-Type": "application/json" } });
  }));
}
afterEach(() => vi.unstubAllGlobals());
const me = (admin: boolean) => ({ user: "root", admin, roles: {}, groups: [] }) as unknown as Me;
const as = (admin: boolean, ui: React.ReactNode) => render(<MeContext.Provider value={me(admin)}>{ui}</MeContext.Provider>);

const policy = { run_days: 90, archive: "auto", archive_active: true, audit_days: 400, pruning: false, overrides: [] };
const preview = { pruning: false, sorties: { count: 12, would_archive: true, examined: 12, at_least: false, run_days: 90 }, audit: { count: 3, audit_days: 400 } };

describe("history settings", () => {
  it("turns pruning on only after the dry run has been read", async () => {
    let on = false;
    serve((m, u, b) => {
      if (u.endsWith("/history/policy") && m === "PUT") { on = (b as { pruning?: boolean }).pruning ?? on; return { body: { ...policy, pruning: on } }; }
      if (u.endsWith("/history/policy")) return { body: { ...policy, pruning: on } };
      if (u.endsWith("/history/preview")) return { body: preview };
      return { body: {} };
    });
    const { container } = as(true, <HistorySettingsPage />);
    const turnOn = await screen.findByRole("button", { name: "Turn pruning on" });
    expect(turnOn).toBeDisabled();
    await userEvent.click(screen.getByRole("button", { name: "Show what pruning would remove" }));
    expect(await screen.findByText("12")).toBeInTheDocument();
    expect(screen.getByText(/Nothing was removed by looking/)).toBeInTheDocument();
    await userEvent.click(screen.getByRole("button", { name: "Turn pruning on" }));
    await waitFor(() => expect(calls.some((c) => c.method === "PUT" && JSON.stringify(c.body) === '{"pruning":true}')).toBe(true));
    expect(await screen.findByRole("button", { name: "Turn pruning off" })).toBeInTheDocument();
    await expectAccessible(container, { name: "history settings" });
  });
  it("saves the retention days", async () => {
    serve((m) => ({ body: m === "PUT" ? { ...policy, run_days: 30 } : policy }));
    as(true, <HistorySettingsPage />);
    const days = await screen.findByLabelText(/Keep a finished/);
    await userEvent.clear(days);
    await userEvent.type(days, "30");
    await userEvent.click(screen.getByRole("button", { name: "Save retention" }));
    await waitFor(() => expect(calls.some((c) => c.method === "PUT" && (c.body as { run_days: number }).run_days === 30)).toBe(true));
  });
  it("is for admins only", () => {
    serve(() => ({ body: policy }));
    as(false, <HistorySettingsPage />);
    expect(screen.getByText(/Only admins/)).toBeInTheDocument();
    expect(calls.length).toBe(0);
  });
});

describe("log search", () => {
  it("streams matches, and says when it stopped at a limit", async () => {
    serve((_m, u) => {
      expect(u).toContain("/api/v1/log-search?");
      expect(u).toContain("q=timeout");
      return { text: [{ hit: { run: "run_1", project: "shop", number: 4, step: "test", attempt: 1, seq: 7, at: 1, stream: "stdout", text: "connection timeout" } }, { done: { runs_searched: 50, matches: 1, truncated: true } }].map((x) => JSON.stringify(x)).join("\n") + "\n" };
    });
    history.replaceState(null, "", "/activity/search?q=timeout");
    render(<LogSearchPage />);
    expect(await screen.findByText("connection timeout")).toBeInTheDocument();
    expect(screen.getByText("shop #4").closest("a")?.getAttribute("href")).toBe("/runs/run_1?step=test");
    expect(await screen.findByText(/stopped at a limit/)).toBeInTheDocument();
    history.replaceState(null, "", "/");
  });
});

describe("an archived flight", () => {
  it("opens read-only from its bundle and reads a step's log on request", async () => {
    const index = { run_id: "run_1", project: "shop", number: 4, status: "failed", created_at: 1, started_at: 1, finished_at: 2, bundle_digest: "ab".repeat(32), bundle_bytes: 2048, archived_at: 3, actor: "ana", branch: "main" };
    serve((_m, u) => {
      if (u.includes("/logs")) return { body: { attempt: 1, lines: [{ seq: 1, at: 1, stream: "stdout", text: "boom" }] } };
      return { body: { index, run: { step_list: [{ id: "test", status: "failed" }] }, events: [], decisions: [], tests: [], audit: [], log_lines: { test: { "1": 4 } } } };
    });
    const { container } = render(<ArchivedRunPage id="run_1" />);
    expect((await screen.findAllByText("Archived")).length).toBeGreaterThan(0);
    expect(screen.getByRole("link", { name: /Download the bundle/ }).getAttribute("href")).toContain("/api/v1/archive/run_1/bundle?raw=1");
    expect(screen.queryByRole("button", { name: /Re-run|Resume|Cancel/ })).toBeNull();
    await userEvent.click(screen.getByRole("button", { name: "Show the log of test" }));
    expect(await screen.findByLabelText("Log of test")).toHaveTextContent("boom");
    await expectAccessible(container, { name: "archived flight" });
  });
});

describe("the logbook", () => {
  it("verifies the chain and shows its head, and links the export", async () => {
    serve((_m, u) => {
      if (u.includes("/audit/verify")) return { body: { ok: true, entries: 10, chained: 10, pending: 0, head: { id: 10, hash: "deadbeef" } } };
      if (u.includes("/history/policy")) return { body: policy };
      return { body: { entries: [], next_before: 0 } };
    });
    as(true, <AuditPage />);
    await userEvent.click(await screen.findByRole("button", { name: "Verify the chain" }));
    expect(await screen.findByText("The chain holds")).toBeInTheDocument();
    expect(screen.getByText("deadbeef")).toBeInTheDocument();
    expect(screen.getByRole("link", { name: "Export as NDJSON" }).getAttribute("href")).toContain("/api/v1/audit/export");
  });
  it("says where the chain breaks", async () => {
    serve((_m, u) => (u.includes("/audit/verify") ? { body: { ok: false, entries: 10, chained: 10, pending: 0, break: { id: 4, reason: "hash does not follow" } } } : u.includes("/history/policy") ? { body: policy } : { body: { entries: [], next_before: 0 } }));
    as(true, <AuditPage />);
    await userEvent.click(await screen.findByRole("button", { name: "Verify the chain" }));
    expect(await screen.findByText("The chain is broken")).toBeInTheDocument();
    expect(screen.getByText(/hash does not follow/)).toBeInTheDocument();
  });
});

describe("webhook status", () => {
  const flight = { project: "shop", connection: "gh", repository: "acme/shop", report_statuses: true, report_comment: true, webhook_url: "https://x/hook",
    webhook: { state: "polling", mode: "polling", reason: "the token may not administer webhooks", connection: "gh", repository: "acme/shop" } };
  it("says why a repository is polled, and makes the webhook again or re-keys it", async () => {
    serve((m, u) => (u.endsWith("/outside-host-matrix") ? { body: { features: [], kinds: [] } } : u.endsWith("/outside/webhook") && m === "POST" ? { body: { ...flight.webhook, state: "waiting", mode: "polling" } } : u.includes("/projects/shop/outside") ? { body: flight } : { body: [] }));
    as(true, <ProjectOutsidePage name="shop" />);
    expect(await screen.findByText(/the token may not administer webhooks/)).toBeInTheDocument();
    expect(screen.getByText("Polling")).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Re-key (new secret)" })).toBeDisabled();
    await userEvent.click(screen.getByRole("button", { name: "Try to make the webhook" }));
    await waitFor(() => expect(calls.some((c) => c.method === "POST" && c.url.endsWith("/outside/webhook") && JSON.stringify(c.body) === '{"rekey":false}')).toBe(true));
  });
  it("lists the webhooks of a connection with their status", async () => {
    serve((_m, u) => (u.endsWith("/webhooks") ? { body: { items: [{ state: "active", mode: "webhook", repository: "acme/shop" }, { state: "orphan", mode: "polling", repository: "acme/old" }] } }
      : { body: { items: [{ name: "gh", kind: "github", credential: "env:T", auth_kind: "token", enabled: true }] } }));
    render(<ConnectionsPage />);
    await userEvent.click(await screen.findByRole("button", { name: "Show the webhooks" }));
    expect(await screen.findByText("Webhook working")).toBeInTheDocument();
    expect(screen.getByText("Left on the host")).toBeInTheDocument();
  });
});
