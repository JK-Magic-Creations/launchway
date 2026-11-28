import { cleanup, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { MeContext } from "../auth";
import { me } from "../test/fixtures";
import { RepoListPage } from "./RepoList";
import type { RepoRow } from "../repoListApi";

const row = (o: Partial<RepoRow>): RepoRow => ({ host: "Launchway", history: [], running: 0, needs: 0, open_pulls: 0, updated_at: Date.now() - 3600000, mine: false, starred: false, ...o });
const ROWS: RepoRow[] = [
  row({ name: "payments-api", path: "acme/payments-api", project: "pay", project_name: "Payments API", language: "Go", open_pulls: 3, last: { id: "r1", number: 212, status: "succeeded", created_at: 1 }, mine: true }),
  row({ name: "ledger-worker", project: "pay", project_name: "Payments API", host: "git.example.com", last: { id: "r2", number: 57, status: "failed", created_at: 1 } }),
  row({ name: "storefront", project: "shop", project_name: "Storefront", host: "git.example.com", language: "TypeScript", running: 1, last: { id: "r3", number: 9, status: "running", created_at: 1 } }),
  row({ path: "demo/scratch" }),
];
const calls: { url: string; method: string; body?: string }[] = [];

beforeEach(() => {
  calls.length = 0;
  vi.stubGlobal("fetch", vi.fn(async (url: string, init?: RequestInit) => {
    const u = new URL(url, "http://x");
    calls.push({ url: u.pathname, method: init?.method ?? "GET", body: init?.body as string | undefined });
    const j = (v: unknown) => new Response(JSON.stringify(v), { status: 200, headers: { "Content-Type": "application/json" } });
    if (u.pathname === "/api/v1/repository-list") return j({ items: ROWS });
    if (u.pathname === "/api/v1/repositories") return j({ items: [] });
    if (u.pathname === "/api/v1/me/favorites") return j({ favorites: [] });
    return j({});
  }));
});
afterEach(() => { cleanup(); vi.unstubAllGlobals(); });

const mount = (unit?: string) => render(<MeContext.Provider value={me()}><RepoListPage unit={unit} /></MeContext.Provider>);

describe("the Repositories list, from the sidebar", () => {
  it("lists every repository with its project, last Flight and status, and the tabs of the sidebar way in", async () => {
    history.replaceState(null, "", "/repositories");
    mount();
    const list = await screen.findByRole("table", { name: "Repositories" });
    expect(within(list).getByRole("link", { name: "payments-api" })).toHaveAttribute("href", "/repositories/acme/payments-api");
    expect(within(list).getByRole("link", { name: "ledger-worker" })).toHaveAttribute("href", "/projects/ledger-worker");
    expect(within(list).getByText("Needs a look")).toBeTruthy();
    expect(within(list).getByText("Building")).toBeTruthy();
    expect(within(list).getByText("Not connected")).toBeTruthy();
    expect(screen.getAllByRole("tab").map((t) => t.textContent)).toEqual(["All", "Mine", "Starred", "Last visited", "Unassigned"]);
    expect(screen.getByRole("status", { name: "" }).textContent).toContain("4 repositories");
  });
  it("filters by host and by the tab, and keeps the choice in the address", async () => {
    history.replaceState(null, "", "/repositories");
    mount();
    await screen.findByRole("table", { name: "Repositories" });
    fireEvent.change(screen.getByLabelText("Host"), { target: { value: "git.example.com" } });
    await waitFor(() => expect(screen.queryByRole("link", { name: "payments-api" })).toBeNull());
    expect(location.search).toContain("host=git.example.com");
    fireEvent.click(screen.getByRole("tab", { name: "Unassigned" }));
    await waitFor(() => expect(screen.queryByRole("link", { name: "ledger-worker" })).toBeNull());
  });
  it("sorts failing ones first", async () => {
    history.replaceState(null, "", "/repositories");
    mount();
    await screen.findByRole("table", { name: "Repositories" });
    fireEvent.change(screen.getByLabelText("Sort"), { target: { value: "failing" } });
    await waitFor(() => expect(within(screen.getByRole("table")).getAllByRole("link")[0]).toHaveTextContent("ledger-worker"));
  });
  it("follows a repository with a star", async () => {
    history.replaceState(null, "", "/repositories");
    mount();
    fireEvent.click(await screen.findByRole("button", { name: "Follow payments-api" }));
    await waitFor(() => expect(calls.find((c) => c.url === "/api/v1/me/favorites")?.body).toBe(JSON.stringify({ item: "repository:acme/payments-api", on: true })));
    expect(await screen.findByRole("button", { name: "Stop following payments-api" })).toBeTruthy();
  });
});

describe("the Repositories list, with the inventory", () => {
  it("shows the CMDB id and the Home here and Shared tabs, with shared ones marked", async () => {
    ROWS[0].cmdb_id = "APM0004211-01"; ROWS[0].home_project = "pay"; ROWS[0].projects = ["pay", "shop"];
    ROWS[2].home_project = "shop"; ROWS[2].projects = ["shop", "pay"];
    history.replaceState(null, "", "/units/pay/repositories");
    mount("pay");
    await screen.findByRole("table", { name: "Repositories" });
    expect(screen.getAllByRole("tab").map((t) => t.textContent)).toEqual(["All", "Home here", "Shared", "Failing"]);
    expect(screen.getByText(/CMDB APM0004211-01/)).toBeTruthy();
    expect(screen.getByText(/shared · home in shop/)).toBeTruthy();
    fireEvent.click(screen.getByRole("tab", { name: "Shared" }));
    await waitFor(() => expect(screen.queryByRole("link", { name: "payments-api" })).toBeNull());
    expect(screen.getByRole("link", { name: "storefront" })).toBeTruthy();
    expect(screen.getByRole("link", { name: "Assignment rules" })).toHaveAttribute("href", "/units/pay?assign=rules");
    delete ROWS[0].cmdb_id; delete ROWS[0].home_project; delete ROWS[0].projects; delete ROWS[2].home_project; delete ROWS[2].projects;
  });
});

describe("the Repositories list, from a project", () => {
  it("shows only that project's repositories, with the tabs of the project way in and the trail", async () => {
    history.replaceState(null, "", "/units/pay/repositories");
    mount("pay");
    const list = await screen.findByRole("table", { name: "Repositories" });
    expect(within(list).getByRole("link", { name: "payments-api" })).toBeTruthy();
    expect(within(list).queryByRole("link", { name: "storefront" })).toBeNull();
    expect(screen.getAllByRole("tab").map((t) => t.textContent)).toEqual(["All", "Failing"]);
    expect(screen.getByRole("navigation", { name: "Trail" }).textContent).toMatch(/pay.*Repositories/);
    expect(screen.getByRole("columnheader", { name: "In this project" })).toBeTruthy();
    expect(screen.getByRole("link", { name: "Assign repositories" })).toHaveAttribute("href", "/units/pay/projects/new");
    fireEvent.click(screen.getByRole("tab", { name: "Failing" }));
    await waitFor(() => expect(screen.queryByRole("link", { name: "payments-api" })).toBeNull());
    expect(screen.getByRole("link", { name: "ledger-worker" })).toBeTruthy();
  });
});
