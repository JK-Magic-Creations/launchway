// The checks of every routed page in a real browser, with the fixture session and fixture data of a build that shows sample data:
//  - composition (WD-10, WD-11, WD-14): the page's focal element, the one its brief names, is on the screen without scrolling, lies on a
//    thirds line in the left two thirds and the upper two thirds of the content area, is the only thing with focal weight on the first
//    screen, and its primary action is in the top right third; the first screen holds at most seven blocks;
//  - accessibility (WD-23, WD-32, WD-33, WD-60, WD-64): no axe violation in either theme at 390, 768 and 1440 px, no sideways scroll at
//    390, and every control reachable by keyboard in the order it is drawn;
//  - layout snapshots (WD-80): see layout.ts.
import { readFileSync } from "node:fs";
import { createRequire } from "node:module";
import path from "node:path";
import { type Browser, chromium, type Page } from "playwright-core";
import { type Brief, briefs, frontBrief, trashBrief } from "../src/pages/briefs.ts";
import { type Baseline, compare, type Snapshot, snapshotOf } from "./layout.ts";

const axeSource = readFileSync(createRequire(import.meta.url).resolve("axe-core/axe.min.js"), "utf8");
const wcag = ["wcag2a", "wcag2aa", "wcag21a", "wcag21aa", "wcag22aa"];
const fixedTime = new Date("2026-12-20T12:00:00Z");

/** The browser is the one WEB_CHROME names, or else the one the installed playwright-core finds; nothing is downloaded. */
export async function launch(args: readonly string[] = [], channel?: string): Promise<Browser> {
  const executablePath = process.env.WEB_CHROME;
  try {
    return await chromium.launch(
      executablePath === undefined
        ? { args: [...args], ...(channel === undefined ? {} : { channel }) }
        : { executablePath, args: [...args] },
    );
  } catch (err) {
    console.error(
      `web-e2e: no browser could be started (${String(err).split("\n")[0]}). Set WEB_CHROME to a Chromium or Chrome, or provide the browser of playwright-core ${createRequire(import.meta.url)("playwright-core/package.json").version}; this gate downloads nothing.`,
    );
    process.exit(1);
  }
}

/** A page of the application to open: its path in the brief list, and an address that has data. */
export type Target = {
  readonly path: string;
  readonly address: string;
  /** Addresses whose failing answer the page is meant to get (a signed-out page asks who is signed in and is told no). */
  readonly expected?: readonly string[];
  /** The name of the baseline, when it is not the page's path: a page drawn by the build that ships has its own. */
  readonly baseline?: string;
  /** The page is drawn by the build that ships, so what it requests is what a person's browser requests: the request budget applies. */
  readonly counted?: boolean;
  /** The address the app is loaded at, before the page is reached from inside it as a person reaches it: the requests counted are
   * then the page's own, not those of loading the app and asking who is signed in. A page with none is opened directly. */
  readonly from?: string;
  /** The brief, when the page's path has another face than the one its brief in the list describes. */
  readonly brief?: Brief;
};

/** The pages that the build that ships has, drawn against a server that answers the contract's own examples (an Organization "acme"): the
 * reads of its lists are real requests there, and are counted against the request budget. */
export const shippedTargets: readonly Target[] = [
  "/",
  "/repositories",
  "/pipelines",
  "/new-pipeline",
  "/learn",
  "/settings",
  "/account/ssh-keys",
  "/account/tokens",
  "/deploy-keys",
  "/stations",
]
  .map((p) => ({
    path: p,
    address: p,
    baseline: `shipped ${p}`,
    counted: true,
    from: p === "/" ? "/settings" : "/",
    expected: ["/v1/access/me"],
  }))
  .concat([
    // A repository's page on real data: the repository of the contract's own examples ("payments"), whose files, branches and commits
    // the test server answers with the contract's examples.
    {
      path: "/repositories/:repository",
      address: "/repositories/payments",
      baseline: "shipped /repositories/:repository",
      counted: true,
      from: "/",
      expected: ["/v1/access/me"],
    },
    // The other screens of a repository on real data, and the trash: each has a baseline of its own.
    ...[
      [
        "/repositories/:repository",
        "/repositories/payments?tab=commits&commit=0123456789abcdef0123456789abcdef01234567",
        "commit",
      ],
      ["/repositories/:repository", "/repositories/payments?tab=compare", "compare"],
      ["/repositories/:repository", "/repositories/payments?tab=settings", "settings"],
      ["/repositories/:repository", "/repositories/payments?tab=pulls", "pulls"],
      ["/repositories/:repository", "/repositories/payments?tab=pulls&pull=7", "pull"],
      ["/repositories/:repository", "/repositories/payments?do=new", "new-file"],
      ["/repositories", "/repositories?view=trash", "trash"],
    ].map(([path, address, screen]) => ({
      path: path as string,
      address: address as string,
      baseline: `shipped ${path} ${screen}`,
      ...(screen === "trash" ? { brief: trashBrief } : {}),
      counted: true,
      from: "/",
      expected: ["/v1/access/me"],
    })),
    // A pipeline's page and a run's page on real data: the pipeline "payments" and its run 7, as the contract's own examples give them.
    {
      path: "/pipelines/:pipeline",
      address: "/pipelines/payments",
      baseline: "shipped /pipelines/:pipeline",
      counted: true,
      from: "/",
      expected: ["/v1/access/me"],
    },
    {
      path: "/pipelines/:pipeline/runs/:number",
      address: "/pipelines/payments/runs/7",
      baseline: "shipped /pipelines/:pipeline/runs/:number",
      counted: true,
      from: "/",
      expected: ["/v1/access/me"],
    },
  ]);

/** Home once every first step is done, the last of them a teammate who was invited: the "Get started" card is gone. */
export const startedTarget: Target = {
  path: "/",
  address: "/",
  baseline: "shipped / started",
  counted: true,
  from: "/settings",
  expected: ["/v1/access/me"],
};

/** targets lists every routed page that a signed-in browser can open, with an address that has fixture data. The Organization of the
 * operator's pages is the one the test server's contract example names. */
export function targets(organization: string): readonly Target[] {
  const same = (path: string): Target => ({ path, address: path });
  return [
    same("/"),
    same("/repositories"),
    { path: "/repositories/:repository", address: "/repositories/checkout-api" },
    same("/pipelines"),
    same("/new-pipeline"),
    { path: "/pipelines/:pipeline", address: "/pipelines/checkout-build" },
    { path: "/pipelines/:pipeline/runs/:number", address: "/pipelines/catalog-build/runs/98" },
    same("/projects"),
    { path: "/projects/:project", address: "/projects/checkout" },
    { path: "/products/:product", address: "/products/retail-apps" },
    same("/learn"),
    same("/downloads"),
    same("/settings"),
    same("/account"),
    same("/account/ssh-keys"),
    same("/account/tokens"),
    same("/deploy-keys"),
    same("/identity-providers"),
    same("/stations"),
    same("/installation"),
    same("/api-explorer"),
    { path: "/api-explorer/:operation", address: "/api-explorer/getReadiness" },
    { path: "/o/:slug/members", address: "/o/acme/members" },
    { path: "/o/:slug/trail", address: "/o/acme/trail" },
    same("/operator/organizations"),
    same("/operator/organizations/new"),
    { path: "/operator/organizations/:id", address: `/operator/organizations/${organization}` },
    same("/operator/trail"),
    same("/operator/account"),
  ];
}

/** The pages that are drawn signed out: the forms that let a person in. They have no data and their focal is their form. */
export const signedOutTargets: readonly Target[] = [
  "/register",
  "/sign-in",
  "/setup",
  "/organization/sign-in",
  "/join",
  "/recover",
]
  .map((p) => ({ path: p, address: p, expected: ["/v1/access/me", "/v1/access/member/me"], counted: true }))
  .concat([
    // Opened by hand, with nothing a provider sent: the page says so, and what to do.
    {
      path: "/sign-in/return/:organization/:connection",
      address: "/sign-in/return/0190a1b2-c3d4-7e5f-8a9b-0c1d2e3f4a5b/0190a1b2-c3d4-7e5f-8a9b-0c1d2e3f4aa1",
      expected: ["/v1/access/me", "/v1/access/member/me"],
      counted: true,
    },
  ]);

/** The front page: what a visitor gets at "/", which has its own brief and its own baseline beside Home's. */
export const frontTarget: Target = {
  path: "/",
  address: "/",
  baseline: "front",
  brief: frontBrief,
  counted: true,
  expected: ["/v1/access/me", "/v1/access/member/me"],
};

/** coverage says which routed pages (the keys of the briefs) are not walked, and which walked pages have no brief: the two lists must be the
 * same, so that a page added to the application cannot be left out of the browser checks. */
export function coverage(walked: readonly string[], routed: readonly string[]): string[] {
  const walkedSet = new Set(walked);
  const routedSet = new Set(routed);
  return [
    ...routed.filter((p) => !walkedSet.has(p)).map((p) => `${p}: a routed page that the browser gate does not walk`),
    ...walked.filter((p) => !routedSet.has(p)).map((p) => `${p}: a page the browser gate walks that has no brief`),
  ];
}

/** coverageOfBriefs judges the pages walked here against the briefs. */
export function coverageOfBriefs(): string[] {
  const entrances = new Set(signedOutTargets.map((t) => t.path));
  const kinds = Object.entries(briefs).flatMap(([path, b]) =>
    (b.kind === "entrance") === entrances.has(path)
      ? []
      : [
          `${path}: the brief is ${b.kind === "entrance" ? "an entrance" : "not an entrance"}, and the walk says otherwise`,
        ],
  );
  return [
    ...coverage(
      [...targets("x"), ...signedOutTargets].map((t) => t.path),
      Object.keys(briefs),
    ),
    ...kinds,
  ];
}

async function settle(page: Page): Promise<void> {
  await page.waitForLoadState("networkidle");
  await page.waitForFunction(
    () => document.querySelector('[role="status"] .spinner, .state.loading') === null,
    undefined,
    { timeout: 10000 },
  );
}

/** open loads an address in a browser of the given size and scheme, with the clock held still and motion reduced, so that what is
 * drawn is the same each time. */
export async function open(
  browser: Browser,
  origin: string,
  address: string,
  view: { readonly width: number; readonly height: number; readonly scheme: "light" | "dark" },
  expected: readonly string[] = [],
  from?: string,
): Promise<{ page: Page; close: () => Promise<void>; findings: string[]; requests: () => number }> {
  const context = await browser.newContext({
    viewport: { width: view.width, height: view.height },
    colorScheme: view.scheme,
    reducedMotion: "reduce",
  });
  await context.clock.setFixedTime(fixedTime);
  const page = await context.newPage();
  const findings: string[] = [];
  // What a page costs is the requests it causes when it is opened from inside the app: the files it loads (the document, the scripts, the
  // style sheet; none, for a page reached by the app's own navigation) and the reads it makes. A request counts only if it started after
  // the count was reset, and the count is reset only when no request is in flight, so a request of the page before is never charged to
  // the page after.
  let files = 0;
  let reads = 0;
  const flying = new Set<unknown>();
  page.on("request", (r) => {
    if (r.url().startsWith("data:")) {
      return;
    }
    flying.add(r);
    if (r.url().includes("/v1/")) {
      reads += 1;
    } else {
      files += 1;
    }
  });
  page.on("requestfinished", (r) => flying.delete(r));
  page.on("requestfailed", (r) => flying.delete(r));
  /** quiet waits until no request is in flight and none has started for a quiet period, so that what a page asks for after it is drawn
   * (lists that read their rows, a read that follows another) has been asked for and answered. */
  const quiet = async (): Promise<void> => {
    const hush = 400;
    const until = Date.now() + 20000;
    let still = Date.now();
    let seenCount = files + reads;
    while (Date.now() < until) {
      await new Promise((resolve) => setTimeout(resolve, 50));
      if (flying.size > 0 || files + reads !== seenCount) {
        seenCount = files + reads;
        still = Date.now();
      } else if (Date.now() - still >= hush) {
        return;
      }
    }
  };
  /** shown waits until the page's focal element is drawn and the page is quiet. */
  const shown = async (): Promise<void> => {
    await settle(page);
    await page.waitForSelector("[data-focal]", { timeout: 10000 }).catch(() => undefined);
    await settle(page);
    await quiet();
  };
  page.on("pageerror", (e) => findings.push(`error in the page: ${e.message}`));
  page.on("console", (m) => {
    if (m.type() === "error" && !expected.some((e) => m.location().url.endsWith(e))) {
      findings.push(`console error: ${m.text()} (${m.location().url})`);
    }
  });
  await page.goto(origin + (from ?? address));
  // The page is drawn once its cards have read; a page that never shows a focal element is reported by the check that follows.
  await shown();
  if (from !== undefined) {
    // The page before is shown and has finished its own reads before the count starts, so this page is charged for itself only.
    files = 0;
    reads = 0;
    await page.evaluate((to) => {
      window.history.pushState(null, "", to);
      window.dispatchEvent(new Event("launchway:navigate"));
    }, address);
    await shown();
  }
  return { page, close: () => context.close(), findings, requests: () => files + reads };
}

type Box = { readonly left: number; readonly top: number; readonly right: number; readonly bottom: number };

type Seen = {
  readonly viewport: { readonly width: number; readonly height: number };
  readonly area: Box;
  readonly focal: readonly Box[];
  readonly action: Box | null;
  readonly weighty: number;
  readonly blocks: number;
};

/** seen measures the first screen of the open page: the content area, the focal element and the primary action by the selectors of
 * the page's brief, the elements of focal weight, and the number of blocks. A strip of tiles is one block. */
export async function seen(page: Page, focal: string, action: string | null): Promise<Seen> {
  return await page.evaluate(
    ([focalSelector, actionSelector]) => {
      const box = (el: Element): Box => {
        const r = el.getBoundingClientRect();
        return { left: r.left, top: r.top, right: r.right, bottom: r.bottom };
      };
      const main = document.querySelector("main");
      const style = main === null ? null : getComputedStyle(main);
      const m = main === null ? { left: 0, right: window.innerWidth, top: 0, bottom: window.innerHeight } : box(main);
      const pad = (name: "paddingLeft" | "paddingRight") => Number.parseFloat(style?.[name] ?? "0");
      const first = (el: Element) => el.checkVisibility() && el.getBoundingClientRect().top < window.innerHeight;
      const outer = (el: Element) =>
        el.parentElement?.closest("[data-kit='card'], [data-kit='tile'], [data-kit='focal']") === null;
      const blocks = [
        ...document.querySelectorAll("main [data-kit='card'], main [data-kit='tile'], main [data-kit='focal']"),
      ].filter((el) => first(el) && outer(el));
      const tiles = blocks.filter((el) => el.getAttribute("data-kit") === "tile").length;
      const actionEl = actionSelector === null ? null : document.querySelector(`main ${actionSelector}`);
      return {
        viewport: { width: window.innerWidth, height: window.innerHeight },
        area: { left: m.left + pad("paddingLeft"), top: m.top, right: m.right - pad("paddingRight"), bottom: m.bottom },
        focal: [...document.querySelectorAll(`main ${focalSelector}`)].map(box),
        action: actionEl === null ? null : box(actionEl),
        weighty: [...document.querySelectorAll("main [data-weight='focal']")].filter(first).length,
        blocks: blocks.length - Math.max(tiles - 1, 0),
      };
    },
    [focal, action] as const,
  );
}

// A thirds line is a third or two thirds of the content area's width; the slack is the share of the width a block may sit off one.
const slack = 0.07;
const maxBlocks = 7;

function onThirds(f: Box, area: Box): boolean {
  const width = area.right - area.left;
  const lead = (f.left - area.left) / width;
  const middle = ((f.left + f.right) / 2 - area.left) / width;
  const lines = [1 / 3, 2 / 3];
  const edge = Math.abs(lead) <= slack || lines.some((t) => Math.abs(lead - t) <= slack);
  return (edge || lines.some((t) => Math.abs(middle - t) <= slack)) && lead <= 2 / 3 + slack;
}

/** judge names every way the first screen breaks the composition rules. */
export function judge(
  where: string,
  s: Seen,
  focal: string,
  action: string | null,
  kind: "page" | "entrance" = "page",
  tall = false,
): string[] {
  const out: string[] = [];
  const [f] = s.focal;
  if (s.focal.length !== 1 || f === undefined) {
    return [`${where}: the focal element ${focal} is on the page ${s.focal.length} times, not once`];
  }
  const shown = tall ? Math.min(f.bottom - f.top, 320) : f.bottom - f.top;
  if (f.top < 0 || f.top + shown > s.viewport.height || f.left < 0 || f.right > s.viewport.width) {
    out.push(`${where}: the focal element ${focal} is not fully visible without scrolling`);
  }
  if (kind === "page" && !onThirds(f, s.area)) {
    out.push(`${where}: the focal element ${focal} is not on a thirds line, in the left two thirds`);
  }
  if (f.top > s.area.top + (s.viewport.height - s.area.top) * (2 / 3)) {
    out.push(`${where}: the focal element ${focal} is not in the upper two thirds of the screen`);
  }
  if (s.weighty > 1 || (s.weighty === 1 && s.focal.length === 1 && f.bottom < 0)) {
    out.push(`${where}: ${s.weighty} elements of the first screen have focal weight, not one`);
  }
  if (action !== null) {
    out.push(...judgeAction(where, s, action));
  }
  if (s.blocks > maxBlocks) {
    out.push(`${where}: the first screen holds ${s.blocks} blocks, more than ${maxBlocks}`);
  }
  return out;
}

function judgeAction(where: string, s: Seen, action: string): string[] {
  const a = s.action;
  if (a === null) {
    return [`${where}: the primary action ${action} is not on the page`];
  }
  const width = s.area.right - s.area.left;
  const right = ((a.left + a.right) / 2 - s.area.left) / width;
  const high = a.top <= s.viewport.height / 3;
  return right >= 2 / 3 - slack && high ? [] : [`${where}: the primary action ${action} is not in the top right third`];
}

type Requests = { readonly default: number; readonly pages: Readonly<Record<string, number>> };

/** The most requests a page makes while it opens (WD-71), from budgets.json: the requests the page itself causes when a person opens it
 * from inside the app (the reads of its data, and any file it loads), not the document, script and style sheet that the app loaded
 * before, nor the reads of the page the person came from. A page that is given its own number says why in the file. */
/** The most requests each page made while it opened in the last run, for the report that helps to set a budget. */
export const requestsSeen = new Map<string, number>();

const requestBudget = (
  JSON.parse(readFileSync(path.join(import.meta.dirname, "budgets.json"), "utf8")) as {
    requests: Requests;
  }
).requests;

function seenRequests(path: string, count: number): number {
  requestsSeen.set(path, Math.max(requestsSeen.get(path) ?? 0, count));
  return count;
}

/** overBudget names a page that made more requests than its budget allows. */
export function overBudget(where: string, path: string, count: number, budget: Requests): string[] {
  const cap = budget.pages[path] ?? budget.default;
  return count > cap ? [`${where}: ${count} requests while it opened, over its budget of ${cap} (WD-71)`] : [];
}

/** composition checks the first screen of a page at the sizes of a laptop and a desktop. */
export async function composition(browser: Browser, origin: string, t: Target): Promise<string[]> {
  const brief = t.brief ?? briefs[t.path];
  if (brief === undefined) {
    return [`${t.path}: the page has no brief`];
  }
  const out: string[] = [];
  for (const [width, height] of [
    [1440, 900],
    [1366, 768],
  ] as const) {
    const o = await open(browser, origin, t.address, { width, height, scheme: "light" }, t.expected, t.from);
    const where = `${t.path} at ${width}x${height}`;
    const first = await seen(o.page, brief.focal, brief.primaryAction);
    out.push(
      ...judge(where, first, brief.focal, brief.primaryAction, brief.kind, brief.tall),
      ...(t.counted === true
        ? overBudget(where, t.baseline ?? t.path, seenRequests(t.baseline ?? t.path, o.requests()), requestBudget)
        : []),
      ...o.findings,
    );
    await o.close();
  }
  return out;
}

async function axe(page: Page, where: string): Promise<string[]> {
  await page.evaluate(axeSource);
  const violations = await page.evaluate(async (tags) => {
    const loaded = (window as Window & { axe?: { run: (c: unknown, o: unknown) => Promise<unknown> } }).axe;
    if (loaded === undefined) {
      throw new Error("axe-core did not load in the page");
    }
    const r = (await loaded.run(document, { runOnly: { type: "tag", values: tags } })) as {
      violations: { id: string; help: string; nodes: { target: unknown }[] }[];
    };
    return r.violations.map((v) => `${v.id}: ${v.help} (${v.nodes.map((n) => JSON.stringify(n.target)).join(", ")})`);
  }, wcag);
  return violations.map((v) => `${where}: accessibility: ${v}`);
}

type Stop = { readonly name: string; readonly top: number; readonly left: number; readonly order: number };

/** controls lists what a keyboard can reach on the open page, in the order the page draws it, and marks each in the page so that it can be
 * told again when it has the focus. A group of radio buttons is one stop. */
async function controls(page: Page): Promise<readonly Stop[]> {
  return await page.evaluate(() => {
    const all = document.querySelectorAll(
      "a[href], button, input:not([type=hidden]), select, textarea, summary, [tabindex]:not([tabindex='-1'])",
    );
    const drawn = (el: Element) => el.checkVisibility({ visibilityProperty: true }) && el.closest("[inert]") === null;
    const stop = (el: Element) => {
      if (!(el instanceof HTMLInputElement) || el.type !== "radio") {
        return true;
      }
      const group = [...document.querySelectorAll<HTMLInputElement>(`input[type=radio][name="${el.name}"]`)];
      return (group.find((r) => r.checked) ?? group[0]) === el;
    };
    return [...all]
      .filter((el) => !el.matches(":disabled") && drawn(el) && stop(el))
      .map((el, order) => {
        el.setAttribute("data-kbd", String(order));
        const r = el.getBoundingClientRect();
        const text = el.getAttribute("aria-label") ?? el.textContent ?? el.getAttribute("name") ?? "";
        return {
          name: `${el.tagName.toLowerCase()} '${text.trim().slice(0, 32)}'`,
          top: r.top + scrollY,
          left: r.left,
          order,
        };
      });
  });
}

/** keyboard presses Tab through the open page and fails on a control that is never reached, a positive tabindex, and an order that
 * goes back up the page. */
export async function keyboard(page: Page, where: string): Promise<string[]> {
  const all = await controls(page);
  const out: string[] = [];
  if ((await page.locator("[tabindex]:not([tabindex='0']):not([tabindex^='-'])").count()) > 0) {
    out.push(`${where}: a control has a tabindex above zero, which puts it out of the order the page draws`);
  }
  await page.evaluate(() => {
    // The sequential focus starts at the top of the document, not where the page put the focus when it opened.
    document.body.setAttribute("tabindex", "-1");
    document.body.focus();
    document.body.removeAttribute("tabindex");
  });
  const reached: Stop[] = [];
  for (let i = 0; i < all.length + 1; i++) {
    await page.keyboard.press("Tab");
    const at = await page.evaluate(() => document.activeElement?.getAttribute("data-kbd") ?? null);
    const here = at === null ? undefined : all[Number(at)];
    if (here !== undefined && reached.includes(here)) {
      break;
    }
    if (here !== undefined) {
      reached.push(here);
    }
  }
  for (const s of all.filter((c) => !reached.includes(c))) {
    out.push(`${where}: ${s.name} cannot be reached by keyboard`);
  }
  const before = (i: number) => reached[i - 1]?.top ?? 0;
  const back = reached.filter((s, i) => i > 1 && s.top < before(i) - 48 && s.left <= (reached[i - 1]?.left ?? 0));
  for (const s of back.slice(0, 3)) {
    out.push(`${where}: the keyboard goes back up the page to ${s.name}`);
  }
  return out;
}

const themes = ["light", "dark"] as const;
const widths = [390, 768, 1440] as const;

/** accessibility opens the page in both themes at three widths and checks each. */
export async function accessibility(browser: Browser, origin: string, t: Target): Promise<string[]> {
  const out: string[] = [];
  for (const scheme of themes) {
    for (const width of widths) {
      const o = await open(
        browser,
        origin,
        t.address,
        { width, height: width === 390 ? 844 : 900, scheme },
        t.expected,
        t.from,
      );
      const where = `${t.path} (${scheme}, ${width})`;
      out.push(...(await axe(o.page, where)), ...o.findings.map((f) => `${where}: ${f}`));
      if (
        width === 390 &&
        (await o.page.evaluate(() => document.documentElement.scrollWidth > document.documentElement.clientWidth))
      ) {
        out.push(`${where}: the page scrolls sideways`);
      }
      if (width === 1440 && scheme === "light") {
        out.push(...(await keyboard(o.page, where)));
      }
      await o.close();
    }
  }
  return out;
}

/** layouts draws the page in both themes at 1440 and 390 and returns each snapshot, by "theme-width". */
export async function layouts(browser: Browser, origin: string, t: Target, shots?: string): Promise<Baseline> {
  const found: Record<string, Snapshot> = {};
  for (const scheme of themes) {
    for (const width of [1440, 390] as const) {
      const o = await open(
        browser,
        origin,
        t.address,
        { width, height: width === 390 ? 844 : 900, scheme },
        t.expected,
        t.from,
      );
      found[`${scheme}-${width}`] = await snapshotOf(o.page);
      if (shots !== undefined) {
        await o.page.screenshot({
          path: path.join(
            shots,
            `${(t.baseline ?? t.path).replaceAll("/", "_").replaceAll(" ", "")}.${scheme}-${width}.png`,
          ),
          fullPage: true,
        });
      }
      await o.close();
    }
  }
  return found;
}

/** differences names how a page's snapshots differ from its baseline. */
export function differences(path: string, baseline: Baseline | undefined, now: Baseline): string[] {
  if (baseline === undefined) {
    return [`${path}: it has no baseline: run the update command and review the new file`];
  }
  return Object.entries(now).flatMap(([key, snap]) => {
    const was = baseline[key];
    return was === undefined ? [`${path} (${key}): it has no baseline`] : compare(`${path} (${key})`, was, snap);
  });
}
