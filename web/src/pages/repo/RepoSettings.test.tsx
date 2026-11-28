import { cleanup, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { RepoSettings, SECTIONS } from "./RepoSettings";

beforeEach(() => {
  history.replaceState(null, "", "/repositories/acme/shop/settings");
  vi.stubGlobal("fetch", vi.fn(async (url: string) => {
    const u = new URL(url, "http://x");
    const j = (v: unknown, status = 200) => new Response(JSON.stringify(v), { status, headers: { "Content-Type": "application/json" } });
    if (u.pathname === "/api/v1/repositories/acme/shop") return j({ id: "r", path: "acme/shop", home: "acme", name: "shop", default_branch: "main", visibility: "private", clone: { https: "https://x/git/acme/shop.git" } });
    if (u.pathname.endsWith("/deploy-keys")) return j({ items: [] });
    if (u.pathname.endsWith("/hooks")) return j({ items: [], events: [] });
    if (u.pathname.endsWith("/protected-branches")) return j({ patterns: ["main"] });
    if (u.pathname.endsWith("/protected-tags")) return j({ rules: [] });
    if (u.pathname === "/api/v1/repository-list") return j({ items: [] });
    return j({ items: [] });
  }));
});
afterEach(() => { cleanup(); vi.unstubAllGlobals(); });

describe("the settings of a repository", () => {
  it("lists the sections beside the one open, and switches without leaving the page", async () => {
    render(<main><RepoSettings path="acme/shop" /></main>);
    const nav = await screen.findByRole("navigation", { name: "Settings sections" });
    await waitFor(() => expect(nav.querySelectorAll("a").length).toBe(SECTIONS.length));
    expect([...nav.querySelectorAll("a")].map((a) => a.textContent)).toEqual(expect.arrayContaining(["General", "Branch rules", "Pull requests and merging", "Code owners and reviewers", "Pipelines and triggers", "Environments allowed", "Secrets and variables", "Webhooks", "Deploy keys and access tokens", "Security scanning", "Mirroring", "Danger zone"]));
    expect(screen.getByRole("link", { name: "General" })).toHaveAttribute("aria-current", "page");
    fireEvent.click(screen.getByRole("link", { name: "Branch rules" }));
    expect(await screen.findByText("Protected branches")).toBeTruthy();
    expect(location.search).toBe("?section=branches");
    fireEvent.click(screen.getByRole("link", { name: "Webhooks" }));
    expect(await screen.findByText("Add a webhook")).toBeTruthy();
  });
  it("opens the section an old ?tab= link named", async () => {
    history.replaceState(null, "", "/repositories/acme/shop/settings?tab=hooks");
    render(<main><RepoSettings path="acme/shop" /></main>);
    expect(await screen.findByText("Add a webhook")).toBeTruthy();
  });
  it("says what a section needs when nothing runs for the repository yet", async () => {
    history.replaceState(null, "", "/repositories/acme/shop/settings?section=variables");
    render(<main><RepoSettings path="acme/shop" /></main>);
    expect(await screen.findByText("Nothing runs for this repository yet")).toBeTruthy();
  });
});
