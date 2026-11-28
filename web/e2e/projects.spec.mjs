// End-to-end: the Projects list and a Project's page, in a real browser against a throwaway server with demo data.
// Run it through scripts/a11y-server.sh (it sets LAUNCHWAY_A11Y_URL):
//   scripts/a11y-server.sh node --test web/e2e/projects.spec.mjs
// It uses Node's own test runner and playwright-core, which the accessibility scans already depend on.
import assert from "node:assert/strict";
import { after, before, describe, it } from "node:test";
import { AXE_TAGS, axeSource, chromePath, server } from "../scripts/a11y-lib.mjs";

const { url } = server();
let browser;
const errors = [];
const API = (path, init = {}) => fetch(url + path, { ...init, headers: { "X-Launchway-CSRF": "1", "Content-Type": "application/json", ...(init.headers ?? {}) } });

before(async () => {
  const { chromium } = await import("playwright-core");
  browser = await chromium.launch({ executablePath: chromePath(), args: process.env.LAUNCHWAY_E2E_NO_SANDBOX ? ["--no-sandbox"] : [] });
  // A Project of its own, so the test does not depend on what the demo data holds.
  await API("/api/v1/units", { method: "POST", body: JSON.stringify({ name: "e2e-payments", display_name: "E2E Payments" }) });
  await API("/api/v1/units/e2e-payments/service", { method: "PUT", body: JSON.stringify({ owner: "ada", support_group: "payments-oncall", business_application: "Card Payments", pci_scope: true }) });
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

describe("the Projects list", () => {
  it("lists the Project with its owner and PCI tag, and filters by tab", async () => {
    const { page, ctx } = await open("/units");
    const row = page.locator('[data-project="e2e-payments"]');
    await row.waitFor();
    assert.match(await row.textContent(), /E2E Payments/);
    assert.match(await row.textContent(), /PCI scope/);
    assert.match(await row.textContent(), /ada/);
    await page.getByRole("tab", { name: /^PCI scope/ }).click();
    assert.equal(await page.locator('[data-project="e2e-payments"]').count(), 1);
    await page.getByRole("tab", { name: /^Mine/ }).click();
    await page.waitForFunction(() => location.search.includes("tab=mine"));
    await ctx.close();
  });
  it("opens the dialog to connect a CMDB and closes it with Escape", async () => {
    const { page, ctx } = await open("/units");
    await page.getByRole("button", { name: "Connect a CMDB" }).click();
    await page.getByRole("dialog", { name: "Connect a CMDB" }).waitFor();
    await page.keyboard.press("Escape");
    await page.getByRole("dialog").waitFor({ state: "detached" });
    await ctx.close();
  });
});

describe("a Project's page", () => {
  it("shows the facts and the cards, and assigns nothing without a choice", async () => {
    const { page, ctx } = await open("/units/e2e-payments");
    await page.getByRole("heading", { level: 1, name: "E2E Payments" }).waitFor();
    assert.match(await page.locator("main").textContent(), /payments-oncall/);
    for (const title of ["Service", "Repositories", "Pipelines", "Changes", "Incidents", "Audit evidence", "Delivery metrics"]) {
      assert.ok(await page.getByRole("heading", { name: new RegExp("^" + title) }).count() > 0, `the ${title} card is there`);
    }
    await page.getByRole("button", { name: "Assign repositories and pipelines" }).click();
    const assign = page.getByRole("dialog", { name: /Assign to/ });
    await assign.waitFor();
    assert.equal(await assign.getByRole("button", { name: "Assign" }).isDisabled(), true);
    await page.keyboard.press("Escape");
    await ctx.close();
  });
  it("downloads an evidence pack that is a zip", async () => {
    const { page, ctx } = await open("/units/e2e-payments");
    const link = page.getByRole("link", { name: /Export the evidence pack/ });
    await link.waitFor();
    const href = await link.getAttribute("href");
    const res = await API(href);
    assert.equal(res.status, 200);
    assert.equal(res.headers.get("content-type"), "application/zip");
    const bytes = new Uint8Array(await res.arrayBuffer());
    assert.equal(String.fromCharCode(bytes[0], bytes[1]), "PK");
    await ctx.close();
  });
  it("has no accessibility violations in either theme, and no console errors", async () => {
    for (const scheme of ["light", "dark"]) {
      const ctx = await browser.newContext({ viewport: { width: 1280, height: 900 }, colorScheme: scheme, reducedMotion: "reduce", bypassCSP: true });
      const page = await ctx.newPage();
      page.on("console", (m) => { if (m.type() === "error") errors.push(`${scheme}: ${m.text()}`); });
      for (const path of ["/units", "/units/e2e-payments"]) {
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
