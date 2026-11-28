import { cleanup, fireEvent, render, screen } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { MeContext } from "../auth";
import { me } from "../test/fixtures";
import { scan } from "../test/axe";
import { RepoListPage } from "../pages/RepoList";
import type { RepoRow } from "../repoListApi";

// The Repositories list with rows in it (the every-page test has none): the table, the tabs with counts, the row menu open,
// both ways in, both themes, scanned by axe-core.
const row = (o: Partial<RepoRow>): RepoRow => ({ pipelines: 0, host: "Launchway", history: [], running: 0, needs: 0, open_pulls: 0, updated_at: Date.now() - 3600000, mine: false, starred: false, ...o });
const ROWS: RepoRow[] = [
  row({ name: "payments-api", path: "acme/payments-api", project: "pay", project_name: "Payments API", language: "Go", open_pulls: 3, last: { id: "r1", number: 212, status: "succeeded", created_at: 1 }, mine: true, starred: true }),
  row({ name: "ledger-worker", project: "pay", project_name: "Payments API", host: "github.com", projects: ["pay", "shop"], last: { id: "r2", number: 57, status: "failed", created_at: 1 } }),
  row({ name: "storefront", project: "shop", project_name: "Storefront", host: "git.example.com", language: "TypeScript", needs: 1, last: { id: "r3", number: 9, status: "waiting", created_at: 1 } }),
  row({ path: "demo/scratch" }),
];

describe.each(["light", "dark"])("the Repositories list with rows, %s theme", (theme) => {
  beforeEach(() => {
    HTMLCanvasElement.prototype.getContext = (() => null) as never;
    document.documentElement.setAttribute("data-theme", theme);
    vi.stubGlobal("fetch", vi.fn(async (url: string) => {
      const p = new URL(url, "http://x").pathname;
      const body = p === "/api/v1/repository-list" ? { items: ROWS } : p === "/api/v1/inventory" ? { projects: [], connection: { provider: "" }, may_manage: true } : {};
      return new Response(JSON.stringify(body), { status: 200, headers: { "Content-Type": "application/json" } });
    }));
  });
  afterEach(() => { cleanup(); document.documentElement.removeAttribute("data-theme"); vi.unstubAllGlobals(); });
  const clean = async (what: string) => {
    const found = await scan(document.body, { page: false });
    expect(found, `${what} (${theme}):\n${found.map((f) => `${f.rule}: ${f.help}\n  ${f.nodes.join("\n  ")}`).join("\n")}`).toEqual([]);
  };
  it.each([["from the sidebar", undefined, "/repositories"], ["from a Project", "pay", "/units/pay/repositories"]])("%s", async (_n, unit, path) => {
    history.replaceState(null, "", path);
    render(<MeContext.Provider value={me()}><main><RepoListPage unit={unit} /></main></MeContext.Provider>);
    await screen.findByRole("table", { name: "Repositories" });
    await clean("the list");
    fireEvent.click(screen.getAllByRole("button", { name: /^More for / })[0]);
    await clean("the row menu open");
  });
  it("with nothing that matches", async () => {
    history.replaceState(null, "", "/repositories?q=zzzz");
    render(<MeContext.Provider value={me()}><main><RepoListPage /></main></MeContext.Provider>);
    await screen.findByText("No repositories match");
    await clean("nothing matches");
  });
});
