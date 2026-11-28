// The browser test of the Pipelines pages and the Flight page (make web-e2e): a real Chromium against a throwaway server
// with demo data (scripts/a11y-server.sh). It checks the table, a project's pipelines, the pipeline page's tabs, the
// running-now bar and recent strip, the Flight page's graph, minimap and Clearance buttons, and that no page logs an error.
import { launch, server } from "./a11y-lib.mjs";

const { url, runs } = server();
const browser = await launch();
const page = await (await browser.newContext({ viewport: { width: 1440, height: 900 } })).newPage();
const errors = [];
page.on("pageerror", (e) => errors.push(`${page.url()}: ${e.message}`));
page.on("console", (m) => { if (m.type() === "error" && !/favicon|Failed to load resource/.test(m.text())) errors.push(`${page.url()}: ${m.text()}`); });

const failures = [];
const check = (ok, what) => { if (!ok) failures.push(what); console.log(`${ok ? "ok  " : "FAIL"} ${what}`); };
const open = async (path) => {
  await page.goto(url + path);
  await page.waitForSelector("main", { timeout: 20000 });
  await page.waitForFunction(() => !document.querySelector(".loading"), null, { timeout: 20000 }).catch(() => {});
  await page.waitForTimeout(400);
};

// The table.
await open("/pipelines");
await page.waitForSelector("table.pp tbody tr.row", { timeout: 20000 });
check((await page.locator("table.pp tbody tr.row").count()) >= 3, "the table has a row for each pipeline");
check((await page.locator("table.pp tbody .pill").count()) >= 3, "every row has a status pill");
check((await page.locator("table.pp tbody tr.row .sd").count()) >= 1, "rows show the stage dots of the latest Flight");
check((await page.getByRole("link", { name: /^Open the latest Flight of / }).count()) >= 1, "a row can open its latest Flight");
check((await page.getByRole("button", { name: /^Run shop-api/ }).count()) >= 1, "a row has Run");
await page.getByRole("button", { name: /^Failing/ }).click();
await page.waitForTimeout(200);
check(page.url().includes("tab=failing") && (await page.locator("table.pp tbody tr.row").count()) >= 1, "the Failing tab keeps the failed pipelines and is in the address");
await page.getByRole("button", { name: /^All \d/ }).click();
await page.getByRole("button", { name: "Sort by name" }).click();
check(page.url().includes("sort=name"), "sorting by name is in the address");
await page.getByRole("button", { name: "Run shop-api / pipeline" }).click();
await page.waitForSelector("dialog[open]", { timeout: 10000 });
check(true, "Run opens the run form");
await page.keyboard.press("Escape");

// A project's pipelines.
await open("/units/shop/pipelines");
await page.waitForSelector("table.pp tbody tr.row", { timeout: 20000 });
check((await page.locator('nav[aria-label="Breadcrumb"]').innerText()).includes("Pipelines"), "project mode has the breadcrumb Projects, the project, Pipelines");
check((await page.locator("table.pp tbody tr.grp").count()) >= 1, "project mode groups the pipelines by repository");

// One pipeline.
await open("/projects/shop-api/pipelines/_default");
check((await page.getByRole("navigation", { name: "Recent Flights" }).getByRole("link").count()) >= 1, "the recent Flights strip has clickable tiles");
const now = page.locator(".pp-now a.btn-primary");
check(await now.count() === 1, "the running-now bar links to a Flight");
for (const [id, text] of [["apps", "Applications"], ["graph", "stages"], ["insights", "Duration trend"], ["ways", "By hand"], ["form", "Run form"], ["settings", "Concurrency"], ["flights", "Flight #"]]) {
  await page.locator(`[role=tab]#tab-${id}`).click();
  await page.waitForTimeout(500);
  check((await page.locator('[role="tabpanel"]').innerText()).includes(text), `the ${id} tab shows its panel`);
}
await now.click();
await page.waitForURL(/\/runs\//, { timeout: 10000 });
check(true, "the running-now bar opens the Flight");

// The Flight page.
await open(`/runs/${runs.RUN_WAITING}`);
await page.waitForSelector(".pg-canvas", { state: "visible", timeout: 20000 });
check((await page.locator(".pg-canvas").count()) === 1 && (await page.locator(".pg-stages li").count()) >= 1, "the Flight page has the stage graph above the tabs");
check(await page.getByRole("button", { name: "Clear for launch" }).isVisible(), "Clear for launch is visible while a Clearance waits");
check(await page.getByRole("button", { name: "Hold" }).isVisible(), "Hold is visible while a Clearance waits");
check(await page.getByRole("navigation", { name: "Steps of this Flight" }).isVisible(), "the steps are listed by stage");
await open(`/runs/${runs.RUN_FAILED}`);
check((await page.getByRole("button", { name: "Re-run" }).count()) >= 1, "a failed Flight offers Re-run");

await browser.close();
check(errors.length === 0, `no console errors${errors.length ? ":\n  " + errors.join("\n  ") : ""}`);
if (failures.length) { console.error(`\n${failures.length} check(s) failed`); process.exit(1); }
