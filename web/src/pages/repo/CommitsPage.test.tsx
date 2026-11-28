import { cleanup, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import type { CommitEntry } from "../../browseApi";
import { CommitsPage, dayOf, groupByDay } from "./CommitsPage";

const NOW = Date.parse("2026-11-27T15:00:00");
const c = (sha: string, author: string, at: string, subject = "work"): CommitEntry => ({ sha, subject, message: subject, author, authored_at: at, committer: author, committed_at: at, parents: 1, parent_shas: ["p"] });

describe("grouping commits by day", () => {
  it("names today and yesterday and dates the rest, keeping the order", () => {
    expect(dayOf("2026-11-27T09:00:00", NOW)).toBe("Today");
    expect(dayOf("2026-11-26T23:00:00", NOW)).toBe("Yesterday");
    expect(dayOf("2026-11-20T10:00:00", NOW)).toBe("2026-11-20");
    const g = groupByDay([c("a", "x", "2026-11-27T10:00:00"), c("b", "x", "2026-11-27T08:00:00"), c("d", "y", "2026-11-26T10:00:00")], NOW);
    expect(g.map((x) => [x.day, x.items.length])).toEqual([["Today", 2], ["Yesterday", 1]]);
  });
});

const now = new Date();
const iso = (daysAgo: number) => new Date(now.getTime() - daysAgo * 86400000).toISOString();
const ITEMS = [c("a".repeat(40), "Sam", iso(0), "Fix rounding"), c("b".repeat(40), "Priya", iso(0), "Add totals"), c("c".repeat(40), "Sam", iso(3), "Start the shop")];
const urls: string[] = [];

beforeEach(() => {
  urls.length = 0;
  history.replaceState(null, "", "/repositories/acme/shop/commits");
  vi.stubGlobal("fetch", vi.fn(async (url: string) => {
    const u = new URL(url, "http://x");
    urls.push(u.pathname + u.search);
    const j = (v: unknown) => new Response(JSON.stringify(v), { status: 200, headers: { "Content-Type": "application/json" } });
    if (u.pathname === "/api/v1/repositories/acme/shop/commits") return j({ items: ITEMS, ref: u.searchParams.get("ref") || "main" });
    if (u.pathname === "/api/v1/repositories/acme/shop") return j({ id: "r", path: "acme/shop", home: "acme", name: "shop", default_branch: "main", visibility: "private", clone: {} });
    if (u.pathname === "/api/v1/repository-list") return j({ items: [{ path: "acme/shop", name: "shop-flight", host: "Launchway", history: [], running: 0, needs: 0, open_pulls: 0, updated_at: 0, mine: false, starred: false }] });
    if (u.pathname === "/api/v1/runs") return j([{ id: "run_1", project: "shop-flight", number: 5, status: "failed", sha: "a".repeat(40), branch: "main", event: "push", created_at: 1 }]);
    if (u.pathname.endsWith("/signatures")) return j({ results: {} });
    return j({});
  }));
});
afterEach(() => { cleanup(); vi.unstubAllGlobals(); });

describe("the commits of a branch", () => {
  it("asks for the default branch first, groups by day, shows each commit's Flight and filters by author", async () => {
    render(<main><CommitsPage path="acme/shop" /></main>);
    await screen.findByRole("region", { name: "Commits of Today" });
    expect(screen.getByRole("region", { name: /Commits of \d{4}-\d\d-\d\d/ })).toBeTruthy();
    expect(screen.getByRole("button", { name: /Switch branch or tag: main/ })).toBeTruthy();
    // The Flight of the first commit, with its status, links to the run.
    await waitFor(() => expect(screen.getAllByRole("link").some((a) => a.getAttribute("href") === "/runs/run_1")).toBe(true));
    expect(screen.getAllByRole("button", { name: /Copy the commit name/ }).length).toBe(3);
    expect(screen.getAllByRole("link", { name: /Browse files at/ })[0].getAttribute("href")).toContain("/code?ref=" + "a".repeat(40));
    fireEvent.change(screen.getByLabelText("Author"), { target: { value: "Priya" } });
    await waitFor(() => expect(screen.queryByText("Fix rounding")).toBeNull());
    expect(screen.getByText("Add totals")).toBeTruthy();
    const today = screen.getByRole("region", { name: "Commits of Today" });
    expect(within(today).getAllByRole("listitem").length).toBe(1);
  });
  it("sends a chosen path to the server", async () => {
    history.replaceState(null, "", "/repositories/acme/shop/commits?ref=v1.0&path=internal%2Fprice");
    render(<main><CommitsPage path="acme/shop" /></main>);
    await screen.findByRole("region", { name: "Commits of Today" });
    expect(urls.find((u) => u.includes("/commits?")))?.toContain("ref=v1.0");
    expect(urls.find((u) => u.includes("/commits?"))).toContain("path=internal%2Fprice");
    expect(screen.getByRole("button", { name: /Switch branch or tag: v1.0/ })).toBeTruthy();
  });
});
