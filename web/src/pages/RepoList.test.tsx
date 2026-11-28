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
let inventory: unknown = {};
const calls: { url: string; method: string; body?: string }[] = [];

beforeEach(() => {
  calls.length = 0; inventory = {};
  vi.stubGlobal("fetch", vi.fn(async (url: string, init?: RequestInit) => {
    const u = new URL(url, "http://x");
    calls.push({ url: u.pathname, method: init?.method ?? "GET", body: init?.body as string | undefined });
    const j = (v: unknown) => new Response(JSON.stringify(v), { status: 200, headers: { "Content-Type": "application/json" } });
    if (u.pathname === "/api/v1/repository-list") return j({ items: ROWS });
    if (u.pathname === "/api/v1/inventory") return j(inventory);
    if (u.pathname === "/api/v1/repositories") return j({ items: [] });
    if (u.pathname === "/api/v1/me/favorites") return j({ favorites: [] });
    return j({});
  }));
});
afterEach(() => {
  cleanup(); vi.unstubAllGlobals();
  for (const r of ROWS) { delete r.cmdb_id; delete r.home_project; delete r.projects; }
});

const mount = (unit?: string) => render(<MeContext.Provider value={me()}><RepoListPage unit={unit} /></MeContext.Provider>);

describe("the Repositories list, from the sidebar", () => {
  it("lists every repository with its project, last Flight and status, and the tabs of the sidebar way in", async () => {
    history.replaceState(null, "", "/repositories");
    mount();
    const list = await screen.findByRole("table", { name: "Repositories" });
    expect(within(list).getByRole("link", { name: "payments-api" })).toHaveAttribute("href", "/repositories/acme/payments-api");
    expect(within(list).getByRole("link", { name: "ledger-worker" })).toHaveAttribute("href", "/projects/ledger-worker");
    expect(within(list).getAllByText("Failed").length).toBeGreaterThan(0);
    expect(within(list).getAllByText("Running").length).toBeGreaterThan(0);
    expect(within(list).getByText("Not connected")).toBeTruthy();
    expect(screen.getAllByRole("tab").map((t) => t.textContent)).toEqual(["All4", "Mine1", "Starred", "Last visited", "Unassigned1"]);
    expect(screen.getByText(/Showing 1 to 4 of 4 repositories/)).toBeTruthy();
  });
  it("filters by host and by the tab, and keeps the choice in the address", async () => {
    history.replaceState(null, "", "/repositories");
    mount();
    await screen.findByRole("table", { name: "Repositories" });
    fireEvent.change(screen.getByLabelText("Host"), { target: { value: "git.example.com" } });
    await waitFor(() => expect(screen.queryByRole("link", { name: "payments-api" })).toBeNull());
    expect(location.search).toContain("host=git.example.com");
    fireEvent.click(screen.getByRole("tab", { name: /Unassigned/ }));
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
    inventory = { projects: [], connection: { provider: "inventory" }, may_manage: false };
    ROWS[0].cmdb_id = "APM0004211-01"; ROWS[0].home_project = "pay"; ROWS[0].projects = ["pay", "shop"];
    ROWS[2].home_project = "shop"; ROWS[2].projects = ["shop", "pay"];
    history.replaceState(null, "", "/units/pay/repositories");
    mount("pay");
    await screen.findByRole("table", { name: "Repositories" });
    expect(screen.getAllByRole("tab").map((t) => t.textContent)).toEqual(["All3", "Home here2", "Shared1", "Failing1"]);
    expect(screen.getByText(/Inventory id APM0004211-01/)).toBeTruthy();
    expect(screen.getByText(/shared · home in shop/)).toBeTruthy();
    fireEvent.click(screen.getByRole("tab", { name: /Shared/ }));
    await waitFor(() => expect(screen.queryByRole("link", { name: "payments-api" })).toBeNull());
    expect(screen.getByRole("link", { name: "storefront" })).toBeTruthy();
    expect(screen.getByRole("link", { name: "Assign repositories" })).toHaveAttribute("href", "/units/pay?assign=repository");
    fireEvent.click(screen.getByRole("button", { name: "More actions" }));
    expect(screen.getByRole("menuitem", { name: "Assignment rules" })).toBeTruthy();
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
    expect(screen.getAllByRole("tab").map((t) => t.textContent)).toEqual(["All2", "Failing1"]);
    expect(screen.getByRole("navigation", { name: "Trail" }).textContent).toMatch(/pay.*Repositories/);
    expect(screen.getByRole("columnheader", { name: "In this project" })).toBeTruthy();
    expect(screen.getByRole("link", { name: "Assign repositories" })).toHaveAttribute("href", "/units/pay/projects/new");
    fireEvent.click(screen.getByRole("tab", { name: /Failing/ }));
    await waitFor(() => expect(screen.queryByRole("link", { name: "payments-api" })).toBeNull());
    expect(screen.getByRole("link", { name: "ledger-worker" })).toBeTruthy();
  });
});

describe("the Repositories list, what a row says", () => {
  it("names the built-in host, hides the inventory id without an inventory, and reads No Project with Assign only for people who may", async () => {
    history.replaceState(null, "", "/repositories");
    ROWS[0].cmdb_id = "APM0004211-01";
    mount();
    const list = await screen.findByRole("table", { name: "Repositories" });
    expect(within(list).getAllByText(/Hosted here/).length).toBeGreaterThan(0);
    expect(within(list).queryByText(/Launchway ·/)).toBeNull();
    expect(within(list).queryByText(/Inventory id/)).toBeNull();
    expect(within(list).getByText("No Project")).toBeTruthy();
    expect(within(list).queryByRole("button", { name: /Assign/ })).toBeNull();
  });
  it("offers Assign on a row with no Project when the person may manage Projects, and assigns the inventory's component", async () => {
    inventory = { projects: [{ name: "pay", display_name: "Payments API" }], connection: { provider: "" }, may_manage: true };
    history.replaceState(null, "", "/repositories");
    const f = globalThis.fetch as ReturnType<typeof vi.fn>;
    const inner = f.getMockImplementation()! as (url: string, init?: RequestInit) => Promise<Response>;
    f.mockImplementation(async (url: string, init?: RequestInit) => {
      const u = new URL(url, "http://x");
      if (u.pathname === "/api/v1/inventory/components" && (init?.method ?? "GET") === "GET") return new Response(JSON.stringify({ components: [{ id: "c1", kind: "repository", name: "demo/scratch", ref: "demo/scratch", source: "x", projects: [], allowed_environments: [] }] }), { status: 200, headers: { "Content-Type": "application/json" } });
      if (u.pathname === "/api/v1/inventory/components/c1/assign") { calls.push({ url: u.pathname, method: "POST", body: init?.body as string }); return new Response("{}", { status: 200, headers: { "Content-Type": "application/json" } }); }
      return inner(url, init);
    });
    mount();
    fireEvent.click(await screen.findByRole("button", { name: "Assign demo/scratch to a Project" }));
    fireEvent.change(await screen.findByLabelText("Project", { selector: "select[required]" }), { target: { value: "pay" } });
    fireEvent.click(screen.getByRole("button", { name: "Assign" }));
    await waitFor(() => expect(calls.find((c) => c.url === "/api/v1/inventory/components/c1/assign")?.body).toBe(JSON.stringify({ project: "pay", home: false })));
  });
  it("shows the pull request count as a link to the repository's pull requests, and the row menu", async () => {
    history.replaceState(null, "", "/repositories");
    mount();
    const list = await screen.findByRole("table", { name: "Repositories" });
    expect(within(list).getByRole("columnheader", { name: "Pull requests" })).toBeTruthy();
    expect(within(list).getByRole("link", { name: "3" })).toHaveAttribute("href", "/repositories/acme/payments-api/pulls");
    fireEvent.click(within(list).getByRole("button", { name: "More for payments-api" }));
    expect(screen.getAllByRole("menuitem").map((m) => m.textContent)).toEqual(["Open", "Settings", "Follow"]);
  });
  it("offers one primary action and the rest under More, and nothing to people who may not create", async () => {
    history.replaceState(null, "", "/repositories");
    const { unmount } = render(<MeContext.Provider value={me({ admin: false })}><RepoListPage /></MeContext.Provider>);
    await screen.findByRole("table", { name: "Repositories" });
    expect(screen.queryByRole("button", { name: "More actions" })?.textContent ?? "").not.toContain("Import");
    expect(screen.queryByRole("button", { name: "New repository" })).toBeNull();
    unmount();
    mount();
    await screen.findByRole("table", { name: "Repositories" });
    expect(screen.queryByRole("button", { name: "More actions" })).toBeTruthy();
  });
});

describe("the Repositories list, its states", () => {
  it("says nothing matches for a search and nothing here yet for an empty tab, and says Last visited is kept in this browser", async () => {
    history.replaceState(null, "", "/repositories?q=zzz");
    mount();
    expect(await screen.findByText("No repositories match")).toBeTruthy();
    fireEvent.click(screen.getByRole("button", { name: "Clear the filters" }));
    await screen.findByRole("table", { name: "Repositories" });
    fireEvent.click(screen.getByRole("tab", { name: "Last visited" }));
    expect(await screen.findByText(/kept in this browser only/)).toBeTruthy();
    expect(location.search).toBe("?tab=visited");
  });
  it("shows an error with a retry when the list cannot be read", async () => {
    history.replaceState(null, "", "/repositories");
    const f = globalThis.fetch as ReturnType<typeof vi.fn>;
    const inner = f.getMockImplementation()! as (url: string, init?: RequestInit) => Promise<Response>;
    let fail = true;
    f.mockImplementation(async (url: string, init?: RequestInit) => (fail && new URL(url, "http://x").pathname === "/api/v1/repository-list"
      ? new Response(JSON.stringify({ error: "the list is down" }), { status: 500, headers: { "Content-Type": "application/json" } }) : inner(url, init)));
    mount();
    expect(await screen.findByRole("alert")).toBeTruthy();
    fail = false;
    fireEvent.click(screen.getByRole("button", { name: "Try again" }));
    expect(await screen.findByRole("table", { name: "Repositories" })).toBeTruthy();
  });
  it("pages with numbers", async () => {
    const many = Array.from({ length: 30 }, (_, i) => row({ name: `repo-${String(i).padStart(2, "0")}`, updated_at: 1000 + i }));
    ROWS.splice(0, ROWS.length, ...many);
    history.replaceState(null, "", "/repositories?sort=name");
    mount();
    await screen.findByRole("table", { name: "Repositories" });
    expect(screen.getByText("Showing 1 to 25 of 30 repositories")).toBeTruthy();
    fireEvent.click(screen.getByRole("button", { name: "Page 2" }));
    expect(await screen.findByText("Showing 26 to 30 of 30 repositories")).toBeTruthy();
    expect(location.search).toContain("page=2");
  });
});
