import { render, screen, waitFor } from "@testing-library/react";
import { afterAll, afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { App } from "../App";
import { installServer } from "../test/mockApi";
import { scan } from "../test/axe";
import baseline from "./baseline.json";

// Every routed page of the interface, drawn whole (shell and page) with fixtures, in both themes, and scanned
// by axe-core. See docs/contributing/design-principles.md; the browser pass (make web-a11y) covers what jsdom cannot.
const PAGES = [
  "/", "/projects", "/projects/shop-api", "/projects/shop-api/pipeline", "/projects/shop-api/tests", "/projects/shop-api/variables", "/projects/shop-api/configuration", "/runs/run_7/configuration/configure",
  "/projects/shop-api/toggles", "/projects/shop-api/toggles/checkout-v2", "/projects/shop-api/toggle-settings",
  "/pipelines", "/pipelines?group=repository", "/units/payments/pipelines", "/projects/shop-api/pipelines/_default", "/projects/shop-api/pipelines/_default?tab=apps", "/projects/shop-api/pipelines/_default?tab=insights", "/projects/shop-api/pipelines/_default?tab=ways", "/projects/shop-api/pipelines/_default?tab=settings", "/runs/run_2", "/runs/run_7?tab=launches", "/runs/run_7?tab=graph", "/activity", "/activity/approvals", "/activity/events", "/activity/sources", "/activity/search", "/activity/audit", "/settings/history", "/runs/run_7", "/deployments", "/deployments/environments", "/deployments/environments/prod", "/runs/run_rb",
  "/deployments/applications", "/depot", "/depot/components", "/depot/store", "/depot/store/shop-api", "/depot/store/shop-api?repository=shop-api/web", "/library", "/library/starters", "/library/templates", "/library/steps", "/library/steps/launchway/scan-secrets", "/playground", "/kit",
  "/settings", "/settings/runners", "/settings/access", "/settings/access/keys", "/settings/access/ssh-keys", "/settings/access/signing-keys", "/settings/notifications", "/inbox", "/settings/access/agents", "/repositories", "/repositories?tab=unassigned", "/repositories?tab=visited", "/repositories?q=zzzz", "/repositories?sort=name&host=Hosted%20here", "/repositories/acme/shop", "/repositories/acme/shop/settings", "/repositories/acme/shop/settings?section=pulls", "/repositories/acme/shop/settings?tab=merge", "/repositories/acme/shop/pipelines", "/repositories/acme/shop/flights", "/repositories/acme/shop/releases", "/repositories/acme/shop/tests", "/repositories/acme/shop/insights", "/repositories/acme/shop/commits", "/repositories/acme/shop/security", "/repositories/acme/shop/tags", "/repositories/acme/shop/branches", "/repositories/acme/shop/mirrors", "/repositories/acme/shop/history", "/repositories/acme/shop/pulls", "/repositories/acme/shop/pulls/1", "/repositories/acme/shop/pulls/new?head=fix-rounding", "/owners/acme", "/settings/approvals",
  "/settings/rules", "/settings/audit", "/settings/variables", "/settings/words", "/settings/security", "/config", "/config/wizard/connect-repository", "/setup/guide", "/setup/guide?step=encryption", "/setup/guide?step=import", "/setup/guide?step=finish",
  "/units", "/units/new", "/units/payments", "/units/payments?tab=people", "/units/payments?tab=operations", "/units/storefront", "/units/payments/repositories", "/units/payments/repositories?tab=failing", "/units/payments/repositories?q=zzzz", "/units/payments/projects/new", "/units/payments/projects/new?pick=acme%2Fshop&from=hosted", "/projects/new",
  "/traffic", "/changes", "/changes/records", "/incidents", "/units/business-applications", "/learn", "/learn/start-here", "/learn/concepts/launch-line", "/nothing-here",
];

const listed = new Set<string>(baseline.pages);
const seen = new Set<string>();

describe.each(["light", "dark"])("every page, %s theme", (theme) => {
  beforeEach(() => { HTMLCanvasElement.prototype.getContext = (() => null) as never; document.documentElement.setAttribute("data-theme", theme); installServer(); });
  afterEach(() => { document.documentElement.removeAttribute("data-theme"); vi.unstubAllGlobals(); });
  it.each(PAGES)("%s has no accessibility violations", async (path) => {
    history.replaceState(null, "", path);
    const { container } = render(<App />);
    await waitFor(() => screen.getByRole("main"), { timeout: 8000 });
    // Let the lazy page and its first fetches settle.
    await waitFor(() => { if (container.querySelector(".loading")) throw new Error("loading"); }, { timeout: 8000 }).catch(() => {});
    await new Promise((r) => setTimeout(r, 150));
    if (path !== "/nothing-here") expect(document.body.textContent, `${path} fell through to the not-found page`).not.toContain("This page does not exist");
    const found = await scan(document.body, { page: true });
    const fresh = found.filter((f) => { const k = `${path}|${f.rule}`; if (listed.has(k)) { seen.add(k); return false; } return true; });
    const text = fresh.map((f) => `${f.rule} (${f.impact}): ${f.help}\n    ${f.nodes.join("\n    ")}`).join("\n");
    expect(fresh, `${path} (${theme}) has accessibility violations:\n${text}`).toEqual([]);
  }, 20000);
});

// The baseline may only shrink: a line whose finding is gone must be deleted.
describe("the baseline", () => {
  afterAll(() => vi.unstubAllGlobals());
  it("lists nothing that no longer occurs", () => {
    const stale = [...listed].filter((k) => !seen.has(k));
    expect(stale, "these baseline lines no longer match a finding: delete them from src/a11y/baseline.json").toEqual([]);
  });
});
