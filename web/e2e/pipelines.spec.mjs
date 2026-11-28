// End-to-end: the Pipelines table, a project's pipelines, one pipeline's page and the Flight page, in a real browser
// against a throwaway server with demo data (run through scripts/a11y-server.sh, see run.mjs).
import assert from "node:assert/strict";
import { after, before, describe, it } from "node:test";
import { chromePath, server } from "../scripts/a11y-lib.mjs";

const { url, runs } = server();
let browser;
const errors = [];

before(async () => {
  const { chromium } = await import("playwright-core");
  browser = await chromium.launch({ executablePath: chromePath(), args: process.env.LAUNCHWAY_E2E_NO_SANDBOX ? ["--no-sandbox"] : [] });
});
after(async () => {
  await browser?.close();
  assert.deepEqual(errors, [], "no page logged an error");
});

async function open(path) {
  const ctx = await browser.newContext({ viewport: { width: 1440, height: 900 }, reducedMotion: "reduce", bypassCSP: true });
  const page = await ctx.newPage();
  page.on("console", (m) => { if (m.type() === "error" && !/favicon|Failed to load resource/.test(m.text())) errors.push(`${path}: ${m.text()}`); });
  page.on("pageerror", (e) => errors.push(`${path}: ${e.message}`));
  await page.goto(url + path);
  await page.waitForSelector("main");
  await page.waitForFunction(() => !document.querySelector(".loading"), null, { timeout: 20000 }).catch(() => {});
  await page.waitForTimeout(400);
  return { page, ctx };
}

describe("the Pipelines table", () => {
  it("has a row, a status pill and stage dots for each pipeline, and filters and sorts in the address", async () => {
    const { page, ctx } = await open("/pipelines");
    await page.waitForSelector("table.pp tbody tr.row", { timeout: 20000 });
    assert.ok((await page.locator("table.pp tbody tr.row").count()) >= 3);
    assert.ok((await page.locator("table.pp tbody .pill").count()) >= 3);
    assert.ok((await page.locator("table.pp tbody tr.row .sd").count()) >= 1);
    assert.ok((await page.getByRole("link", { name: /^Open the latest Flight of / }).count()) >= 1);
    await page.getByRole("button", { name: /^Failing/ }).click();
    await page.waitForTimeout(300);
    assert.match(page.url(), /tab=failing/);
    assert.ok((await page.locator("table.pp tbody tr.row").count()) >= 1);
    await page.getByRole("button", { name: /^All \d/ }).click();
    await page.getByRole("button", { name: /^Pipeline/ }).first().click();
    assert.match(page.url(), /sort=name/);
    await page.getByRole("button", { name: "Run shop-api / pipeline" }).click();
    await page.waitForSelector("dialog[open]", { timeout: 10000 });
    await ctx.close();
  });
  it("lists a project's pipelines grouped by repository under its breadcrumb", async () => {
    const { page, ctx } = await open("/units/shop/pipelines");
    await page.waitForSelector("table.pp tbody tr.row", { timeout: 20000 });
    assert.match(await page.locator('nav[aria-label="Breadcrumb"]').innerText(), /Pipelines/);
    assert.ok((await page.locator("table.pp tbody tr.grp").count()) >= 1);
    await ctx.close();
  });
});

describe("one pipeline", () => {
  it("has the recent strip, a running-now bar that opens the Flight, and every tab", async () => {
    const { page, ctx } = await open("/projects/shop-api/pipelines/_default");
    assert.ok((await page.getByRole("navigation", { name: "Recent Flights" }).getByRole("link").count()) >= 1);
    const now = page.locator(".pp-now a.btn-primary");
    assert.equal(await now.count(), 1);
    for (const [id, text] of [["apps", "Applications"], ["graph", "stages"], ["insights", "Duration trend"], ["ways", "By hand"], ["form", "Run form"], ["settings", "Concurrency"], ["flights", "Flight #"]]) {
      await page.locator(`[role=tab]#tab-${id}`).click();
      await page.waitForTimeout(500);
      assert.ok((await page.locator('[role="tabpanel"]').innerText()).includes(text), `the ${id} tab`);
    }
    await now.click();
    await page.waitForURL(/\/runs\//, { timeout: 10000 });
    await ctx.close();
  });
});

describe("the Flight page", () => {
  it("keeps the graph and shows Clear for launch and Hold while a Clearance waits", async () => {
    const { page, ctx } = await open(`/runs/${runs.RUN_WAITING}`);
    await page.waitForSelector(".pg-canvas", { state: "visible", timeout: 20000 });
    assert.ok((await page.locator(".pg-stages li").count()) >= 1);
    assert.ok(await page.getByRole("button", { name: "Clear for launch" }).isVisible());
    assert.ok(await page.getByRole("button", { name: "Hold" }).isVisible());
    assert.ok(await page.getByRole("navigation", { name: "Steps of this Flight" }).isVisible());
    await ctx.close();
  });
  it("offers Re-run on a failed Flight", async () => {
    const { page, ctx } = await open(`/runs/${runs.RUN_FAILED}`);
    assert.ok((await page.getByRole("button", { name: "Re-run" }).count()) >= 1);
    await ctx.close();
  });
});
