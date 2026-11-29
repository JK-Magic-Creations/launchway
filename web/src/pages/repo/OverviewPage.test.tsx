import { cleanup, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";
import { MeContext } from "../../auth";
import { me, project, run } from "../../test/fixtures";
import { OverviewPage } from "./OverviewPage";

const row = { description: "Card payments service", path: "acme/shop", name: "shop-flight", host: "Launchway", project: "payments", project_name: "Payments", history: [], running: 0, needs: 0, open_pulls: 3, updated_at: 0, mine: false, starred: false };
let withPipeline = false, mayManage = false, filed = false;

const repo = { id: "r", path: "acme/shop", home: "acme", name: "shop", default_branch: "main", visibility: "private", clone: { https: "https://lw.example/git/acme/shop.git" } };
function serve(root: "readme" | "none" | "empty") {
  vi.stubGlobal("fetch", vi.fn(async (url: string) => {
    const u = new URL(url, "http://x");
    const j = (v: unknown, status = 200) => new Response(JSON.stringify(v), { status, headers: { "Content-Type": "application/json" } });
    if (u.pathname === "/api/v1/repositories/acme/shop") return j(repo);
    if (u.pathname === "/api/v1/repository-list") return j({ items: [withPipeline ? row : { ...row, name: undefined, ...(filed ? {} : { project: undefined, project_name: undefined }) }] });
    if (u.pathname === "/api/v1/units") return j({ squadrons: [], unfiled: [], may_manage: mayManage, why: mayManage ? "" : "Only administrators make these." });
    if (u.pathname === "/api/v1/repositories/acme/shop/pulls") return j({ items: [1, 2, 3].map((n) => ({ id: "p" + n, number: n, title: "Change " + n, author: "sam", updated_at: new Date().toISOString() })), total: 3 });
    if (u.pathname === "/api/v1/projects/shop-flight") return j(project({ name: "shop-flight" }));
    if (u.pathname === "/api/v1/runs") return j(withPipeline ? [run({ project: "shop-flight", findings: { critical: 0, high: 1, medium: 2, low: 3 } } as never)] : []);
    if (u.pathname === "/api/v1/releases") return j([]);
    if (u.pathname.endsWith("/contributors")) return j({ state: "computing", period: "90d", commit: "" });
    if (u.pathname.endsWith("/commits")) return root === "empty" ? j({ items: [] }) : j({ items: [{ sha: "abc1234", subject: "Start the shop", author: "Sam", committed_at: new Date().toISOString() }] });
    if (u.pathname.endsWith("/branches")) return j({ items: [], total: 3 });
    if (u.pathname.endsWith("/tags")) return j({ items: [], total: 1 });
    if (u.pathname.endsWith("/files") && !u.searchParams.get("path")) return root === "empty" ? j({ error: "no commits" }, 404) : j({ path: "", type: "dir", ref: "main", commit: "abc", sha: "s", entries: root === "readme" ? [{ name: "README.md", path: "README.md", type: "file", sha: "x" }] : [] });
    if (u.pathname.endsWith("/files")) return j({ path: "README.md", type: "file", ref: "main", commit: "abc", sha: "x", encoding: "utf8", content: "# Shop\n\nA small shop." });
    return j({});
  }));
}
// The row of a repository is shared for five seconds; each test moves the clock past that.
let clock = Date.now();
afterEach(() => { vi.unstubAllGlobals(); cleanup(); withPipeline = false; mayManage = false; filed = false; clock += 10000; vi.setSystemTime(clock); });
const page = (roles: Record<string, "operator"> = {}, admin = false) => render(<MeContext.Provider value={me({ admin, roles })}><main><OverviewPage path="acme/shop" /></main></MeContext.Provider>);

describe("the front page of a repository", () => {
  it("shows the README, the clone address and a line of facts", async () => {
    withPipeline = true;
    serve("readme");
    render(<main><OverviewPage path="acme/shop" /></main>);
    expect(await screen.findByRole("heading", { name: "Shop" })).toBeTruthy();
    const about = (await screen.findByRole("heading", { name: "About" })).closest("section")!;
    await waitFor(() => expect(about.textContent).toMatch(/Default branch.*main.*Start the shop.*3 branches.*1 tag/));
    // The page is a grid of widgets, each a titled section.
    expect(document.querySelector('[data-widget="no-pipeline"]')).toBeNull();
    // The README is first and wide; About and the latest Flight come before Security and Tests, then the rest, in the mock's order.
    const order = [...document.querySelectorAll("[data-widget]")].map((e) => e.getAttribute("data-widget"));
    expect(order).toEqual(["readme", "about", "flight", "security", "tests", "pulls", "launches", "releases", "activity", "deps", "contributors"]);
    fireEvent.click(screen.getByRole("button", { name: "Clone" }));
    expect((await screen.findByLabelText("Clone address") as HTMLInputElement).value).toContain("acme/shop.git");
  });
  it("with a pipeline: no call to add one, and each card says something", async () => {
    withPipeline = true;
    serve("readme");
    page();
    expect(await screen.findByText("High 1")).toBeTruthy();
    expect(screen.queryByText("Add a pipeline")).toBeNull();
    expect(screen.getByText("Medium 2")).toBeTruthy();
    expect(await screen.findByText("Not launched to any environment yet.")).toBeTruthy();
  });
  it("with no pipeline: one call to action and one note instead of five empty cards", async () => {
    mayManage = true;
    serve("readme");
    page();
    const cta = await waitFor(() => { const e = document.querySelector('[data-widget="no-pipeline"]'); expect(e).toBeTruthy(); return e!; });
    expect(cta.textContent).toMatch(/no pipeline yet/);
    expect(await screen.findAllByRole("link", { name: "Add a pipeline" })).toHaveLength(1);
    expect(screen.getByRole("heading", { name: "Comes with a pipeline" })).toBeTruthy();
    for (const w of ["flight", "security", "tests", "launches", "releases"]) expect(document.querySelector(`[data-widget="${w}"]`), w).toBeNull();
    expect(screen.queryByText("Security scans run in a pipeline.")).toBeNull();
  });
  it("draws the README once, titled with the file, with an Edit link for someone who may change it", async () => {
    serve("readme");
    page({}, true);
    const card = (await screen.findByRole("heading", { name: "README.md" })).closest("section")!;
    expect(document.querySelectorAll("section.readme")).toHaveLength(0);
    expect(screen.getAllByRole("heading", { name: /README/ })).toHaveLength(1);
    expect(within(card).getByRole("link", { name: "Edit" }).getAttribute("href")).toContain("edit=1");
  });
  it("offers Add a pipeline to someone who may, filled in for a Project's repository, and the reason to someone who may not", async () => {
    mayManage = true; filed = true;
    serve("readme");
    const { unmount } = page();
    const link = await screen.findByRole("link", { name: "Add a pipeline" });
    expect(link.getAttribute("href")).toBe("/units/payments/projects/new?pick=acme%2Fshop&from=hosted");
    unmount();
    mayManage = false;
    clock += 10000; vi.setSystemTime(clock);
    page();
    expect(await screen.findByText("Only administrators make these.")).toBeTruthy();
    expect(screen.queryByRole("link", { name: "Add a pipeline" })).toBeNull();
  });
  it("gives up counting contributors with a clear line and a way to try again", async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true });
    try {
      serve("readme");
      page();
      expect(await screen.findByText(/Counting the last 90 days/)).toBeTruthy();
      await vi.advanceTimersByTimeAsync(40000);
      expect(await screen.findByText(/Not counted yet/)).toBeTruthy();
      expect(screen.getByRole("button", { name: "Try again" })).toBeTruthy();
    } finally { vi.useRealTimers(); }
  });
  it("says there is no README and where to put one", async () => {
    serve("none");
    render(<main><OverviewPage path="acme/shop" /></main>);
    expect(await screen.findByText("No README")).toBeTruthy();
  });
  it("tells an empty repository how to receive its first push", async () => {
    serve("empty");
    render(<main><OverviewPage path="acme/shop" /></main>);
    expect(await screen.findByText("This repository is empty")).toBeTruthy();
    expect(screen.getByRole("heading", { name: /^shop/ })).toBeTruthy();
  });
});

describe("the head of a repository", () => {
  it("has no area crumb or eyebrow, and offers Star, Clone (primary) and no Watch", async () => {
    withPipeline = true;
    serve("readme");
    page();
    expect(await screen.findByRole("button", { name: /Star/ })).toBeTruthy();
    expect(screen.getByRole("button", { name: /Clone/ }).className).toContain("btn-primary");
    expect(screen.queryByText(/^Repositories ›/)).toBeNull();
    expect(screen.queryByRole("button", { name: "Watch" })).toBeNull();
    expect(screen.getByText("Payments").className).toContain("rl-tag");
    expect(screen.getByText(/hosted on Launchway/)).toBeTruthy();
    expect(screen.getByText("Card payments service")).toBeTruthy();
  });
  it("shows Run pipeline only to someone who may run it", async () => {
    withPipeline = true;
    serve("readme");
    const { unmount } = page();
    await screen.findByText("Payments");
    expect(screen.queryByRole("button", { name: "Run pipeline" })).toBeNull();
    unmount();
    page({ "shop-flight": "operator" });
    expect(await screen.findByRole("button", { name: "Run pipeline" })).toBeTruthy();
  });
  it("says No Project, and offers Assign only to someone who may manage Projects", async () => {
    serve("readme");
    const { unmount } = page();
    expect(await screen.findByText("No Project")).toBeTruthy();
    await waitFor(() => expect(document.querySelectorAll("a.rl-assign")).toHaveLength(0));
    unmount();
    mayManage = true;
    page();
    expect(await screen.findByRole("link", { name: /Assign shop to a Project/ })).toBeTruthy();
  });
  it("shows Run pipeline to an administrator who has no explicit role on the Repository", async () => {
    withPipeline = true;
    serve("readme");
    page({}, true);
    expect(await screen.findByRole("button", { name: "Run pipeline" })).toBeTruthy();
  });
  it("says No pipeline yet for a hosted repository nothing reads a pipeline from, not Not connected", async () => {
    serve("readme");
    page();
    expect(await screen.findByText("No pipeline yet")).toBeTruthy();
    expect(screen.queryByText("Not connected")).toBeNull();
  });
  it("shows the same open pull request count on the tab and on the card", async () => {
    withPipeline = true;
    serve("readme");
    page();
    const card = () => document.querySelector('[data-widget="pulls"] .wn')?.textContent;
    await waitFor(() => expect(card()).toBe("3"));
    expect(document.querySelector('a.tab[href$="/pulls"]')?.textContent).toBe("Pull requests 3");
  });
  it("shows the counts beside the tabs and no second title for the open tab", async () => {
    withPipeline = true;
    serve("readme");
    page();
    const tab = (h: string) => document.querySelector(`a.tab[href$="/${h}"]`)?.textContent;
    await waitFor(() => expect(tab("pulls")).toBe("Pull requests 3"));
    await waitFor(() => expect(tab("security")).toBe("Security 6"));
    expect(document.querySelector("h2.h-md")).toBeNull();
  });
});
