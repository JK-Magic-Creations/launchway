// End-to-end: the change pages, the incident pages and the Business applications page, in a real browser against a throwaway
// server with demo data. Run it through scripts/a11y-server.sh (it sets LAUNCHWAY_A11Y_URL):
//   scripts/a11y-server.sh node --test web/e2e/changes.spec.mjs
import assert from "node:assert/strict";
import { after, before, describe, it } from "node:test";
import { AXE_TAGS, axeSource, chromePath, server } from "../scripts/a11y-lib.mjs";

const { url } = server();
let browser;
let changeId = "";
let incidentId = "";
const errors = [];
const API = (path, init = {}) => fetch(url + path, { ...init, headers: { "X-Launchway-CSRF": "1", "Content-Type": "application/json", ...(init.headers ?? {}) } });

before(async () => {
  const { chromium } = await import("playwright-core");
  browser = await chromium.launch({ executablePath: chromePath(), args: process.env.LAUNCHWAY_E2E_NO_SANDBOX ? ["--no-sandbox"] : [] });
  await API("/api/v1/units", { method: "POST", body: JSON.stringify({ name: "e2e-ledger", display_name: "E2E Ledger" }) });
  await API("/api/v1/units/e2e-ledger/service", { method: "PUT", body: JSON.stringify({ owner: "ada", business_application: "E2E Ledger Suite" }) });
  const c = await (await API("/api/v1/units/e2e-ledger/changes", { method: "POST", body: JSON.stringify({ external_id: "CHG-E2E-1", summary: "Move the ledger database" }) })).json();
  changeId = c.id;
  const n = await (await API("/api/v1/incidents", { method: "POST", body: JSON.stringify({ project: "e2e-ledger", title: "Ledger totals are wrong", severity: "P2" }) })).json();
  incidentId = n.id;
});
after(async () => { await browser?.close(); });

async function open(path, { width = 1440, height = 900 } = {}) {
  const ctx = await browser.newContext({ viewport: { width, height }, reducedMotion: "reduce", bypassCSP: true });
  const page = await ctx.newPage();
  page.on("console", (m) => { if (m.type() === "error") errors.push(`${path}: ${m.text()}`); });
  page.on("pageerror", (e) => errors.push(`${path}: ${e.message}`));
  await page.goto(url + path);
  await page.waitForSelector("main");
  return { page, ctx };
}

describe("the change pages", () => {
  it("lists the change records and opens one", async () => {
    const { page, ctx } = await open("/changes/records");
    const row = page.locator(`[data-change="${changeId}"]`);
    await row.waitFor();
    assert.match(await row.textContent(), /Move the ledger database/);
    await row.getByRole("link").first().click();
    await page.getByRole("heading", { level: 1, name: "Move the ledger database" }).waitFor();
    assert.match(await page.locator("main").textContent(), /Timeline/);
    await ctx.close();
  });
  it("draws the change calendar with each Environment", async () => {
    const { page, ctx } = await open("/changes");
    await page.getByRole("heading", { level: 1, name: "Change calendar" }).waitFor();
    await page.getByRole("heading", { name: "Environments" }).waitFor();
    await ctx.close();
  });
});

describe("the incident pages", () => {
  it("lists an open incident and opens it, offering no rollback without a cause", async () => {
    const { page, ctx } = await open("/incidents");
    const row = page.locator(`[data-incident="${incidentId}"]`);
    await row.waitFor();
    await row.getByRole("link", { name: "Ledger totals are wrong" }).click();
    await page.getByRole("heading", { level: 1, name: "Ledger totals are wrong" }).waitFor();
    assert.equal(await page.getByRole("button", { name: /Roll back/ }).count(), 0);
    await page.getByRole("button", { name: "Resolve" }).click();
    await page.getByText("resolved", { exact: true }).first().waitFor();
    await ctx.close();
  });
});

describe("Business applications", () => {
  it("lists each business application with its Projects", async () => {
    const { page, ctx } = await open("/units/business-applications");
    const row = page.locator('[data-business-app="E2E Ledger Suite"]');
    await row.waitFor();
    assert.match(await row.textContent(), /E2E Ledger/);
    await ctx.close();
  });
  it("has no accessibility violations in either theme, and no console errors", async () => {
    for (const scheme of ["light", "dark"]) {
      const ctx = await browser.newContext({ viewport: { width: 1280, height: 900 }, colorScheme: scheme, reducedMotion: "reduce", bypassCSP: true });
      const page = await ctx.newPage();
      page.on("console", (m) => { if (m.type() === "error") errors.push(`${scheme}: ${m.text()}`); });
      for (const path of ["/changes", "/changes/records", `/changes/${changeId}`, "/incidents", `/incidents/${incidentId}`, "/units/business-applications"]) {
        await page.goto(url + path);
        await page.waitForSelector("main h1");
        await page.addScriptTag({ content: axeSource() });
        const result = await page.evaluate((tags) => window.axe.run(document, { runOnly: { type: "tag", values: tags } }), AXE_TAGS);
        assert.deepEqual(result.violations.map((v) => `${v.id}: ${v.nodes.length}`), [], `${path} in the ${scheme} theme`);
      }
      await ctx.close();
    }
    assert.deepEqual(errors, []);
  });
});
