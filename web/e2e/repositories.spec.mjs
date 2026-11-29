// End-to-end: the Repositories list (both ways in) and one repository's pages, in a real browser against a throwaway
// server with demo data (scripts/a11y-server.sh). The demo has three Repositories (shop-api, shop-web, shop-docs), a
// Project "shop" holding shop-api, and a hosted repository launchway/shop with two commits on main and a branch "fix".
import assert from "node:assert/strict";
import { after, before, describe, it } from "node:test";
import { chromePath, server } from "../scripts/a11y-lib.mjs";

const { url } = server();
const HOSTED = "launchway/shop";
let browser;
const errors = [];

before(async () => {
  const { chromium } = await import("playwright-core");
  browser = await chromium.launch({ executablePath: chromePath(), args: process.env.LAUNCHWAY_E2E_NO_SANDBOX ? ["--no-sandbox"] : [] });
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
const names = (page) => page.$$eval('[role="table"][aria-label="Repositories"] .lk-text > a:first-child', (a) => a.map((x) => x.textContent));
// The views are links in a labelled nav; a name then its count reads "All, 4": the names only.
const VIEWS = 'nav[aria-label^="Which"]';
const tabNames = (page) => page.$$eval(`${VIEWS} a`, (t) => t.map((x) => x.firstChild.textContent));
const view = (page, name) => page.locator(`${VIEWS} a`).filter({ hasText: new RegExp(`^${name}`) });

describe("the Repositories list from the sidebar", () => {
  it("lists every repository with its Project and status, with the tabs of this way in", async () => {
    const { page, ctx } = await open("/");
    await page.locator('a[data-nav="repositories"]').click();
    await page.waitForFunction(() => location.pathname === "/repositories");
    await page.waitForSelector('[role="table"][aria-label="Repositories"]');
    const got = await names(page);
    for (const n of ["shop-api", "shop-web", "shop-docs", HOSTED]) assert.ok(got.includes(n), `${n} is listed: ${got}`);
    assert.deepEqual(await tabNames(page), ["All", "Mine", "Starred", "Last visited", "Unassigned"]);
    assert.ok(await page.locator('.lk-row:has-text("shop-api") .rl-tag.home:has-text("shop")').count(), "shop-api is in the Project shop");
    assert.ok(await page.locator('.lk-row:has-text("shop-api") .vchip').first().textContent(), "a status in words");
    assert.ok(await page.getByRole("button", { name: "New repository", exact: true }).count(), "the one primary action is offered");
    await page.getByRole("button", { name: "More actions" }).click();
    for (const b of ["Import", "Connect a Git host"]) assert.ok(await page.getByRole("menuitem", { name: b, exact: true }).count(), `${b} is in the More menu`);
    await page.keyboard.press("Escape");
    assert.equal(await page.getByRole("menuitem").count(), 0, "Escape closes the menu");
    for (const h of ["Last Flight", "Pull requests", "Status"]) assert.ok(await page.getByRole("columnheader", { name: h }).count(), `${h} is a column`);
    assert.ok(await page.locator(".lk-row:has-text(\"shop-api\")").getByRole("button", { name: "More for shop-api" }).count(), "the row has its more menu");
    assert.match(await page.locator(".lk-showing").textContent(), /^Showing 1 to \d+ of \d+ repositories$/);
    await ctx.close();
  });
  it("filters by tab and sorts the failing ones first, and keeps the choices in the address", async () => {
    const { page, ctx } = await open("/repositories");
    await page.waitForSelector('[role="table"]');
    await view(page, "Unassigned").click();
    await page.waitForFunction(() => location.search.includes("tab=unassigned"));
    const un = await names(page);
    assert.ok(!un.includes("shop-api"), "a repository in a Project is not unassigned");
    assert.ok(un.includes("shop-web"));
    await view(page, "All").click();
    await page.selectOption('select[aria-label="Sort"]', "failing");
    await page.waitForFunction(() => location.search.includes("sort=failing"));
    await page.waitForFunction(() => document.querySelector('.lk-row .lk-text a')?.textContent === "shop-api");
    await page.fill('input[aria-label="Filter repositories"]', "docs");
    await page.waitForFunction(() => document.querySelectorAll(".lk-row").length === 1);
    await page.reload(); await page.waitForSelector('[role="table"]');
    assert.equal(await page.inputValue('input[aria-label="Filter repositories"]'), "docs", "the filter is in the address");
    await ctx.close();
  });
  it("keeps the view in the address, pages with numbers and works on a phone", async () => {
    const { page, ctx } = await open("/repositories?sort=name&host=Hosted%20here&page=1", { width: 390, height: 800 });
    await page.waitForSelector('[role="table"]');
    assert.equal(await page.inputValue('select[aria-label="Sort"]'), "name", "the sort comes from the address");
    assert.ok(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth), "no sideways scroll at 390 px");
    assert.ok(await page.evaluate(() => document.querySelector(".lk-head").getBoundingClientRect().width <= 1), "the header row is visually hidden but still there for screen readers");
    assert.ok(await page.evaluate(() => document.querySelector(".lk-head th")?.textContent), "the column names stay in the table");
    await page.keyboard.press("/");
    assert.notEqual(await page.evaluate(() => document.activeElement?.getAttribute("aria-label")), "Filter repositories", "/ is the do bar's, not the list's");
    await ctx.close();
  });
  it("keeps the do bar's / working on the list, and a search waits for a pause before it changes the address", async () => {
    const { page, ctx } = await open("/repositories");
    await page.waitForSelector('[role="table"]');
    await page.keyboard.press("/");
    await page.waitForFunction(() => !!document.querySelector('[role="dialog"], .dobar input, [data-layer="do"]') || document.activeElement?.tagName === "INPUT");
    assert.notEqual(await page.evaluate(() => document.activeElement?.getAttribute("aria-label")), "Filter repositories");
    await page.keyboard.press("Escape");
    await page.locator('input[aria-label="Filter repositories"]').pressSequentially("shop-d", { delay: 20 });
    assert.ok(!(await page.evaluate(() => location.search)).includes("q="), "not yet in the address while typing");
    await page.waitForFunction(() => location.search.includes("q=shop-d"));
    await ctx.close();
  });
  it("opens a repository from its row", async () => {
    const { page, ctx } = await open("/repositories");
    await page.getByRole("link", { name: HOSTED, exact: true }).click();
    await page.waitForFunction((p) => location.pathname === `/repositories/${p}`, HOSTED);
    await page.waitForSelector(`main h1`);
    await ctx.close();
  });
});

describe("the Repositories list from a Project", () => {
  it("has the shell trail, only that Project's repositories and the tabs of this way in", async () => {
    const { page, ctx } = await open("/units/shop/repositories");
    await page.waitForSelector('[role="table"][aria-label="Repositories"]');
    assert.deepEqual(await names(page), ["shop-api"]);
    assert.match(await page.locator('nav[aria-label="You are here"]').textContent(), /Projects\s*shop\s*Repositories/, "the shell's trail names the Project");
    assert.equal(await page.locator('nav[aria-label="Trail"]').count(), 0, "one trail, not two");
    assert.ok(!/\bCode\b/.test(await page.locator('nav[aria-label="You are here"]').textContent()), "no retired section name in the trail");
    assert.deepEqual(await tabNames(page), ["All", "Failing"]);
    assert.ok(await page.getByText("In this Project", { exact: true }).count());
    assert.ok(await page.getByRole("link", { name: "Add a repository" }).count());
    await view(page, "Failing").click();
    await page.waitForFunction(() => location.search.includes("tab=failing"));
    assert.deepEqual(await names(page), ["shop-api"], "shop-api failed in the demo");
    await ctx.close();
  });
});

describe("one repository", () => {
  const TABS = ["Overview", "Code", "Commits", "Branches", "Pull requests", "Pipelines", "Flights", "Releases", "Security", "Tests", "Insights", "Settings"];
  it("has the head and the tabs, and each tab opens its page", async () => {
    const { page, ctx } = await open(`/repositories/${HOSTED}`);
    await page.waitForSelector('[data-widget="readme"]');
    assert.deepEqual(await page.$$eval('nav[aria-label="Repository"] a', (a) => a.map((x) => x.textContent)), TABS);
    for (const b of ["Star", "Clone"]) assert.ok(await page.getByRole("button", { name: new RegExp(b) }).count(), `${b} is in the head`);
    assert.ok(await page.locator(".repo-head .vchip").count(), "the health is in the head");
    for (const w of ["readme", "about", "pipeline-note", "pulls", "activity", "deps", "contributors"]) assert.ok(await page.locator(`[data-widget="${w}"]`).count(), `the ${w} card (this repository has no pipeline)`);
    for (const [tab, path] of [["Code", "code"], ["Commits", "commits"], ["Branches", "branches"], ["Pull requests", "pulls"], ["Pipelines", "pipelines"], ["Flights", "flights"],
      ["Releases", "releases"], ["Security", "security"], ["Tests", "tests"], ["Insights", "insights"], ["Settings", "settings"], ["Overview", ""]]) {
      await page.locator('nav[aria-label="Repository"]').getByRole("link", { name: tab, exact: true }).click();
      await page.waitForFunction((p) => location.pathname === p, `/repositories/${HOSTED}${path ? "/" + path : ""}`);
      await page.waitForSelector(`nav[aria-label="Repository"] a[aria-current="page"]:has-text("${tab}")`);
      await page.waitForSelector("main h2");
    }
    await ctx.close();
  });
  it("shows commits of the default branch grouped by day, and of another branch when chosen", async () => {
    const { page, ctx } = await open(`/repositories/${HOSTED}/commits`);
    await page.waitForSelector('section[aria-label^="Commits of"]');
    assert.match(await page.getByRole("button", { name: /Switch branch or tag/ }).getAttribute("aria-label"), /main/);
    assert.ok(await page.locator('section[aria-label="Commits of Today"]').count(), "grouped by day");
    const subjects = await page.$$eval(".commit-list .msg-link", (a) => a.map((x) => x.textContent));
    assert.ok(subjects.includes("Add Total, rounding each line first") && subjects.includes("Start the shop"), subjects.join(" | "));
    assert.ok(await page.getByRole("button", { name: /Copy the commit name/ }).count(), "copy the name");
    assert.ok(await page.getByRole("link", { name: /Browse files at/ }).count(), "browse files at a commit");
    // Another branch, by the address (a branch name is never ambiguous in the query).
    await page.goto(`${url}/repositories/${HOSTED}/commits?ref=fix`);
    await page.waitForSelector('section[aria-label^="Commits of"]');
    assert.match(await page.getByRole("button", { name: /Switch branch or tag/ }).getAttribute("aria-label"), /fix/);
    assert.ok((await page.$$eval(".commit-list .msg-link", (a) => a.map((x) => x.textContent))).includes("Fix the readme"));
    // The author filter narrows what is loaded.
    await page.selectOption("#cm-author", "Priya Nair");
    await page.waitForFunction(() => document.querySelectorAll(".commit-list li").length === 1 || document.querySelector(".empty, [class*=empty]"));
    // A commit opens with its Flights.
    await page.goto(`${url}/repositories/${HOSTED}/commits`);
    await page.waitForSelector(".commit-list .msg-link");
    await page.locator(".commit-list .msg-link").first().click();
    await page.waitForFunction(() => /\/commit\/[0-9a-f]{40}$/.test(location.pathname));
    await page.getByText(/Flights for this commit/).waitFor();
    await ctx.close();
  });
  it("lays the front page out like the design: no card stretched, About readable, one call to add a pipeline", async () => {
    const { page, ctx } = await open(`/repositories/${HOSTED}`);
    await page.waitForSelector('[data-widget="about"]');
    await page.waitForSelector('[data-widget="no-pipeline"]');
    const box = (w) => page.locator(`[data-widget="${w}"]`).boundingBox();
    const [readme, about, note, pulls] = await Promise.all(["readme", "about", "pipeline-note", "pulls"].map(box));
    assert.ok(readme.x < about.x && about.x < note.x, "the README is on the left, About and the note on the right");
    assert.ok(await page.locator('[data-widget="about"]').evaluate((e) => parseFloat(getComputedStyle(e).paddingLeft) >= 12), "a card's content is inset from its edge");
    assert.ok(Math.abs(about.height - note.height) <= 1, `cards of one row are as tall as each other: ${about.height} and ${note.height}`);
    assert.equal(await page.locator("section.readme").count(), 0, "the README is drawn once, not inside another card");
    assert.ok(about.height < 400, `About is compact, not ${about.height}px tall`);
    assert.ok(note.height < 300, `the pipeline note is compact, not ${note.height}px tall`);
    assert.ok(pulls.y >= about.y + about.height - 1 || pulls.x < about.x, "pull requests come below the first cards");
    // Values do not break inside words: the default branch is one line.
    assert.ok(await page.locator('[data-widget="about"] dd').first().evaluate((e) => e.getBoundingClientRect().height < 40), "a value is not one letter per line");
    assert.equal(await page.getByRole("link", { name: "Add a pipeline" }).count(), 1);
    assert.equal(await page.locator('[data-widget="flight"], [data-widget="security"], [data-widget="tests"]').count(), 0);
    assert.equal(await page.locator(".eyebrow").count(), 0, "no eyebrow above the name");
    assert.ok(await page.locator("header.repo-head").getByText("No Project").count(), "the Project is said plainly");
    assert.ok(await page.locator("header.repo-head").getByText("hosted on Launchway").count());
    assert.equal(await page.locator("h2.h-md", { hasText: /^Overview$/ }).count(), 0, "no second Overview title under the tabs");
    await ctx.close();
  });
  it("has settings in sections that open one by one", async () => {
    const { page, ctx } = await open(`/repositories/${HOSTED}/settings`);
    const nav = page.locator('nav[aria-label="Settings sections"]');
    await nav.waitFor();
    await nav.getByRole("link", { name: "Branch rules", exact: true }).waitFor(); // the sections that need a permission arrive after the first draw
    const labels = await nav.locator("a").allTextContents();
    for (const l of ["General", "Branch rules", "Pull requests and merging", "Code owners and reviewers", "Pipelines and triggers", "Environments allowed", "Secrets and variables", "Webhooks", "Deploy keys and access tokens", "Security scanning", "Mirroring", "Danger zone"])
      assert.ok(labels.includes(l), `${l} is a section: ${labels}`);
    assert.equal(await nav.locator('a[aria-current="page"]').textContent(), "General");
    for (const [label, section, text] of [["Branch rules", "branches", "Protected branches"], ["Webhooks", "hooks", "Add a webhook"], ["Deploy keys and access tokens", "keys", "Add a deploy key"], ["Mirroring", "mirroring", "Add a mirror"], ["Danger zone", "danger", "Archive and delete"]]) {
      await nav.getByRole("link", { name: label, exact: true }).click();
      await page.waitForFunction((s) => location.search === `?section=${s}`, section);
      await page.getByText(text).first().waitFor();
    }
    await ctx.close();
  });
  it("opens on a phone without scrolling sideways", async () => {
    const { page, ctx } = await open(`/repositories/${HOSTED}`, { width: 390, height: 844 });
    await page.waitForSelector('[data-widget="readme"]');
    assert.ok(await page.evaluate(() => document.documentElement.scrollWidth <= document.documentElement.clientWidth + 1), "no horizontal scroll");
    await ctx.close();
  });
});

describe("the browser console", () => {
  it("has no errors from any of these pages", () => {
    assert.deepEqual(errors, []);
  });
});
