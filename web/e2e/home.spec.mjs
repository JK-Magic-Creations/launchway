// End-to-end: the grouped sidebar and the Home dashboard, in a real browser against a throwaway server with demo data.
import assert from "node:assert/strict";
import { after, before, beforeEach, describe, it } from "node:test";
import { AXE_TAGS, axeSource, chromePath, server } from "../scripts/a11y-lib.mjs";

const { url } = server();
let browser;
const errors = [];
const API = (path, init = {}) => fetch(url + path, { ...init, headers: { "X-Launchway-CSRF": "1", "Content-Type": "application/json", ...(init.headers ?? {}) } });

before(async () => {
  const { chromium } = await import("playwright-core");
  browser = await chromium.launch({ executablePath: chromePath(), args: process.env.LAUNCHWAY_E2E_NO_SANDBOX ? ["--no-sandbox"] : [] });
});
after(async () => { await browser?.close(); });
// Every test starts from the role default, as a person who never arranged their Home.
beforeEach(async () => { await API("/api/v1/me/dashboard", { method: "DELETE" }); await API("/api/v1/dashboards/roles/developer", { method: "DELETE" }); });

/** A person: the demo server's user is an administrator; role patches what /api/v1/me says, so the page behaves as that role. */
const PEOPLE = {
  administrator: null,
  developer: { admin: false, groups: [], runners: true, roles: { "shop-api": "operator", "shop-web": "operator" } },
  "team-lead": { admin: false, groups: ["platform-leads"], runners: true, roles: { "shop-api": "operator" } },
  approver: { admin: false, groups: ["release-approvers"], runners: false, roles: { "shop-api": "viewer", "shop-web": "viewer" } },
};
async function open(path = "/", { role = "administrator", width = 1440, height = 900 } = {}) {
  const ctx = await browser.newContext({ viewport: { width, height }, reducedMotion: "reduce", bypassCSP: true });
  const page = await ctx.newPage();
  page.on("console", (m) => { if (m.type() === "error") errors.push(`${path}: ${m.text()}`); });
  page.on("pageerror", (e) => errors.push(`${path}: ${e.message}`));
  const patch = PEOPLE[role];
  if (patch) await page.route("**/api/v1/me", async (r) => { const res = await r.fetch(); r.fulfill({ response: res, json: { ...(await res.json()), ...patch } }); });
  await page.goto(url + path);
  await page.waitForSelector("main");
  return { page, ctx };
}
const ids = (page) => page.$$eval("[data-widget]", (els) => els.map((e) => e.getAttribute("data-widget")));
const settled = async (page) => { await page.waitForSelector(".hgrid [data-widget]"); await page.waitForFunction(() => !document.querySelector(".wskel"), null, { timeout: 15000 }).catch(() => {}); };
/** Waits until what the server holds satisfies a check (the page keeps a change a moment after it is made). */
async function until(path, check, what) {
  for (let i = 0; i < 60; i++) {
    const body = await (await API(path)).json();
    if (check(body)) return body;
    await new Promise((r) => setTimeout(r, 150));
  }
  assert.fail("the server never held: " + what);
}
const mineLayout = async () => (await (await API("/api/v1/me/dashboard?role=administrator")).json());

describe("the sidebar", () => {
  it("opens the right page for each item", async () => {
    const { page, ctx } = await open("/");
    const want = { home: "/", projects: "/units", repositories: "/repositories", pipelines: "/pipelines", flights: "/activity", clearances: "/activity/approvals", launches: "/deployments",
      artifacts: "/depot", work: "/work", insights: "/activity/insights", activity: "/activity/events", library: "/library", access: "/settings/access", settings: "/settings", learn: "/learn" };
    for (const [id, path] of Object.entries(want)) {
      await page.locator(`nav[aria-label="Areas"] a[data-nav="${id}"], .mn-foot a[data-nav="${id}"]`).click();
      await page.waitForFunction((p) => location.pathname === p, path);
      await page.waitForSelector("main h1, main h2, main .page, main p");
      assert.equal(await page.locator(`a[data-nav="${id}"]`).getAttribute("aria-current"), "page", `${id} is marked as the current page`);
    }
    await ctx.close();
  });
  it("is grouped, shows the clearances waiting on the person, and hides pages that are not built", async () => {
    const { page, ctx } = await open("/");
    const groups = await page.$$eval(".mainnav .grp", (e) => e.map((x) => x.textContent));
    assert.deepEqual(groups, ["Plan and measure", "Operate", "Admin"]);
    assert.ok((await page.locator('a[data-nav="clearances"] .mn-badge').textContent()).trim() >= "1");
    assert.equal(await page.locator('.mainnav a[href^="/traffic"], .mainnav a[href^="/changes"]').count(), 0);
    assert.ok(await page.locator(".mn-foot .um-who b").textContent(), "the signed-in person is named");
    await ctx.close();
  });
  it("collapses to icons, and remembers it", async () => {
    const { page, ctx } = await open("/");
    await page.locator('[data-act="collapse"]').click();
    await page.waitForSelector(".app.nav-collapsed");
    await page.reload(); await page.waitForSelector("main");
    assert.equal(await page.locator(".app.nav-collapsed").count(), 1, "still folded after a reload");
    assert.ok((await page.locator('a[data-nav="flights"]').getAttribute("title")), "an icon has a name");
    await page.locator('[data-act="collapse"]').click();
    await page.waitForSelector(".app:not(.nav-collapsed)");
    await ctx.close();
  });
  it("closes the Guide by default, opens it from Help, and remembers", async () => {
    const { page, ctx } = await open("/");
    assert.equal(await page.locator("aside.rail").count(), 0);
    await page.locator('[data-act="guide"]').click();
    await page.waitForSelector("aside.rail");
    await page.reload(); await page.waitForSelector("main");
    assert.equal(await page.locator("aside.rail").count(), 1, "open state is remembered");
    await page.locator('[data-act="guide"]').click();
    await ctx.close();
  });
  it("opens the search with Ctrl+K and with the slash key", async () => {
    const { page, ctx } = await open("/");
    await page.keyboard.press("Control+K");
    await page.waitForSelector('[role="dialog"] [role="combobox"]');
    await page.keyboard.press("Escape");
    await page.keyboard.press("/");
    await page.waitForSelector('[role="dialog"] [role="combobox"]');
    await ctx.close();
  });
  it("is a drawer on a phone, with the bottom bar", async () => {
    const { page, ctx } = await open("/", { width: 390, height: 844 });
    assert.equal(await page.locator(".mainnav").isVisible(), false);
    await page.locator('[data-act="menu"]').click();
    await page.locator('.mainnav a[data-nav="launches"]').click();
    await page.waitForFunction(() => location.pathname === "/deployments");
    assert.equal(await page.locator(".mainnav").isVisible(), false, "the drawer closes on a link");
    assert.ok(await page.locator(".tabbar").isVisible());
    await ctx.close();
  });
});

describe("Home", () => {
  for (const role of ["developer", "team-lead", "approver", "administrator"]) {
    it(`starts from the default of the ${role}`, async () => {
      const { page, ctx } = await open("/", { role });
      await settled(page);
      const res = await (await API(`/api/v1/me/dashboard?role=${role}`)).json();
      const want = res.default.widgets.map((w) => w.id);
      // Widgets that have nothing to show for this person are left out until they are being arranged.
      const got = await ids(page);
      assert.deepEqual(got, want.filter((id) => got.includes(id)), "the order of the default");
      // Drift guard: a widget the server's default names that the page cannot draw would be missing here. Only the two that hide
      // themselves for a person (Finish setting up once setup is done or for a non-administrator, Queue and Runners without Runners) may be.
      const hides = ["setup", "queue"];
      assert.deepEqual(want.filter((id) => !hides.includes(id) && !got.includes(id)), [], `every widget of the default is drawn: ${got} of ${want}`);
      assert.equal(await page.locator("main").getByText(/This widget is not in this version/).count(), 0);
      const first = want[0];
      assert.equal(got[0], first);
      await ctx.close();
    });
  }
  it("has no Add buttons, no old sections and no Guide column", async () => {
    const { page, ctx } = await open("/");
    await settled(page);
    const text = await page.locator("main").innerText();
    assert.doesNotMatch(text, /By category|Explore|Pick up where you left off/);
    assert.equal(await page.getByRole("button", { name: /Add a (Flight|Squadron|Project)/ }).count(), 0);
    assert.equal(await page.locator("aside.rail").count(), 0);
    await ctx.close();
  });
  it("arranges: drag, resize, remove, add from the catalog, and reset", async () => {
    const { page, ctx } = await open("/");
    await settled(page);
    await page.getByRole("button", { name: /Customize/ }).click();
    const before = await ids(page);
    // drag the second widget onto the first
    await page.locator(`[data-widget="${before[1]}"]`).dragTo(page.locator(`[data-widget="${before[0]}"]`));
    assert.deepEqual((await ids(page)).slice(0, 2), [before[1], before[0]]);
    // resize
    const title = await page.locator(`[data-widget="needs"] h2`).first().innerText();
    await page.getByRole("button", { name: new RegExp(`^Full width: ${title.replace(/\d+$/, "").trim()}`) }).click();
    assert.match(await page.locator('[data-widget="needs"]').getAttribute("class"), /\bl\b/);
    // remove
    const last = (await ids(page)).at(-1);
    await page.getByRole("button", { name: /^Remove / }).last().click();
    assert.ok(!(await ids(page)).includes(last));
    const fewer = (await ids(page)).length;
    // add from the catalog
    await page.getByRole("button", { name: /Add widget/ }).click();
    await page.getByRole("dialog", { name: "Add a widget" }).getByRole("button", { name: /^Add / }).first().click();
    assert.equal((await ids(page)).length, fewer + 1, "a widget was added");
    // it is kept on the server, for the person
    await until("/api/v1/me/dashboard", (d) => d.customized === true, "the person's own arrangement");
    await page.reload(); await settled(page);
    assert.equal((await mineLayout()).customized, true);
    // reset
    await page.getByRole("button", { name: /Customize/ }).click();
    await page.getByRole("button", { name: "Reset to my role's default" }).click();
    await until("/api/v1/me/dashboard", (d) => d.customized === false, "the role default again");
    await page.getByRole("button", { name: "Done" }).click();
    await page.waitForFunction(() => !document.querySelector(".page.editing"));
    const after = await ids(page);
    assert.deepEqual(after, before.filter((id) => after.includes(id)), "back to the order of the role default");
    assert.ok(after.length >= before.length - 3, "and what has something to show is back");
    await ctx.close();
  });
  it("moves a widget with the arrow keys and keeps the focus on it", async () => {
    const { page, ctx } = await open("/");
    await settled(page);
    await page.getByRole("button", { name: /Customize/ }).click();
    const before = await ids(page);
    await page.locator(`[data-widget="${before[0]}"]`).focus();
    await page.keyboard.press("ArrowRight");
    assert.deepEqual((await ids(page)).slice(0, 2), [before[1], before[0]]);
    assert.equal(await page.evaluate(() => document.activeElement?.getAttribute("data-widget")), before[0]);
    await page.keyboard.press("ArrowLeft");
    assert.deepEqual(await ids(page), before);
    await ctx.close();
  });
  it("lets an administrator arrange the default of a role, and a person then starts from it", async () => {
    const { page, ctx } = await open("/");
    await settled(page);
    await page.getByRole("button", { name: /Customize/ }).click();
    await page.getByLabel("Arranging").selectOption("developer");
    await page.waitForSelector('[data-widget="running"]'); // the developer's own widgets are drawn
    await page.getByRole("button", { name: /^Remove / }).first().click();
    await until("/api/v1/dashboards/roles/developer", (d) => d.customized === true, "the changed default of the role");
    const dev = await (await API("/api/v1/me/dashboard?role=developer")).json();
    assert.equal(dev.customized, false);
    assert.equal(dev.layout.widgets.length, dev.default.widgets.length);
    await ctx.close();
  });
  it("changes what every widget lists with the page's one viewing choice, and keeps it", async () => {
    const { page, ctx } = await open("/");
    await settled(page);
    // No card has a select of its own; the title row has one group of three.
    assert.equal(await page.locator("select.wscope").count(), 0);
    const group = page.getByRole("group", { name: "Whose things Home shows" });
    assert.equal(await group.getByRole("button", { pressed: true }).count(), 1);
    const asked = [];
    page.on("request", (r) => { if (r.url().includes("/api/v1/")) asked.push(r.url()); });
    const current = await group.getByRole("button", { pressed: true }).innerText();
    const other = current === "Mine" ? "Everything I can see" : "Mine";
    const view = other === "Mine" ? "mine" : "all";
    await group.getByRole("button", { name: other }).click();
    await page.waitForFunction(() => document.querySelector(".wskel") === null);
    for (const path of ["/api/v1/home?view=", "/api/v1/units?view="]) assert.ok(asked.some((u) => u.includes(path + view)), `${path}${view} was asked for: ${asked}`);
    await until("/api/v1/me/dashboard", (d) => d.layout.viewing === view, "the viewing");
    await page.reload(); await settled(page);
    assert.equal(await group.getByRole("button", { pressed: true }).innerText(), other, "the choice survives a reload");
    await ctx.close();
  });
  it("has no accessibility violations, drawing or arranging, in light and dark", async () => {
    const axe = axeSource();
    for (const scheme of ["light", "dark"]) {
      const ctx = await browser.newContext({ viewport: { width: 1440, height: 900 }, colorScheme: scheme, reducedMotion: "reduce", bypassCSP: true });
      const page = await ctx.newPage();
      await page.goto(url + "/"); await settled(page);
      for (const arranging of [false, true]) {
        if (arranging) await page.getByRole("button", { name: /Customize/ }).click();
        await page.addScriptTag({ content: axe });
        const found = await page.evaluate(async (tags) => (await window.axe.run(document, { runOnly: { type: "tag", values: tags }, resultTypes: ["violations"] })).violations.map((v) => `${v.id}: ${v.nodes.map((n) => n.target.join(" ")).slice(0, 3).join(" | ")}`), AXE_TAGS);
        assert.deepEqual(found, [], `${scheme}${arranging ? ", arranging" : ""}`);
      }
      await ctx.close();
    }
  });
  it("draws the grid one column wide on a phone", async () => {
    const { page, ctx } = await open("/", { width: 390, height: 844 });
    await settled(page);
    const cols = await page.$eval(".hgrid", (g) => getComputedStyle(g).gridTemplateColumns.split(" ").length);
    assert.equal(cols, 1);
    assert.equal(await page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth) <= 1, true, "no sideways scrolling");
    await ctx.close();
  });
});

it("wrote nothing to the console as an error", () => { assert.deepEqual(errors, []); });
