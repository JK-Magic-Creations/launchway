// End-to-end: a Project's Applications pages and the grants page, in a real browser against a throwaway server with demo data.
// Run it through scripts/a11y-server.sh (it sets LAUNCHWAY_A11Y_URL):
//   scripts/a11y-server.sh node --test web/e2e/applications.spec.mjs
// The demo server has no launch runner in a cluster, so no application has been launched and no pod can be reached: these checks cover
// what the pages say then, that nothing logs an error, and that the buttons of a session are not offered without a grant. A terminal
// against a (fake) relay is covered by the component test src/pages/apps/TerminalDialog.test.tsx and the Go test of the relay.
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
  await API("/api/v1/units", { method: "POST", body: JSON.stringify({ name: "e2e-apps", display_name: "E2E Apps" }) });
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

describe("a Project's applications", () => {
  it("says so when nothing has been launched, and the Project page has the card", async () => {
    const { page, ctx } = await open("/units/e2e-apps/applications");
    await page.getByRole("heading", { level: 1, name: "Applications" }).waitFor();
    await page.getByText("No applications launched yet").waitFor();
    await page.goto(url + "/units/e2e-apps");
    await page.getByRole("heading", { name: /^Applications/ }).waitFor();
    await ctx.close();
  });
  it("is honest about an application that was never launched, and offers no session", async () => {
    const { page, ctx } = await open("/units/e2e-apps/applications/none/api?env=prod");
    await page.getByText("This application has not been launched").waitFor();
    assert.equal(await page.getByRole("button", { name: /Terminal|Port-forward/ }).count(), 0);
    await ctx.close();
  });
  it("lists the grants to an administrator", async () => {
    const { page, ctx } = await open("/settings/access/workloads");
    await page.getByRole("heading", { level: 1, name: "Access to running workloads" }).waitFor();
    await page.getByRole("heading", { name: "Grants" }).waitFor();
    await ctx.close();
  });
  it("has no accessibility violations in either theme, and no console errors", async () => {
    for (const scheme of ["light", "dark"]) {
      const ctx = await browser.newContext({ viewport: { width: 1280, height: 900 }, colorScheme: scheme, reducedMotion: "reduce", bypassCSP: true });
      const page = await ctx.newPage();
      page.on("console", (m) => { if (m.type() === "error") errors.push(`${scheme}: ${m.text()}`); });
      for (const path of ["/units/e2e-apps/applications", "/units/e2e-apps/applications/none/api", "/settings/access/workloads"]) {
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
