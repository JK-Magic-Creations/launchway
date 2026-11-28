// End-to-end: the history and archive settings, the Flights list with archived Flights, log search, the logbook's chain
// check, the event sources page and the Clearances list, in a real browser against a throwaway server with demo data.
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

describe("history and archive", () => {
  it("shows the retention, and the dry run before pruning can be turned on", async () => {
    const { page, ctx } = await open("/settings/history");
    await page.getByRole("heading", { name: "History and archive" }).waitFor();
    assert.ok(await page.getByLabel(/Keep a finished/).isVisible());
    const on = page.getByRole("button", { name: "Turn pruning on" });
    if (await on.count()) {
      assert.ok(await on.isDisabled(), "pruning cannot be turned on before the dry run");
      await page.getByRole("button", { name: "Show what pruning would remove" }).click();
      await page.getByRole("status", { name: "What pruning would remove" }).waitFor();
      assert.ok(await on.isEnabled());
    }
    await ctx.close();
  });
  it("lists archived Flights on request, and Keep is on a finished Flight", async () => {
    const { page, ctx } = await open("/activity");
    await page.getByLabel("Include archived").check();
    await page.waitForTimeout(500);
    assert.match(page.url(), /archived=1/);
    await ctx.close();
    const done = await open(`/runs/${runs.RUN_OK}`);
    const keep = done.page.getByRole("button", { name: /^(Keep|Unkeep)$/ });
    await keep.waitFor();
    const before = await keep.innerText();
    await keep.click();
    await done.page.waitForFunction((b) => ![...document.querySelectorAll("button")].some((x) => x.textContent === b && x.getAttribute("aria-pressed") === (b === "Keep" ? "false" : "true")), before, { timeout: 10000 });
    await done.page.getByRole("button", { name: before === "Keep" ? "Unkeep" : "Keep" }).click(); // put it back
    await done.ctx.close();
  });
  it("searches the logs of recent Flights, bounded", async () => {
    const { page, ctx } = await open("/activity/search");
    await page.getByLabel(/Text to find/).fill("a");
    await page.getByLabel(/Text to find/).fill("shop");
    await page.getByRole("button", { name: "Search", exact: true }).click();
    await page.getByRole("status").first().waitFor();
    await page.waitForFunction(() => /match|Nothing matches|Searching/.test(document.querySelector("main").innerText), null, { timeout: 15000 });
    await ctx.close();
  });
});

describe("the logbook", () => {
  it("verifies the chain and offers the export", async () => {
    const { page, ctx } = await open("/activity/audit");
    await page.getByRole("button", { name: "Verify the chain" }).click();
    await page.locator("[data-chain]").waitFor({ timeout: 15000 });
    assert.ok(await page.getByRole("link", { name: "Export as NDJSON" }).isVisible());
    assert.ok(await page.getByLabel(/Keep entries for/).isVisible());
    await ctx.close();
  });
});

describe("event sources", () => {
  it("has the page, the kinds from the server and a form per kind", async () => {
    const { page, ctx } = await open("/activity/sources");
    await page.getByRole("heading", { name: "Event sources" }).waitFor();
    await page.getByRole("button", { name: "New source" }).click();
    const kind = page.getByLabel("Kind");
    await kind.waitFor();
    assert.ok((await kind.locator("option").count()) >= 2, "the adapter kinds come from the server");
    await kind.selectOption({ index: 1 });
    assert.ok((await page.locator("form input").count()) > 5, "the adapter's own fields are drawn");
    await ctx.close();
  });
  it("keeps the event log reachable", async () => {
    const { page, ctx } = await open("/activity/events");
    await page.locator("main").getByRole("link", { name: "event sources" }).waitFor();
    await ctx.close();
  });
});

describe("Clearances", () => {
  it("has the filter for what waits on me", async () => {
    const { page, ctx } = await open("/activity/approvals");
    await page.getByRole("button", { name: /^Waiting on me/ }).click();
    await page.waitForTimeout(300);
    assert.match(page.url(), /show=me/);
    await ctx.close();
  });
});
