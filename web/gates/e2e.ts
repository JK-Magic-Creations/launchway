// web-e2e: the built application in a real browser, against the test server (gates/serve.ts), which sends the headers of
// security-headers.json and answers with the contract's own examples. Every page reachable by a link is opened in light and
// dark, wide and narrow (360 pixels, where nothing may make the page scroll sideways), and fails on: a console error or warning, an error in the page, a failed request, a request to another
// origin, an answer of 400 or more the scenario did not ask for, a content security policy violation, and any WCAG 2.2 AA
// violation axe-core finds. Then the shell's own behavior is checked: the server's state as the server answers, the request id
// of a refused request shown, the skip link, the focus after a move, the page for an unknown address. Then the operator's
// passkey ceremonies run against a virtual authenticator: first run, sign-in and the way back, adding a passkey, step-up,
// removing one, ending other sessions, a change refused from this address, signing out, a session that ended, and each
// refusal the contract declares for them. The signed-out sign-in and first-run pages are walked in every view as well.
//
// The browser is the one WEB_CHROME names, or else the one the installed playwright-core finds; nothing is downloaded. A
// machine without a browser fails this gate and says so. The ceremonies need a full Chromium (its headless shell has no
// virtual authenticator) and the contract's relying party: the browser resolves the host of the contract's example (rp.id) to
// the loopback address, and treats that one origin as secure, so the examples' options work unchanged.
import { generateKeyPairSync } from "node:crypto";
import { readFileSync } from "node:fs";
import { createRequire } from "node:module";
import { type Browser, chromium, type Locator, type Page } from "playwright-core";
import { parse } from "yaml";
import { bundle } from "./bundle.ts";
import { generate } from "./contract.ts";
import { contractPath, fixture, gate, scratch } from "./lib.ts";
import { type Scenario, serve } from "./serve.ts";

const axeSource = readFileSync(createRequire(import.meta.url).resolve("axe-core/axe.min.js"), "utf8");
const wcag = ["wcag2a", "wcag2aa", "wcag21a", "wcag21aa", "wcag22aa"];
const views = [
  { name: "wide light", width: 1280, height: 800, scheme: "light" },
  { name: "wide dark", width: 1280, height: 800, scheme: "dark" },
  { name: "narrow light", width: 360, height: 780, scheme: "light" },
  { name: "narrow dark", width: 360, height: 780, scheme: "dark" },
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
      if (await page.evaluate(() => document.documentElement.scrollWidth > document.documentElement.clientWidth)) {
        findings.push(`${next} (${view.name}): the page scrolls sideways`);
      }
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

async function launch(args: readonly string[] = [], channel?: string): Promise<Browser> {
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

// What the ceremonies take from the contract's examples: the relying party, the passkey that step-up allows, and the passkey
// and the session whose refusals a flow expects. The browser
// resolves the relying party's host to the test server, and the virtual authenticator holds that passkey, so the examples'
// options work as they are.
function examples(): {
  readonly rpId: string;
  readonly allowed: string;
  readonly user: string;
  readonly passkey: string;
  readonly session: string;
} {
  const c = parse(readFileSync(contractPath, "utf8")) as Record<string, unknown>;
  const at = (v: unknown, ...keys: (string | number)[]): unknown =>
    keys.reduce(
      (o, k) => (typeof o === "object" && o !== null ? (o as Record<string | number, unknown>)[k] : undefined),
      v,
    );
  const ok = (p: string, m: string) =>
    at(c, "paths", p, m, "responses", "200", "content", "application/json", "example");
  const rpId = at(ok("/v1/access/setup/start", "post"), "rp", "id");
  const user = at(ok("/v1/access/setup/start", "post"), "user", "id");
  const allowed = at(ok("/v1/access/step-up/start", "post"), "options", "allowCredentials", 0, "id");
  const passkey = at(ok("/v1/access/passkeys", "get"), "passkeys", 0, "id");
  const sessions = at(ok("/v1/access/sessions", "get"), "sessions");
  const other = Array.isArray(sessions)
    ? at(
        sessions.find((x) => at(x, "current") === false),
        "id",
      )
    : undefined;
  if (
    typeof rpId !== "string" ||
    typeof allowed !== "string" ||
    typeof user !== "string" ||
    typeof passkey !== "string" ||
    typeof other !== "string"
  ) {
    throw new Error(
      "the contract's examples no longer hold a relying party, a user, an allowed passkey, a passkey and another session",
    );
  }
  return { rpId, allowed, user, passkey, session: other };
}

type Held = { readonly holds: boolean; readonly verifies: boolean };

// authenticator adds a virtual authenticator to the page: a platform authenticator that keeps passkeys and verifies its user
// (unless told not to, which a person refusing the prompt looks like), holding the contract's allowed passkey if asked.
async function authenticator(page: Page, ex: ReturnType<typeof examples>, held: Held): Promise<void> {
  const cdp = await page.context().newCDPSession(page);
  await cdp.send("WebAuthn.enable", { enableUI: false });
  const { authenticatorId } = await cdp.send("WebAuthn.addVirtualAuthenticator", {
    options: {
      protocol: "ctap2",
      transport: "internal",
      hasResidentKey: true,
      hasUserVerification: true,
      isUserVerified: held.verifies,
      automaticPresenceSimulation: true,
    },
  });
  if (held.holds) {
    const key = generateKeyPairSync("ec", { namedCurve: "P-256" }).privateKey.export({ type: "pkcs8", format: "der" });
    await cdp.send("WebAuthn.addCredential", {
      authenticatorId,
      credential: {
        credentialId: Buffer.from(ex.allowed, "base64url").toString("base64"),
        isResidentCredential: true,
        rpId: ex.rpId,
        privateKey: key.toString("base64"),
        userHandle: Buffer.from(ex.user, "base64url").toString("base64"),
        signCount: 0,
      },
    });
  }
}

type Server = Awaited<ReturnType<typeof serve>>;

/** A ceremony to run: where it starts, what the server answers, what the authenticator holds, and what to check. */
type Flow = {
  readonly name: string;
  readonly start: string;
  readonly scenario: Scenario;
  readonly held?: Held;
  readonly expected?: readonly string[];
  readonly run: (page: Page, server: Server, out: string[]) => Promise<void>;
};

async function sees(target: Locator, what: string, out: string[]): Promise<boolean> {
  try {
    await target.first().waitFor({ state: "visible", timeout: 10000 });
    return true;
  } catch {
    out.push(`does not show ${what}`);
    return false;
  }
}

async function arrives(page: Page, origin: string, address: string, out: string[]): Promise<void> {
  try {
    await page.waitForURL(origin + address, { timeout: 10000 });
  } catch {
    out.push(`is at ${page.url().slice(origin.length)}, not ${address}`);
  }
}

async function press(page: Page, name: string | RegExp): Promise<void> {
  await page.getByRole("button", { name }).first().click();
}

const signedOut: Scenario = { getOperatorMe: "unauthenticated" };
const me = "/v1/access/me";

async function typeCode(page: Page): Promise<void> {
  await page.getByLabel("Code from the host").fill("  lwc_typed-by-the-browser-gate \n");
}

// codeInPage finds the typed code anywhere the page's markup, its address or its storage would keep it.
async function codeInPage(page: Page, when: string, out: string[]): Promise<void> {
  const kept = await page.evaluate(() => [
    document.documentElement.outerHTML,
    location.href,
    JSON.stringify({ ...localStorage }),
    JSON.stringify({ ...sessionStorage }),
  ]);
  if (kept.some((k) => k.includes("lwc_typed"))) {
    out.push(`keeps the code in the page's markup, address or storage ${when}`);
  }
}

async function removeFirst(page: Page): Promise<void> {
  await press(page, /^Remove the passkey added/);
  await press(page, "Remove this passkey");
}

function refusals(): Flow[] {
  const setup = (name: string, scenario: Scenario, words: readonly string[], expected: string): Flow => ({
    name,
    start: "/setup",
    scenario: { ...signedOut, ...scenario },
    expected: [me, expected],
    run: async (page, _, out) => {
      await typeCode(page);
      await codeInPage(page, "once typed", out);
      await press(page, "Register a passkey");
      for (const w of words) {
        await sees(page.getByRole("alert").filter({ hasText: w }), `"${w}"`, out);
      }
      await sees(page.getByRole("alert").filter({ hasText: "Request id" }), "the request id", out);
      await codeInPage(page, "after a refusal", out);
    },
  });
  const signIn = (name: string, scenario: Scenario, words: string, expected: readonly string[], held?: Held): Flow => ({
    name,
    start: "/sign-in",
    scenario: { ...signedOut, ...scenario },
    expected: [me, ...expected],
    ...(held === undefined ? {} : { held }),
    run: async (page, _, out) => {
      await press(page, "Sign in with a passkey");
      await sees(page.getByRole("alert").filter({ hasText: words }), `"${words}"`, out);
    },
  });
  return [
    setup(
      "a wrong, used or expired code",
      { startOperatorSetup: "unauthenticated" },
      ["The code was not accepted"],
      "/setup/start",
    ),
    setup(
      "slowed tries at the code",
      { startOperatorSetup: "rate_limited" },
      ["Tries from this address are being slowed", "Try again in a second."],
      "/setup/start",
    ),
    setup(
      "a registration the server refuses",
      { finishOperatorSetup: "unauthenticated" },
      ["The registration was not accepted"],
      "/setup/finish",
    ),
    setup(
      "a passkey registered already",
      { finishOperatorSetup: "conflict" },
      ["This passkey is registered already"],
      "/setup/finish",
    ),
    setup(
      "slowed tries at the registration",
      { finishOperatorSetup: "rate_limited" },
      ["Too many refused steps from this address"],
      "/setup/finish",
    ),
    signIn("slowed sign-ins", { startOperatorSignIn: "rate_limited" }, "Too many refused sign-ins from this address", [
      "/sign-in/start",
    ]),
    signIn(
      "a passkey the server refuses",
      { finishOperatorSignIn: "unauthenticated" },
      "That passkey was not accepted",
      ["/sign-in/finish"],
      { holds: true, verifies: true },
    ),
    signIn("a passkey prompt refused", {}, "The passkey request was closed or refused", [], {
      holds: true,
      verifies: false,
    }),
  ];
}

function flows(origin: string, ex: ReturnType<typeof examples>): Flow[] {
  const passkey = `/v1/access/passkeys/${ex.passkey}`;
  const session = `/v1/access/sessions/${ex.session}`;
  return [
    {
      name: "first run",
      start: "/setup",
      scenario: signedOut,
      expected: [me],
      run: async (page, server, out) => {
        await sees(page.getByRole("heading", { level: 1, name: "Set up with a host code" }), "the first-run page", out);
        await typeCode(page);
        server.answer({});
        await press(page, "Register a passkey");
        await arrives(page, origin, "/operator/account", out);
        await sees(
          page.getByRole("heading", { level: 1, name: "Your account" }),
          "the account after the first run",
          out,
        );
        await codeInPage(page, "after the first run", out);
      },
    },
    {
      name: "sign-in, and back to the page that asked for it",
      start: "/operator/account",
      scenario: { getOperatorMe: ["unauthenticated"] },
      held: { holds: true, verifies: true },
      expected: [me],
      run: async (page, _, out) => {
        await arrives(page, origin, "/sign-in?next=%2Foperator%2Faccount", out);
        await press(page, "Sign in with a passkey");
        await arrives(page, origin, "/operator/account", out);
        await sees(page.getByRole("heading", { level: 1, name: "Your account" }), "the account after signing in", out);
      },
    },
    {
      name: "a way back to another site",
      start: "/sign-in?next=https%3A%2F%2Fexample.org%2F",
      scenario: { getOperatorMe: ["unauthenticated"] },
      held: { holds: true, verifies: true },
      expected: [me],
      run: async (page, _, out) => {
        await press(page, "Sign in with a passkey");
        await arrives(page, origin, "/operator/account", out);
      },
    },
    {
      name: "adding a second passkey",
      start: "/operator/account",
      scenario: {},
      run: async (page, _, out) => {
        await press(page, "Add a passkey");
        await sees(
          page.getByText("The passkey is added. You can sign in with it now."),
          "that the passkey is added",
          out,
        );
      },
    },
    {
      name: "adding a passkey the authenticator holds already",
      start: "/operator/account",
      scenario: {},
      held: { holds: true, verifies: true },
      run: async (page, _, out) => {
        await press(page, "Add a passkey");
        await sees(
          page.getByRole("alert").filter({ hasText: "This device or key already holds a passkey here" }),
          "why",
          out,
        );
      },
    },
    {
      name: "removing a passkey, with step-up",
      start: "/operator/account",
      scenario: { removeOperatorPasskey: ["step_up_required"] },
      held: { holds: true, verifies: true },
      expected: [passkey],
      run: async (page, _, out) => {
        await removeFirst(page);
        const dialog = page.getByRole("dialog", { name: "Confirm it is you" });
        if (await sees(dialog, "the step-up dialog", out)) {
          if (!(await page.evaluate(() => document.activeElement?.closest("dialog") !== null))) {
            out.push("the step-up dialog does not take the focus");
          }
          out.push(...(await axe(page, "the step-up dialog")));
        }
        await dialog.getByRole("button", { name: "Use your passkey" }).click();
        await sees(
          page.getByText("The passkey is removed. It no longer signs in."),
          "that the passkey is removed",
          out,
        );
      },
    },
    {
      name: "a step-up refused, then closed",
      start: "/operator/account",
      scenario: { removeOperatorPasskey: "step_up_required" },
      held: { holds: true, verifies: false },
      expected: [passkey],
      run: async (page, _, out) => {
        await removeFirst(page);
        const dialog = page.getByRole("dialog", { name: "Confirm it is you" });
        await dialog.getByRole("button", { name: "Use your passkey" }).click();
        await sees(
          dialog.getByRole("alert").filter({ hasText: "The passkey request was closed or refused" }),
          "why",
          out,
        );
        await page.keyboard.press("Escape");
        await sees(page.getByRole("alert").filter({ hasText: "Nothing was changed" }), "that nothing was changed", out);
      },
    },
    {
      name: "removing the last passkey",
      start: "/operator/account",
      scenario: { removeOperatorPasskey: "conflict" },
      expected: [passkey],
      run: async (page, _, out) => {
        await removeFirst(page);
        await sees(
          page.getByRole("alert").filter({ hasText: "You always keep at least one passkey" }),
          "the rule",
          out,
        );
      },
    },
    {
      name: "ending the other sessions",
      start: "/operator/account",
      scenario: {},
      run: async (page, _, out) => {
        await press(page, "End all other sessions");
        await sees(
          page.getByText("1 other session is ended. Only this browser is signed in."),
          "that they are ended",
          out,
        );
      },
    },
    {
      name: "a change refused from this address",
      start: "/operator/account",
      scenario: { revokeOperatorSession: "unauthenticated" },
      expected: [session],
      run: async (page, _, out) => {
        await press(page, /^End the session started/);
        await sees(
          page.getByRole("alert").filter({ hasText: "This change was refused from this address" }),
          "that the change was refused from this address",
          out,
        );
        await arrives(page, origin, "/operator/account", out);
      },
    },
    {
      name: "signing out",
      start: "/operator/account",
      scenario: {},
      expected: [me],
      run: async (page, server, out) => {
        server.answer(signedOut);
        await press(page, "Sign out");
        await arrives(page, origin, "/sign-in", out);
        await sees(page.getByText("You signed out."), "that the operator signed out", out);
      },
    },
    {
      name: "a session that ended",
      start: "/operator/account",
      scenario: {},
      expected: [me, session],
      run: async (page, server, out) => {
        server.answer({ ...signedOut, revokeOperatorSession: "unauthenticated" });
        await press(page, "End all other sessions");
        await arrives(page, origin, "/sign-in?next=%2Foperator%2Faccount", out);
        await sees(page.getByText(/Your session ended/), "that the session ended", out);
      },
    },
    ...refusals(),
  ];
}

// ceremonies runs every flow in a browser that resolves the contract's relying party to the test server.
async function ceremonies(dist: string): Promise<string[]> {
  const ex = examples();
  const server = await serve(dist);
  const origin = server.url.replace("127.0.0.1", ex.rpId);
  const browser = await launch(
    [`--host-resolver-rules=MAP ${ex.rpId} 127.0.0.1`, `--unsafely-treat-insecure-origin-as-secure=${origin}`],
    "chromium",
  );
  const out: string[] = [];
  try {
    for (const f of flows(origin, ex)) {
      server.answer(f.scenario);
      const context = await browser.newContext();
      const page = await context.newPage();
      const w: Watch = { findings: [], expected: f.expected ?? [] };
      watch(page, origin, w);
      await authenticator(page, ex, f.held ?? { holds: false, verifies: true });
      await page.goto(origin + f.start);
      await settle(page);
      const found: string[] = [];
      try {
        await f.run(page, server, found);
        await settle(page);
        found.push(...(await axe(page, "after it")));
      } catch (err) {
        found.push(`stopped: ${String(err).split("\n")[0]}`);
      }
      out.push(...[...found, ...w.findings].map((x) => `${f.name}: ${x}`));
      await context.close();
    }
    out.push(...server.refused.map((r) => `the test server refused a request: ${r}`));
    console.log(`web-e2e: ran ${flows(origin, ex).length} ceremonies with a virtual authenticator`);
    return out;
  } finally {
    await browser.close();
    await server.close();
  }
}

// refusedScenario proves that the test server refuses to answer what the contract does not declare.
async function refusedScenario(): Promise<string[]> {
  try {
    const s = await serve(fixture("e2e/clean"), { getReadiness: "conflict" });
    await s.close();
    return [];
  } catch (err) {
    return [String(err)];
  }
}

// refusedRequest proves that the test server refuses, and records, a request the server would refuse.
async function refusedRequest(route: string, init: (origin: string) => RequestInit): Promise<string[]> {
  const s = await serve(fixture("e2e/clean"));
  try {
    const answered = await fetch(s.url + route, init(s.url));
    return s.refused.map((r) => `${r}, answered ${answered.status}`);
  } finally {
    await s.close();
  }
}

const json = { "Content-Type": "application/json" };
const watchRoute = "/v1/organizations/acme/watch";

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
      {
        name: "a scenario the contract does not declare",
        findings: refusedScenario,
        want: /getReadiness answer conflict, which its contract does not declare/,
      },
      {
        name: "a change sent without the header against forged requests",
        findings: () =>
          refusedRequest("/v1/access/sign-out", (origin) => ({
            method: "POST",
            headers: { ...json, Origin: origin },
            body: "{}",
          })),
        want: /signOutOperator was sent without the header X-Launchway-CSRF: 1, which the server refuses as forged.*answered 401/,
      },
      {
        name: "a change sent from another origin",
        findings: () =>
          refusedRequest("/v1/access/sign-out", () => ({
            method: "POST",
            headers: { ...json, Origin: "http://elsewhere.test", "X-Launchway-CSRF": "1" },
            body: "{}",
          })),
        want: /signOutOperator came from the origin http:\/\/elsewhere\.test.*answered 401/,
      },
      {
        name: "a body its operation does not allow",
        findings: () =>
          refusedRequest("/v1/access/setup/start", () => ({
            method: "POST",
            headers: json,
            body: JSON.stringify({ code: 5, extra: true }),
          })),
        want: /startOperatorSetup was sent as its contract does not allow: the body\/code is integer.*the body\/extra is not a member.*answered 400/,
      },
      {
        name: "a query parameter its operation does not declare",
        findings: () => refusedRequest("/v1/access/passkeys?x=1", () => ({ method: "GET" })),
        want: /listOperatorPasskeys was sent as its contract does not allow: the query parameter x is not one the operation declares/,
      },
      {
        name: "a query parameter sent twice",
        findings: () => refusedRequest(`${watchRoute}?count=1&count=2`, () => ({ method: "GET" })),
        want: /watch was sent as its contract does not allow: the query parameter count is sent more than once/,
      },
      {
        name: "a number in a spelling the server does not read",
        findings: () => refusedRequest(`${watchRoute}?count=0x10`, () => ({ method: "GET" })),
        want: /watch was sent as its contract does not allow: the query parameter count is string, not "integer"/,
      },
      {
        name: "a path parameter its operation does not allow",
        findings: () =>
          refusedRequest("/v1/access/sessions/not-an-id", (origin) => ({
            method: "DELETE",
            headers: { Origin: origin, "X-Launchway-CSRF": "1" },
          })),
        want: /revokeOperatorSession was sent as its contract does not allow: the path parameter session/,
      },
    ],
    async () => {
      const built = await bundle(scratch("e2e-dist"));
      const server = await serve(built.dist);
      try {
        const walked = await inspect(browser, server.url, ["/", "/no/such/page"]);
        console.log(`web-e2e: walked ${[...walked.seen].join(", ")} in ${views.length} views each`);
        server.answer(signedOut);
        const out = await inspect(browser, server.url, ["/sign-in", "/setup"], [me]);
        server.answer({});
        console.log(`web-e2e: walked ${[...out.seen].join(", ")} signed out, in ${views.length} views each`);
        return [
          ...walked.findings,
          ...out.findings.map((f) => `signed out: ${f}`),
          ...(await behavior(browser, server.url)),
          ...(await notReady(browser, built.dist)),
          ...(await ceremonies(built.dist)),
          ...server.refused.map((r) => `the test server refused a request: ${r}`),
        ];
      } finally {
        await server.close();
      }
    },
  );
} finally {
  await browser.close();
}
