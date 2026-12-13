// web-e2e: the built application in a real browser, against the test server (gates/serve.ts), which sends the headers of
// security-headers.json and answers with the contract's own examples. Every page reachable by a link is opened in light and
// dark, wide and narrow, and fails on: a console error or warning, an error in the page, a failed request, a request to another
// origin, an answer of 400 or more the scenario did not ask for, a content security policy violation, and any WCAG 2.2 AA
// violation axe-core finds. Then the shell's own behavior is checked: the server's state as the server answers, the request id
// of a refused request shown, the skip link, the focus after a move, the page for an unknown address.
//
// The browser is the one WEB_CHROME names, or else the one the installed playwright-core finds; nothing is downloaded. A
// machine without a browser fails this gate and says so.
import { readFileSync } from "node:fs";
import { createRequire } from "node:module";
import { type Browser, chromium, type Page } from "playwright-core";
import { bundle } from "./bundle.ts";
import { generate } from "./contract.ts";
import { fixture, gate, scratch } from "./lib.ts";
import { type Scenario, serve } from "./serve.ts";

const axeSource = readFileSync(createRequire(import.meta.url).resolve("axe-core/axe.min.js"), "utf8");
const wcag = ["wcag2a", "wcag2aa", "wcag21a", "wcag21aa", "wcag22aa"];
const views = [
  { name: "wide light", width: 1280, height: 800, scheme: "light" },
  { name: "wide dark", width: 1280, height: 800, scheme: "dark" },
  { name: "narrow light", width: 390, height: 844, scheme: "light" },
  { name: "narrow dark", width: 390, height: 844, scheme: "dark" },
] as const;

type Watch = { readonly findings: string[]; readonly expected: readonly string[] };

// watch records everything the page does wrong. expected are addresses whose failing answer the scenario asked for.
function watch(page: Page, origin: string, w: Watch): void {
  page.on("console", (m) => {
    const at = m.location().url;
    if ((m.type() === "error" || m.type() === "warning") && !w.expected.some((e) => at.endsWith(e))) {
      w.findings.push(`console ${m.type()}: ${m.text()}`);
    }
  });
  page.on("pageerror", (e) => w.findings.push(`error in the page: ${e.message}`));
  page.on("requestfailed", (r) => w.findings.push(`request failed: ${r.url()} (${r.failure()?.errorText ?? "?"})`));
  page.on("request", (r) => {
    if (!r.url().startsWith(origin) && !r.url().startsWith("data:")) {
      w.findings.push(`request to another origin: ${r.url()}`);
    }
  });
  page.on("response", (r) => {
    if (r.status() >= 400 && !w.expected.some((e) => r.url().endsWith(e))) {
      w.findings.push(`answer ${r.status()} for ${r.url()}`);
    }
  });
}

async function settle(page: Page): Promise<void> {
  await page.waitForLoadState("networkidle");
  await page.waitForFunction(() => document.querySelector('[role="status"] .spinner') === null, undefined, {
    timeout: 10000,
  });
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

// inspect opens each address in each view and returns everything found. It follows the links of the application from the first.
async function inspect(browser: Browser, origin: string, start: readonly string[], expected: readonly string[] = []) {
  const findings: string[] = [];
  const seen = new Set<string>();
  const queue = [...start];
  while (queue.length > 0) {
    const next = queue.shift() ?? "/";
    if (seen.has(next)) {
      continue;
    }
    seen.add(next);
    for (const view of views) {
      const context = await browser.newContext({
        viewport: { width: view.width, height: view.height },
        colorScheme: view.scheme,
      });
      const page = await context.newPage();
      const w: Watch = { findings: [], expected };
      watch(page, origin, w);
      await page.goto(origin + next);
      await settle(page);
      findings.push(...(await axe(page, `${next} (${view.name})`)));
      if (view.name === "wide light") {
        const links = await page.$$eval("a[href^='/']", (as) => as.map((a) => a.getAttribute("href") ?? "/"));
        queue.push(...links);
      }
      findings.push(...w.findings.map((f) => `${next} (${view.name}): ${f}`));
      await context.close();
    }
  }
  return { findings, seen };
}

async function opened(browser: Browser, origin: string, path: string): Promise<{ page: Page; w: Watch }> {
  const context = await browser.newContext();
  const page = await context.newPage();
  const w: Watch = { findings: [], expected: ["/v1/ready"] };
  watch(page, origin, w);
  await page.goto(origin + path);
  await settle(page);
  return { page, w };
}

async function text(page: Page, selector: string): Promise<string> {
  return (await page.locator(selector).first().textContent()) ?? "";
}

// behavior checks what the shell does, beyond what every page must not do.
async function behavior(browser: Browser, origin: string): Promise<string[]> {
  const out: string[] = [];
  const { page, w } = await opened(browser, origin, "/");
  if (!(await text(page, ".summary")).includes("running and ready")) {
    out.push("Home does not say the server is running and ready");
  }
  await page.keyboard.press("Tab");
  if ((await page.evaluate(() => document.activeElement?.textContent)) !== "Skip to content") {
    out.push("the first Tab does not reach the skip link");
  }
  await page.keyboard.press("Enter");
  if ((await page.evaluate(() => document.activeElement?.tagName)) !== "MAIN") {
    out.push("the skip link does not move the focus to the content");
  }
  await page.getByRole("link", { name: "This installation" }).first().click();
  await page.waitForURL(`${origin}/installation`);
  await settle(page);
  if ((await page.evaluate(() => document.activeElement?.tagName)) !== "H1") {
    out.push("after a move to another page the focus is not on its heading");
  }
  if (!(await page.title()).startsWith("This installation")) {
    out.push("the tab's title does not follow the page");
  }
  if ((await page.locator("tbody tr").count()) === 0) {
    out.push("This installation lists no operation of the contract");
  }
  await page.getByLabel("Find an operation").fill("no such operation at all");
  if ((await text(page, ".state.empty h2")) !== "No operation matches") {
    out.push("a filter that matches nothing does not say so");
  }
  out.push(...w.findings);
  const unknown = await opened(browser, origin, "/no/such/page");
  if ((await text(unknown.page, "h1")) !== "Page not found") {
    out.push("an unknown address does not show the page for it");
  }
  out.push(...unknown.w.findings);
  return out;
}

// notReady checks a refused request: the server answers readiness with its 503 example.
async function notReady(browser: Browser, dist: string): Promise<string[]> {
  const server = await serve(dist, { getReadiness: 503 } satisfies Scenario);
  try {
    const out: string[] = [];
    const { page, w } = await opened(browser, server.url, "/");
    if (!(await text(page, ".summary")).includes("not ready")) {
      out.push("Home does not say the server is not ready when readiness answers 503");
    }
    if (!(await text(page, ".state.error")).includes("Request id: 7d1e0c52-5d0a-4c0e-8b8b-0e3c2d9f6a10")) {
      out.push("the error shown for the refused readiness check does not carry the request id of the problem document");
    }
    out.push(...(await axe(page, "/ (not ready)")), ...w.findings);
    return out;
  } finally {
    await server.close();
  }
}

async function launch(): Promise<Browser> {
  const executablePath = process.env.WEB_CHROME;
  try {
    return await chromium.launch(executablePath === undefined ? {} : { executablePath });
  } catch (err) {
    console.error(
      `web-e2e: no browser could be started (${String(err).split("\n")[0]}). Set WEB_CHROME to a Chromium or Chrome, or provide the browser of playwright-core ${createRequire(import.meta.url)("playwright-core/package.json").version}; this gate downloads nothing.`,
    );
    process.exit(1);
  }
}

async function fixturePage(browser: Browser, name: string): Promise<string[]> {
  const server = await serve(fixture(name));
  try {
    return (await inspect(browser, server.url, ["/"])).findings;
  } finally {
    await server.close();
  }
}

generate();
const browser = await launch();
try {
  await gate(
    "web-e2e",
    [
      {
        name: "an inline script the policy refuses",
        findings: () => fixturePage(browser, "e2e/inline-script"),
        want: /Content Security Policy|console error/,
      },
      {
        name: "a console error",
        findings: () => fixturePage(browser, "e2e/console-error"),
        want: /console error: the fixture failed/,
      },
      {
        name: "an image with no text alternative",
        findings: () => fixturePage(browser, "e2e/no-alt"),
        want: /accessibility: image-alt/,
      },
      {
        name: "a request to another origin",
        findings: () => fixturePage(browser, "e2e/other-origin"),
        want: /another origin|Content Security Policy/,
      },
      { name: "a clean page", findings: () => fixturePage(browser, "e2e/clean"), want: null },
    ],
    async () => {
      const built = await bundle(scratch("e2e-dist"));
      const server = await serve(built.dist);
      try {
        const walked = await inspect(browser, server.url, ["/", "/no/such/page"]);
        console.log(`web-e2e: walked ${[...walked.seen].join(", ")} in ${views.length} views each`);
        return [...walked.findings, ...(await behavior(browser, server.url)), ...(await notReady(browser, built.dist))];
      } finally {
        await server.close();
      }
    },
  );
} finally {
  await browser.close();
}
