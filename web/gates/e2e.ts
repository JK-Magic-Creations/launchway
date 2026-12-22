// web-e2e: the built application in a real browser, against the test server (gates/serve.ts), which sends the headers of
// security-headers.json and answers with the contract's own examples. Every page reachable by a link is opened in light and
// dark, wide and narrow (360 pixels, where nothing may make the page scroll sideways), and fails on: a console error or warning, an error in the page, a failed request, a request to another
// origin, an answer of 400 or more the scenario did not ask for, a content security policy violation, and any WCAG 2.2 AA
// violation axe-core finds. Then the shell's own behavior is checked: the server's state as the server answers, the request id
// of a refused request shown, the skip link, the focus after a move, the page for an unknown address. Then the passkey
// ceremonies run against a virtual authenticator. The operator's: first run, sign-in and the way back, adding a passkey,
// step-up, removing one, ending other sessions, a change refused from this address, signing out, a session that ended, and
// each refusal the contract declares for them; creating an Organization and becoming its Owner, suspending and resuming it,
// showing its Owners, issuing its invitation again and deleting it. A person's: joining with an invitation, signing in to an
// Organization and the way back, recovering with a host code, adding a passkey, giving a role, signing out, and the refusals
// of each. The API explorer: finding an operation, opening it, trying a read and seeing the answer, Back and a reload, a change
// confirmed by name and sent after step-up, a narrow screen, and the reference kept without the operator's session. The pages of a
// visitor (the front page, register, sign-in, first run, the Organization's sign-in, joining, recovering) are walked in every view
// as well, with neither session.
//
// The browser is the one WEB_CHROME names, or else the one the installed playwright-core finds; nothing is downloaded. A
// machine without a browser fails this gate and says so. The ceremonies need a full Chromium (its headless shell has no
// virtual authenticator) and the contract's relying party: the browser resolves the host of the contract's example (rp.id) to
// the loopback address, and treats that one origin as secure, so the examples' options work unchanged.
import { generateKeyPairSync } from "node:crypto";
import { readFileSync } from "node:fs";
import { createRequire } from "node:module";
import type { Browser, Locator, Page } from "playwright-core";
import { parse } from "yaml";
import { bundle } from "./bundle.ts";
import { compare, type Snapshot } from "./layout.ts";
import { contractPath, fixture, gate, scratch } from "./lib.ts";
import { coverage, differences, judge, keyboard, launch, open, overBudget, seen } from "./pagecheck.ts";
import { type Scenario, serve } from "./serve.ts";
import { walkPages } from "./walk.ts";

const axeSource = readFileSync(createRequire(import.meta.url).resolve("axe-core/axe.min.js"), "utf8");
const wcag = ["wcag2a", "wcag2aa", "wcag21a", "wcag21aa", "wcag22aa"];
// walkers is how many pages are walked at once.
const walkers = 6;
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
  const seen = new Set<string>(start);
  const queue = [...seen];
  const found = new Map<string, string[]>();
  let busy = 0;
  // Several pages are walked at once: each view is a browser context of its own and only reads. A walker with nothing to take waits while
  // another is busy, for that page's links may bring more.
  const walker = async () => {
    while (queue.length > 0 || busy > 0) {
      const next = queue.shift();
      if (next === undefined) {
        await new Promise((resolve) => setTimeout(resolve, 20));
        continue;
      }
      busy++;
      try {
        const { findings, links } = await inspectPage(browser, origin, next, expected);
        found.set(next, findings);
        for (const link of links.filter((l) => !seen.has(l))) {
          seen.add(link);
          queue.push(link);
        }
      } finally {
        busy--;
      }
    }
  };
  await Promise.all(Array.from({ length: walkers }, walker));
  return { findings: [...seen].flatMap((address) => found.get(address) ?? []), seen };
}

// inspectPage walks one page in every view: what it does wrong, and where its links lead.
async function inspectPage(browser: Browser, origin: string, address: string, expected: readonly string[]) {
  const findings: string[] = [];
  const links: string[] = [];
  for (const view of views) {
    const context = await browser.newContext({
      viewport: { width: view.width, height: view.height },
      colorScheme: view.scheme,
    });
    const page = await context.newPage();
    const w: Watch = { findings: [], expected };
    watch(page, origin, w);
    await page.goto(origin + address);
    await settle(page);
    findings.push(...(await axe(page, `${address} (${view.name})`)));
    if (await page.evaluate(() => document.documentElement.scrollWidth > document.documentElement.clientWidth)) {
      findings.push(`${address} (${view.name}): the page scrolls sideways`);
    }
    if (view.name === "wide light") {
      const all = await page.$$eval("a[href^='/']", (as) => as.map((a) => a.getAttribute("href") ?? "/"));
      links.push(...all.filter((l) => !l.startsWith("/v1/")));
      // A link to the API is a file to keep, not a page to walk: it must be answered, and never as a page. That the server says to keep
      // it is held by the tests of kernel/api; the test server here sends no such header.
      for (const file of new Set(all.filter((l) => l.startsWith("/v1/")))) {
        const answer = await context.request.get(origin + file);
        if (!answer.ok() || (answer.headers()["content-type"] ?? "").startsWith("text/html")) {
          findings.push(
            `${address}: the file ${file} is answered ${answer.status()} as ${answer.headers()["content-type"]}`,
          );
        }
      }
    }
    findings.push(...w.findings.map((f) => `${address} (${view.name}): ${f}`));
    await context.close();
  }
  return { findings, links };
}

// opened opens a page in a browser of its own. expected are the addresses whose failing answer the scenario asked for: a browser with no
// session is told so by the two questions the application asks first, who is signed in as the operator and as a person.
async function opened(
  browser: Browser,
  origin: string,
  path: string,
  expected: readonly string[] = [],
): Promise<{ page: Page; w: Watch }> {
  const context = await browser.newContext();
  const page = await context.newPage();
  const w: Watch = { findings: [], expected: ["/v1/ready", ...expected] };
  watch(page, origin, w);
  await page.goto(origin + path);
  await settle(page);
  return { page, w };
}

async function text(page: Page, selector: string): Promise<string> {
  return (await page.locator(selector).first().textContent()) ?? "";
}

// behavior checks what the shell does, beyond what every page must not do.
async function behavior(browser: Browser, origin: string, expected: readonly string[] = []): Promise<string[]> {
  const out: string[] = [];
  const { page, w } = await opened(browser, origin, "/", expected);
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
  await page.getByRole("link", { name: "API" }).first().click();
  await page.waitForURL(`${origin}/api-explorer`);
  // The explorer is loaded when first opened: its heading is awaited, and the focus is judged once it is there.
  await page.getByRole("heading", { level: 1, name: "API explorer" }).waitFor();
  await settle(page);
  if ((await page.evaluate(() => document.activeElement?.tagName)) !== "H1") {
    out.push("after a move to another page the focus is not on its heading");
  }
  if (!(await page.title()).startsWith("API explorer")) {
    out.push("the tab's title does not follow the page");
  }
  await page.goto(`${origin}/installation`);
  await settle(page);
  if ((await page.locator("tbody tr").count()) === 0) {
    out.push("This installation lists no operation of the contract");
  }
  await page.getByLabel("Find an operation").fill("no such operation at all");
  if ((await text(page, ".state.empty h2")) !== "No operation matches") {
    out.push("a filter that matches nothing does not say so");
  }
  out.push(...w.findings);
  const unknown = await opened(browser, origin, "/no/such/page", expected);
  if ((await text(unknown.page, "h1")) !== "Page not found") {
    out.push("an unknown address does not show the page for it");
  }
  out.push(...unknown.w.findings);
  return out;
}

// operatorBehavior runs the checks of the shell as the operator alone: its Home is the state of the server.
async function operatorBehavior(browser: Browser, server: Awaited<ReturnType<typeof serve>>): Promise<string[]> {
  server.answer(operatorOnly);
  try {
    return await behavior(browser, server.url, [memberMe]);
  } finally {
    server.answer({});
  }
}

// visitorBehavior checks what a browser with no session gets: the front page with no frame of the application, no request but the
// two that ask who is signed in, its two ways on, and a sign-in in place of any page that is not for a visitor.
async function visitorBehavior(browser: Browser, server: Awaited<ReturnType<typeof serve>>): Promise<string[]> {
  server.answer(nobody);
  const out: string[] = [];
  try {
    const { page, w } = await opened(browser, server.url, "/", [me, memberMe]);
    if ((await text(page, "h1")) !== "Your code’s runway to production.") {
      out.push("a visitor's / is not the front page");
    }
    if ((await page.locator("nav, .search-box, code.request-id").count()) > 0) {
      out.push("the front page draws the application's navigation or search");
    }
    for (const name of ["Sign in", "Register"]) {
      if ((await page.getByRole("banner").getByRole("link", { name, exact: true }).count()) !== 1) {
        out.push(`the top of the front page has no one way to ${name}`);
      }
    }
    await page.getByRole("banner").getByRole("link", { name: "Register", exact: true }).click();
    await arrives(page, server.url, "/register", out);
    await settle(page);
    for (const closed of ["/api-explorer", "/installation", "/settings"]) {
      await page.goto(server.url + closed);
      await arrives(page, server.url, `/organization/sign-in?next=${encodeURIComponent(closed)}`, out);
    }
    await settle(page);
    out.push(...w.findings);
    return out.map((f) => `a visitor: ${f}`);
  } finally {
    server.answer({});
  }
}

// notReady checks a refused request: the server answers readiness with its 503 example.
async function notReady(browser: Browser, dist: string): Promise<string[]> {
  // The operator alone: their Home is the state of the server.
  const server = await serve(dist, { ...operatorOnly, getReadiness: 503 } satisfies Scenario);
  try {
    const out: string[] = [];
    const { page, w } = await opened(browser, server.url, "/", [memberMe]);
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

// What the ceremonies take from the contract's examples: the relying party, the passkey that step-up allows, the passkey and
// the session whose refusals a flow expects, an Organization, and the invitation a creation answers. The browser
// resolves the relying party's host to the test server, and the virtual authenticator holds that passkey, so the examples'
// options work as they are.
function examples(): {
  readonly rpId: string;
  readonly allowed: string;
  readonly user: string;
  readonly passkey: string;
  readonly session: string;
  readonly organization: string;
  readonly invitation: string;
  readonly memberInvitation: string;
  readonly owner: string;
  readonly member: string;
  readonly actor: string;
} {
  const c = parse(readFileSync(contractPath, "utf8")) as Record<string, unknown>;
  const at = (v: unknown, ...keys: (string | number)[]): unknown =>
    keys.reduce(
      (o, k) => (typeof o === "object" && o !== null ? (o as Record<string | number, unknown>)[k] : undefined),
      v,
    );
  // A response's example, or, when it names several, the one asked for: default, as the test server answers.
  const ok = (p: string, m: string, name = "default") => {
    const media = at(c, "paths", p, m, "responses", "200", "content", "application/json");
    return at(media, "example") ?? at(media, "examples", name, "value");
  };
  const rpId = at(ok("/v1/access/setup/start", "post"), "rp", "id");
  const user = at(ok("/v1/access/setup/start", "post"), "user", "id");
  const allowed = at(ok("/v1/access/step-up/start", "post"), "options", "allowCredentials", 0, "id");
  const passkey = at(ok("/v1/access/passkeys", "get"), "passkeys", 0, "id");
  const sessions = at(ok("/v1/access/sessions", "get"), "sessions");
  const organization = at(ok("/v1/operator/organizations", "get"), "items", 0, "id");
  const actor = at(ok("/v1/organizations/{organization}/audit-trail", "get"), "items", 0, "actor", "ref");
  const made = (p: string) => at(c, "paths", p, "post", "responses", "201", "content", "application/json", "example");
  const secretOf = (link: unknown) => (typeof link === "string" ? link.split("#")[1] : undefined);
  const invitation = secretOf(at(made("/v1/operator/organizations"), "invitation", "link"));
  const memberInvitation = secretOf(at(made("/v1/organizations/{organization}/invitations"), "link"));
  const [owner, member] = [0, 1].map((i) =>
    at(ok("/v1/organizations/{organization}/members", "get", "invited"), "items", i, "id"),
  );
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
    typeof other !== "string" ||
    typeof organization !== "string" ||
    invitation === undefined ||
    memberInvitation === undefined ||
    typeof owner !== "string" ||
    typeof member !== "string" ||
    typeof actor !== "string"
  ) {
    throw new Error(
      "the contract's examples no longer hold a relying party, a user, an allowed passkey, a passkey, another session, an Organization, its two members, their invitations and an actor in the trail",
    );
  }
  return {
    rpId,
    allowed,
    user,
    passkey,
    session: other,
    organization,
    invitation,
    memberInvitation,
    owner,
    member,
    actor,
  };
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
  /** The width of the window, when the flow is about a narrow screen. */
  readonly width?: number;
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

// submit presses the button of a form by its exact name: the top bar's search button is named "Search or jump to…", and it comes first.
async function submit(page: Page, name: string): Promise<void> {
  await page.getByRole("button", { name, exact: true }).click();
}

const signedOut: Scenario = { getOperatorMe: "unauthenticated" };
const me = "/v1/access/me";
const memberMe = "/v1/access/member/me";
/** Neither the operator nor a person is signed in. */
const nobody: Scenario = { ...signedOut, getMemberMe: "unauthenticated" };
/** The operator is signed in, and no person. */
const operatorOnly: Scenario = { getMemberMe: "unauthenticated" };
/** A person who is not signed in yet, and will be once a ceremony ends. */
const personLater: Scenario = { ...signedOut, getMemberMe: ["unauthenticated"] };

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
      name: "first run on an installation with no Organization, to the first Owner's link",
      start: "/setup",
      scenario: signedOut,
      expected: [me],
      run: async (page, server, out) => {
        await typeCode(page);
        server.answer({ listOrganizations: { example: "empty" } });
        await press(page, "Register a passkey");
        await sees(
          page.getByRole("heading", { level: 1, name: "Create the first Organization" }),
          "the first Organization next",
          out,
        );
        await page.getByLabel("Name").fill("Acme");
        await press(page, "Create the Organization");
        await press(page, "Show the link");
        await sees(page.getByText(`/join#${ex.invitation}`), "the first Owner's link", out);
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
    ...organizationFlows(origin, ex),
    ...personFlows(origin, ex),
    ...providerFlows(origin),
    ...trailFlows(origin, ex),
    ...explorerFlows(origin),
  ];
}

// confirm uses the passkey in the step-up dialog.
async function confirm(page: Page, out: string[]): Promise<void> {
  const dialog = page.getByRole("dialog", { name: "Confirm it is you" });
  if (await sees(dialog, "the step-up dialog", out)) {
    await dialog.getByRole("button", { name: "Use your passkey" }).click();
  }
}

async function create(page: Page): Promise<void> {
  await page.getByLabel("Name").fill("Acme");
  await press(page, "Create the Organization");
}

function organizationFlows(origin: string, ex: ReturnType<typeof examples>): Flow[] {
  const at = `/operator/organizations/${ex.organization}`;
  const api = `/v1${at}`;
  const held = { holds: true, verifies: true };
  return [
    {
      name: "creating an Organization, with step-up, and becoming its Owner",
      start: "/operator/organizations/new",
      scenario: { createOrganization: ["step_up_required"] },
      held,
      expected: ["/v1/operator/organizations"],
      run: async (page, _, out) => {
        await create(page);
        await confirm(page, out);
        await sees(page.getByRole("heading", { name: "acme is created" }), "that it is created", out);
        await sees(page.getByText(/The link is used up/), "what becoming its Owner costs", out);
        await press(page, "Accept it now");
        await arrives(page, origin, "/o/acme/members", out);
        await sees(page.getByRole("heading", { level: 1, name: "Members" }), "its members", out);
      },
    },
    {
      name: "giving the first Owner's link, which takes becoming its Owner away",
      start: "/operator/organizations/new",
      scenario: {},
      run: async (page, _, out) => {
        await create(page);
        await press(page, "Show the link");
        await sees(page.getByText(`/join#${ex.invitation}`), "the invitation's link", out);
        if ((await page.getByRole("button", { name: "Accept it now" }).count()) !== 0) {
          out.push("still offers to become its Owner once the link was shown");
        }
      },
    },
    {
      name: "a slug taken",
      start: "/operator/organizations/new",
      scenario: { createOrganization: "already_exists" },
      expected: ["/v1/operator/organizations"],
      run: async (page, _, out) => {
        await create(page);
        await sees(page.getByRole("alert").filter({ hasText: "This slug is taken" }), "why", out);
      },
    },
    {
      name: "suspending an Organization with step-up, and resuming it",
      start: at,
      scenario: { suspendOrganization: ["step_up_required"] },
      held,
      expected: [`${api}/suspend`],
      run: async (page, _, out) => {
        await press(page, "Suspend the Organization");
        await confirm(page, out);
        await sees(page.getByText("The Organization is suspended."), "that it is suspended", out);
        await press(page, "Resume the Organization");
        await sees(page.getByText("The Organization is active again."), "that it is active again", out);
      },
    },
    {
      name: "showing an Organization's Owners, with step-up",
      start: at,
      scenario: { listOrganizationOwners: ["step_up_required"] },
      held,
      expected: [`${api}/owners`],
      run: async (page, _, out) => {
        await press(page, "Show the Owners' member ids");
        await confirm(page, out);
        await sees(page.getByText(/^server recovery-code -organization acme -member /), "the host's command", out);
      },
    },
    {
      name: "a first Owner's invitation once it has a member",
      start: at,
      scenario: { reissueOwnerInvitation: "has_members" },
      expected: [`${api}/invitation`],
      run: async (page, _, out) => {
        await press(page, "Issue a new invitation");
        await sees(page.getByRole("alert").filter({ hasText: "It has a member already" }), "why", out);
      },
    },
    {
      name: "deleting an Organization once its slug is typed again",
      start: at,
      scenario: {},
      run: async (page, _, out) => {
        await press(page, "Begin deletion");
        await page.getByLabel("Type acme to confirm").fill("acme");
        await press(page, "Delete the Organization");
        await sees(page.getByText("The deletion has begun."), "that the deletion has begun", out);
        await sees(page.getByText(/^Deleted: every part erased/), "how far it is", out);
      },
    },
    {
      name: "a deletion refused",
      start: at,
      scenario: { beginOrganizationDeletion: "deletion_refused" },
      expected: [`${api}/deletion`],
      run: async (page, _, out) => {
        await press(page, "Begin deletion");
        await page.getByLabel("Type acme to confirm").fill("acme");
        await press(page, "Delete the Organization");
        await sees(page.getByRole("alert").filter({ hasText: "The deletion was refused" }), "why", out);
      },
    },
  ];
}

// trailFlows walk the two trails: a search by one filter, an entry opened, an older page, and each state a search can end in.
function trailFlows(origin: string, ex: ReturnType<typeof examples>): Flow[] {
  const trail = "/audit-trail?limit=50";
  const refusedSearch = (name: string, answer: string, words: string, width?: number): Flow => ({
    name,
    start: "/o/acme/trail",
    scenario: { listAuditTrail: answer },
    expected: [trail],
    ...(width === undefined ? {} : { width }),
    run: async (page, _, out) => {
      await sees(page.getByRole("alert").filter({ hasText: words }), `"${words}"`, out);
      await sees(page.getByRole("button", { name: "Search" }), "the search, to narrow it", out);
    },
  });
  return [
    {
      name: "searching the trail by actor, opening an entry, reading older ones, then a search not ready",
      start: "/o/acme/trail",
      scenario: {
        listAuditTrail: [
          { example: "default" },
          { example: "default" },
          { example: "older" },
          { example: "default" },
          "trail_search_not_ready",
        ],
      },
      expected: ["/audit-trail?kind=api.denied_count&limit=50"],
      run: async (page, _, out) => {
        await sees(page.getByText(/may still be arriving/), "what may still arrive", out);
        await page.getByRole("textbox", { name: "Actor" }).fill(ex.actor);
        if (!(await page.getByRole("combobox", { name: "Kind" }).isDisabled())) {
          out.push("leaves the kind on while the actor is typed");
        }
        await submit(page, "Search");
        await arrives(page, origin, `/o/acme/trail?actor=${ex.actor}`, out);
        await sees(page.locator("h2:focus", { hasText: "Entries" }), "the focus on the results after the search", out);
        const sealed = page.getByRole("listitem").filter({ hasText: "api.call" });
        await sealed.getByText("Details").first().click();
        await sees(sealed.getByText("Sealed"), "the private fields as sealed", out);
        await press(page, "Show older");
        await sees(page.getByText("3 shown: the whole list."), "the older page", out);
        await press(page, "Clear the filter");
        await arrives(page, origin, "/o/acme/trail", out);
        await sees(page.locator("h2:focus", { hasText: "Entries" }), "the focus on the results once cleared", out);
        await page.getByRole("combobox", { name: "Kind" }).selectOption("api.denied_count");
        await submit(page, "Search");
        await arrives(page, origin, "/o/acme/trail?kind=api.denied_count", out);
        await sees(page.getByRole("alert").filter({ hasText: "This search is not ready yet" }), "why", out);
      },
    },
    refusedSearch("a search whose index is lost", "trail_index_unavailable", "This search cannot be served now"),
    refusedSearch("a search that took too long, on a narrow screen", "timeout", "Narrow the window", 360),
    refusedSearch("a trail not open to the person", "not_found", "The trail of this Organization is not open to you"),
    {
      name: "a search no entry matches",
      start: "/o/acme/trail?window=1h",
      scenario: { listAuditTrail: { example: "empty" } },
      run: async (page, _, out) => {
        await sees(page.getByText("No entry matches this search"), "that none matches", out);
      },
    },
    {
      name: "reading older entries of the installation's trail",
      start: "/operator/trail",
      scenario: { listInstallationTrail: [{ example: "default" }, { example: "older" }] },
      run: async (page, _, out) => {
        await press(page, "Show older");
        await sees(page.getByText("2 shown: the whole list."), "the older page", out);
        await page.getByText("Details").first().click();
        await sees(
          page.getByRole("link", { name: "Only the entries about this Organization" }),
          "the narrower search",
          out,
        );
      },
    },
  ];
}

// invitationInPage finds the invitation anywhere the page's markup, its address or its storage would keep it.
async function invitationInPage(page: Page, invitation: string, out: string[]): Promise<void> {
  const kept = await page.evaluate(() => [
    document.documentElement.outerHTML,
    location.href,
    JSON.stringify({ ...localStorage }),
    JSON.stringify({ ...sessionStorage }),
  ]);
  if (kept.some((k) => k.includes(invitation))) {
    out.push("keeps the invitation in the page's markup, address or storage");
  }
}

// The provider of the contract's examples, where it sends the browser back to, and what it sends with it.
const provider = "https://id.example.com/authorize?client_id=launchway&response_type=code";
const cameBack = "/sign-in/return/0190a1b2-c3d4-7e5f-8a9b-0c1d2e3f4a5b/0190a1b2-c3d4-7e5f-8a9b-0c1d2e3f4aa1";
const code = "code-of-the-browser-gate";
const answered = `${cameBack}?code=${code}&state=example-state&iss=https%3A%2F%2Fid.example.com%2F`;

// codeKept finds the provider's code anywhere the page's markup, its address, its history or its storage would keep it.
async function codeKept(page: Page, out: string[]): Promise<void> {
  const kept = await page.evaluate(() => [
    document.documentElement.outerHTML,
    location.href,
    JSON.stringify(history.state),
    JSON.stringify({ ...localStorage }),
    JSON.stringify({ ...sessionStorage }),
  ]);
  if (kept.some((k) => k.includes(code))) {
    out.push("keeps the provider's code in the page's markup, address, history or storage");
  }
}

// throughProvider opens an address in a tab of its own, does what sends the browser to the provider, which sends it straight back, and
// checks where it ends. The tab is watched like any other; the one request to another origin it may make is that one, once.
async function throughProvider(
  page: Page,
  origin: string,
  start: string,
  end: string,
  act: (tab: Page) => Promise<void>,
  out: string[],
): Promise<void> {
  const tab = await page.context().newPage();
  const w: Watch = { findings: [], expected: [me, memberMe] };
  watch(tab, origin, w);
  await tab.route("https://id.example.com/**", (r) =>
    r.fulfill({
      contentType: "text/html",
      body: `<!doctype html><title>Example ID</title><meta http-equiv="refresh" content="0;url=${(origin + answered).replaceAll("&", "&amp;")}">`,
    }),
  );
  await tab.goto(origin + start);
  await settle(tab);
  // The way back ends with this answer. A link ends on the page it began on, so the address alone would not say that it is over.
  const finished = tab
    .waitForResponse(`${origin}/v1/access/member/provider/finish`, { timeout: 10000 })
    .catch(() => null);
  await act(tab);
  if ((await finished) === null) {
    out.push("does not finish at the server");
  }
  await arrives(tab, origin, end, out);
  await settle(tab);
  await codeKept(tab, out);
  const leaving = `request to another origin: ${provider}`;
  if (w.findings.filter((f) => f === leaving).length !== 1) {
    out.push("does not go to the provider's address exactly once");
  }
  out.push(...w.findings.filter((f) => f !== leaving));
  await tab.close();
}

// providerFlows check the way to an identity provider and back, against the contract's examples: signing in, linking an account, and
// the returns that must end on a page that says what to do.
function providerFlows(origin: string): Flow[] {
  const finish = "/v1/access/member/provider/finish";
  const refusedReturn = (name: string, start: string, words: string): Flow => ({
    name,
    start,
    scenario: { ...nobody, finishProviderTrip: "unauthenticated" },
    expected: [me, memberMe, finish],
    run: async (page, _, out) => {
      const alert = page.getByRole("alert").filter({ hasText: words });
      if (await sees(alert, `"${words}"`, out)) {
        await sees(page.getByRole("link", { name: "Sign in to an Organization" }), "the way to sign in again", out);
      }
      await arrives(page, origin, cameBack, out);
      await codeKept(page, out);
    },
  });
  return [
    {
      name: "signing in through an identity provider",
      start: "/organization/sign-in",
      scenario: nobody,
      expected: [me, memberMe],
      run: async (page, server, out) => {
        server.answer(personLater);
        await throughProvider(
          page,
          origin,
          "/organization/sign-in",
          "/repositories/payments-api",
          async (tab) => {
            await tab.getByRole("textbox", { name: "Organization" }).fill("acme");
            await press(tab, "Use an identity provider");
            await press(tab, "Continue with Example ID");
          },
          out,
        );
      },
    },
    {
      name: "linking an account at an identity provider",
      start: "/account",
      scenario: { listMemberIdentities: { example: "none" }, finishProviderTrip: { example: "link" } },
      run: async (page, _, out) =>
        throughProvider(page, origin, "/account", "/account", (tab) => press(tab, "Link Example ID"), out),
    },
    refusedReturn("a return whose state belongs to another browser", answered, "The sign-in was not accepted"),
    refusedReturn(
      "a return with the provider's error, which is not shown",
      `${cameBack}?error=access_denied&error_description=Call+this+number&state=example-state`,
      "Your identity provider did not sign you in",
    ),
    {
      name: "a return with a parameter given twice, which sends nothing",
      start: `${answered}&code=another`,
      scenario: nobody,
      expected: [me, memberMe],
      run: async (page, _, out) => {
        await sees(
          page.getByRole("heading", { name: "Nothing to finish here" }),
          "that there is nothing to finish",
          out,
        );
        await arrives(page, origin, cameBack, out);
        await codeKept(page, out);
      },
    },
  ];
}

function personFlows(origin: string, ex: ReturnType<typeof examples>): Flow[] {
  const held = { holds: true, verifies: true };
  const join = `/join#${ex.invitation}`;
  const refused = (
    name: string,
    start: string,
    scenario: Scenario,
    words: string,
    expected: string,
    act: (page: Page) => Promise<void>,
  ): Flow => ({
    name,
    start,
    scenario: { ...nobody, ...scenario },
    held,
    expected: [me, memberMe, expected],
    run: async (page, _, out) => {
      await act(page);
      await sees(page.getByRole("alert").filter({ hasText: words }), `"${words}"`, out);
    },
  });
  const accept = (page: Page) => press(page, "Accept and register a passkey");
  const signIn = async (page: Page) => {
    await page.getByRole("textbox", { name: "Organization" }).fill("acme");
    await press(page, "Sign in with a passkey");
  };
  const recover = async (page: Page) => {
    await page.getByLabel("Recovery code").fill("lwp_typed-by-the-browser-gate");
    await press(page, "Register a new passkey");
  };
  return [
    {
      name: "joining an Organization with an invitation",
      start: join,
      scenario: personLater,
      expected: [me, memberMe],
      run: async (page, _, out) => {
        await invitationInPage(page, ex.invitation, out);
        await accept(page);
        await arrives(page, origin, "/account", out);
        await sees(page.getByRole("heading", { level: 1, name: "Your account" }), "the person's account", out);
        await invitationInPage(page, ex.invitation, out);
      },
    },
    {
      name: "joining with a passkey the person has already",
      start: join,
      scenario: personLater,
      held,
      expected: [me, memberMe],
      run: async (page, _, out) => {
        await press(page, "Use a passkey I have here");
        await arrives(page, origin, "/account", out);
        await invitationInPage(page, ex.invitation, out);
      },
    },
    {
      name: "an invitation refused when it is read",
      start: join,
      scenario: { ...nobody, readInvitation: "unauthenticated" },
      held,
      expected: [me, memberMe, "/invitations/read"],
      run: async (page, _, out) => {
        await sees(page.getByRole("alert").filter({ hasText: "This invitation cannot be used" }), "why", out);
        for (const name of ["Accept and register a passkey", "Use a passkey I have here"]) {
          if ((await page.getByRole("button", { name }).count()) !== 0) {
            out.push(`still offers "${name}"`);
          }
        }
      },
    },
    refused(
      "an invitation that cannot be used",
      join,
      { startInvitation: "unauthenticated" },
      "This invitation cannot be used",
      "/invitations/start",
      accept,
    ),
    refused(
      "slowed tries at an invitation",
      join,
      { startInvitation: "rate_limited" },
      "Waiting does not void the invitation",
      "/invitations/start",
      accept,
    ),
    refused(
      "an invitation's passkey registered already",
      join,
      { finishInvitation: "conflict" },
      "This passkey is registered already",
      "/invitations/finish",
      accept,
    ),
    {
      name: "signing in to an Organization, and back to the page that asked for it",
      start: "/o/acme/members",
      scenario: personLater,
      held,
      expected: [me, memberMe],
      run: async (page, _, out) => {
        await arrives(page, origin, "/organization/sign-in?next=%2Fo%2Facme%2Fmembers", out);
        await press(page, "Sign in with a passkey");
        await arrives(page, origin, "/o/acme/members", out);
        await sees(page.getByRole("heading", { level: 1, name: "Members" }), "the members after signing in", out);
      },
    },
    refused(
      "a sign-in to an Organization refused",
      "/organization/sign-in",
      { finishMemberSignIn: "unauthenticated" },
      "That passkey was not accepted here",
      "/member/sign-in/finish",
      signIn,
    ),
    refused(
      "slowed sign-ins to an Organization",
      "/organization/sign-in",
      { startMemberSignIn: "rate_limited" },
      "Too many sign-ins from this address",
      "/member/sign-in/start",
      signIn,
    ),
    {
      name: "recovering with a host code",
      start: "/recover",
      scenario: personLater,
      expected: [me, memberMe],
      run: async (page, _, out) => {
        await recover(page);
        await arrives(page, origin, "/account", out);
      },
    },
    refused(
      "a recovery code refused",
      "/recover",
      { startMemberRecovery: "unauthenticated" },
      "The code was not accepted",
      "/member/recovery/start",
      recover,
    ),
    {
      name: "a person adding a passkey",
      start: "/account",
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
      name: "giving a member a role, with the person's step-up",
      start: "/o/acme/members",
      scenario: { changeMemberRole: ["step_up_required"] },
      held,
      expected: ["/role"],
      run: async (page, _, out) => {
        await press(page, /^Change role of member/);
        await page.getByLabel("Role", { exact: true }).selectOption("viewer");
        await press(page, "Give this role");
        await confirm(page, out);
        await sees(page.getByText("The member is Viewer now."), "that the role is given", out);
      },
    },
    {
      name: "the last Owner keeping the role",
      start: "/o/acme/members",
      scenario: { changeMemberRole: "conflict" },
      expected: ["/role"],
      run: async (page, _, out) => {
        await press(page, /^Change role of member/);
        await page.getByLabel("Role", { exact: true }).selectOption("viewer");
        await press(page, "Give this role");
        await sees(page.getByRole("alert").filter({ hasText: "The last Owner keeps the role" }), "why", out);
      },
    },
    {
      name: "inviting a person, with step-up: the link is shown once",
      start: "/o/acme/members",
      scenario: { inviteMember: ["step_up_required"] },
      held,
      expected: ["/invitations"],
      run: async (page, _, out) => {
        await press(page, "Invite someone");
        await page.getByLabel("Name", { exact: true }).fill("Sam Example");
        await press(page, "Make the invitation");
        await confirm(page, out);
        await sees(page.getByText(`/join#${ex.memberInvitation}`), "the invitation's link", out);
        await press(page, "Done");
        await page.getByText(ex.memberInvitation).waitFor({ state: "detached", timeout: 10000 });
        await invitationInPage(page, ex.memberInvitation, out);
      },
    },
    {
      name: "removing a member, with its question and step-up",
      start: "/o/acme/members",
      scenario: { listMembers: { example: "invited" }, removeMember: ["step_up_required"] },
      held,
      expected: [ex.member],
      run: async (page, _, out) => {
        await press(page, "Remove member Sam Example");
        const question = page.getByRole("group", { name: "Remove Sam Example from acme?" });
        await sees(question.filter({ hasText: "deleted after a day" }), "what happens to their passkeys", out);
        await sees(question.getByRole("list", { name: "What stays" }), "what stays", out);
        await press(page, /^Remove Sam Example$/);
        await confirm(page, out);
        await sees(page.getByText("Sam Example is removed."), "that they are removed", out);
      },
    },
    {
      name: "a removal answered with No, which changes nothing",
      start: "/o/acme/members",
      scenario: { listMembers: { example: "invited" } },
      run: async (page, _, out) => {
        const changes: string[] = [];
        page.on("request", (q) => {
          if (q.method() !== "GET") {
            changes.push(`${q.method()} ${q.url()}`);
          }
        });
        await press(page, "Remove member Sam Example");
        await press(page, "No, keep them");
        await sees(page.locator("button:focus", { hasText: "Remove" }), "the focus back on the button", out);
        await sees(page.getByRole("heading", { name: "Sam Example" }), "the member still listed", out);
        out.push(...changes.map((c) => `sent ${c} though the answer was No`));
      },
    },
    {
      name: "the last Owner removing themselves",
      start: "/o/acme/members",
      scenario: { removeMember: "conflict" },
      expected: [`/members/${ex.owner}`],
      run: async (page, _, out) => {
        await press(page, `Remove member ${ex.owner}`);
        await press(page, "Remove yourself");
        await sees(
          page.getByRole("alert").filter({ hasText: "The Organization needs an Owner who can sign in" }),
          "why",
          out,
        );
        await sees(page.getByRole("heading", { level: 1, name: "Members" }), "the members still", out);
      },
    },
    {
      name: "signing out of both, on a narrow screen",
      start: "/account",
      scenario: {},
      width: 360,
      expected: [me, memberMe],
      run: async (page, server, out) => {
        await page.getByRole("button", { name: "Menu" }).click();
        server.answer(nobody);
        await press(page, "Sign out of both");
        await arrives(page, origin, "/sign-in", out);
        await sees(page.getByRole("heading", { level: 1, name: "Sign in" }), "the sign-in page", out);
      },
    },
    {
      name: "a person signing out",
      start: "/account",
      scenario: {},
      expected: [memberMe],
      run: async (page, server, out) => {
        server.answer({ getMemberMe: "unauthenticated" });
        await press(page, "Sign out of acme");
        await arrives(page, origin, "/organization/sign-in", out);
      },
    },
  ];
}

// sidewaysScroll says whether the page scrolls sideways, which no view of any page may do.
async function sidewaysScroll(page: Page, when: string, out: string[]): Promise<void> {
  if (await page.evaluate(() => document.documentElement.scrollWidth > document.documentElement.clientWidth)) {
    out.push(`the page scrolls sideways ${when}`);
  }
}

// explorerFlows check the API explorer against the contract the test server serves: find an operation, open it, try a read
// and see the answer, keep the search and the operation through Back and a reload, ask before a change (Enter on the form and on
// the question sends nothing; the question shows the body and starts on Cancel) and send it after the passkey check, send no
// removal, and keep the reference for a person who lacks the session an operation needs. Each flow runs again at 360 pixels, where the page must
// never scroll sideways.
function explorerFlows(origin: string): Flow[] {
  const answer = (page: Page) => page.getByRole("group", { name: "The answer" });
  // Each step of the explorer's history makes the page read the contract again, and the browser ask for the tab's icon again.
  // On a loaded machine the page that a step shows can start those requests well after the address changed; a next step taken
  // before then makes the page drop its own read and the browser drop the icon. So each step first waits for what only the
  // answered contract draws (the count of operations, the operation's heading), and then until every request the page started
  // since tracked was called has ended.
  const tracked = (page: Page) => {
    const pending = new Set<unknown>();
    page.on("request", (r) => pending.add(r));
    page.on("requestfinished", (r) => pending.delete(r));
    page.on("requestfailed", (r) => pending.delete(r));
    return async (drawn: Locator, what: string, out: string[]) => {
      await sees(drawn, what, out);
      const until = Date.now() + 15000;
      while (pending.size > 0 && Date.now() < until) {
        await new Promise((resolve) => setTimeout(resolve, 50));
      }
    };
  };
  type Quiet = ReturnType<typeof tracked>;
  const counted = (page: Page) => page.getByText(/^\d+ of \d+ operations$/);
  const health = (page: Page) => page.getByRole("heading", { level: 1, name: "Tell whether the server is running" });
  const tryRead = async (page: Page, out: string[], quiet: Quiet) => {
    await quiet(counted(page), "the operations", out);
    await page.getByLabel("Find an operation").fill("server running");
    await arrives(page, origin, "/api-explorer?q=server+running", out);
    await quiet(counted(page), "the operations found", out);
    await page.getByRole("link", { name: "Tell whether the server is running" }).click();
    await arrives(page, origin, "/api-explorer/getHealth", out);
    await quiet(health(page), "the operation", out);
    await press(page, "Send the request");
    if (await sees(answer(page), "the answer", out)) {
      await sees(answer(page).getByText(/^200/), "the status of the answer", out);
      await sees(answer(page).getByText("Request id"), "the request id", out);
    }
    await sees(page.getByText(`curl -X GET '${origin}/v1/health'`, { exact: false }), "the request as a command", out);
    await sidewaysScroll(page, "with the answer shown", out);
  };
  const flows: Flow[] = [
    {
      name: "the API explorer: search, open an operation, try a read, and Back and a reload keep the place",
      start: "/api-explorer",
      scenario: {},
      run: async (page, _, out) => {
        const quiet = tracked(page);
        await tryRead(page, out, quiet);
        await page.goBack();
        await arrives(page, origin, "/api-explorer?q=server+running", out);
        await quiet(counted(page), "the operations found, after Back", out);
        if ((await page.getByLabel("Find an operation").inputValue()) !== "server running") {
          out.push("Back does not bring the search back");
        }
        await page.goForward();
        await arrives(page, origin, "/api-explorer/getHealth", out);
        await quiet(health(page), "the operation, after Forward", out);
        await page.reload();
        await quiet(health(page), "the operation after a reload", out);
      },
    },
    {
      name: "the API explorer: a change is confirmed by name, then sent after the passkey check",
      start: "/api-explorer/createOrganization",
      scenario: { createOrganization: ["step_up_required"] },
      held: { holds: true, verifies: true },
      expected: ["/v1/operator/organizations"],
      run: async (page, server, out) => {
        await sees(page.getByText("Sent with your operator session."), "whose session sends it", out);
        // Enter in a field asks; Enter again lands on Cancel, which the question starts on.
        await page.getByLabel("slug (required)").press("Enter");
        const ask = page.getByRole("dialog", { name: "Send createOrganization?" });
        if (await sees(ask, "the question that names the change", out)) {
          await sees(ask.getByText(`${origin}/v1/operator/organizations`), "the whole address in the question", out);
          await sees(ask.getByLabel("The body it sends"), "the body in the question", out);
          await sidewaysScroll(page, "with the question open", out);
          const focused = await page.evaluate(() => document.activeElement?.textContent ?? "");
          if (focused !== "Cancel") {
            out.push(`the question starts on ${JSON.stringify(focused)}, not on Cancel`);
          }
          await page.keyboard.press("Enter");
          await ask
            .waitFor({ state: "hidden", timeout: 10000 })
            .catch(() => out.push("Enter on the question did not close it"));
        }
        if (server.refused.length > 0 || (await answer(page).count()) > 0) {
          out.push("a change closed at the question was sent");
        }
        await press(page, "Send the request");
        await page.getByRole("button", { name: "Send createOrganization" }).click();
        await confirm(page, out);
        if (await sees(answer(page), "the answer", out)) {
          await sees(answer(page).getByText(/^201/), "the change made", out);
        }
      },
    },
    {
      name: "the API explorer without the operator's session: the reference stays, and sending asks to sign in",
      start: "/api-explorer/listOrganizations",
      scenario: signedOut,
      expected: [me],
      run: async (page, _, out) => {
        await sees(page.getByRole("heading", { level: 2, name: "Parameters" }), "the reference", out);
        const signIn = page.getByRole("link", { name: "Sign in as the operator" });
        await sidewaysScroll(page, "without the operator's session", out);
        if (await sees(signIn, "the way to sign in", out)) {
          await signIn.click();
          await arrives(page, origin, "/sign-in?next=%2Fapi-explorer%2FlistOrganizations", out);
        }
      },
    },
    {
      name: "the API explorer: a removal is reference only, and names the page that sends it",
      start: "/api-explorer/removeOperatorPasskey",
      scenario: {},
      run: async (page, _, out) => {
        await sees(page.getByText(/removes something for good/), "why it is not sent", out);
        if ((await page.getByRole("button", { name: "Send the request" }).count()) > 0) {
          out.push("a removal can be sent from the explorer");
        }
        await page.getByRole("link", { name: "Go to the page that sends it" }).click();
        await arrives(page, origin, "/operator/account", out);
      },
    },
  ];
  const narrow = (f: Flow): Flow => ({
    ...f,
    name: `${f.name}, at 360 pixels`,
    width: 360,
    run: async (page, server, out) => {
      await f.run(page, server, out);
      await sidewaysScroll(page, "at the end", out);
    },
  });
  return [...flows, ...flows.map(narrow)];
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
      const context = await browser.newContext(
        f.width === undefined ? {} : { viewport: { width: f.width, height: 780 } },
      );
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
async function refusedScenario(scenario: Scenario = { getReadiness: "conflict" }): Promise<string[]> {
  try {
    const s = await serve(fixture("e2e/clean"), scenario);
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

// compositionOf opens a fixture page at 1440 x 900 and judges its first screen with the focal element it names.
async function compositionOf(
  browser: Browser,
  name: string,
  focal: string,
  action: string | null = null,
): Promise<string[]> {
  const server = await serve(fixture(name));
  try {
    const o = await open(browser, server.url, "/", { width: 1440, height: 900, scheme: "light" });
    const first = await seen(o.page, focal, action);
    await o.close();
    return judge(name, first, focal, action);
  } finally {
    await server.close();
  }
}

async function keyboardOf(browser: Browser, name: string): Promise<string[]> {
  const server = await serve(fixture(name));
  try {
    const o = await open(browser, server.url, "/", { width: 1440, height: 900, scheme: "light" });
    const found = await keyboard(o.page, name);
    await o.close();
    return found;
  } finally {
    await server.close();
  }
}

const sampleBlock = (cols: string, x: number): Snapshot => ({
  viewport: [1440, 900],
  entries: [
    {
      id: "card:My recent runs",
      kind: "card",
      box: [x, 0, 100, 100],
      cols,
      weight: "supporting",
      level: 2,
      size: "fs-small",
      ink: "ink-2 on sheet",
      contrast: 7,
    },
  ],
});

const browser = await launch();
if (process.env.WEB_LAYOUTS === "update") {
  // The one command that replaces the layouts after a change that was meant: `WEB_LAYOUTS=update sh scripts/web/gate.sh e2e`.
  // It draws every page, writes web/gates/layouts/*.json and runs nothing else; the change is reviewed as a diff of those files.
  const found = await walkPages(browser, { update: true });
  await browser.close();
  console.log(
    `web-e2e: the layouts are replaced; ${found.length} other finding(s) of the pages:\n  ${found.join("\n  ")}`,
  );
  process.exit(0);
}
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
        name: "a block that moved to other columns",
        findings: () => compare("Home", sampleBlock("9-12", 900), sampleBlock("7-12", 700)),
        want: /Home: card 'My recent runs' moved from column 9-12 to 7-12/,
      },
      {
        name: "a layout that is the same, to the grid",
        findings: () => compare("Home", sampleBlock("9-12", 900), sampleBlock("9-12", 904)),
        want: null,
      },
      {
        name: "a focal element off the thirds lines and below the top two thirds",
        findings: () => compositionOf(browser, "e2e/composition-off", "#far"),
        want: /not on a thirds line/,
      },
      {
        name: "a second element with the weight of the focal one",
        findings: () => compositionOf(browser, "e2e/composition-two", "#one"),
        want: /2 elements of the first screen have focal weight/,
      },
      {
        name: "a primary action that is not in the top right third",
        findings: () => compositionOf(browser, "e2e/composition-action", "#focal", "#act"),
        want: /the primary action #act is not in the top right third/,
      },
      {
        name: "a first screen of more than seven blocks",
        findings: () => compositionOf(browser, "e2e/composition-blocks", "#focal"),
        want: /holds 9 blocks, more than 7/,
      },
      {
        name: "a focal element that is not on the first screen",
        findings: () => compositionOf(browser, "e2e/composition-hidden", "#focal"),
        want: /not fully visible without scrolling/,
      },
      {
        name: "a control the keyboard cannot reach",
        findings: () => keyboardOf(browser, "e2e/keyboard-unreachable"),
        want: /cannot be reached by keyboard/,
      },
      {
        name: "a keyboard order that goes back up the page",
        findings: () => keyboardOf(browser, "e2e/keyboard-back"),
        want: /the keyboard goes back up the page/,
      },
      {
        name: "a page with no baseline",
        findings: () => differences("/new", undefined, {}),
        want: /it has no baseline/,
      },
      {
        name: "a routed page the browser gate does not walk",
        findings: () => coverage(["/"], ["/", "/new"]),
        want: /\/new: a routed page that the browser gate does not walk/,
      },
      {
        name: "a control with a tabindex above zero",
        findings: () => keyboardOf(browser, "e2e/keyboard-tabindex"),
        want: /tabindex above zero/,
      },
      {
        name: "a page that makes more requests than its budget",
        findings: () => overBudget("/ at 1440x900", "/", 41, { default: 40, pages: {} }),
        want: /41 requests while it opened, over its budget of 40/,
      },
      {
        name: "a scenario the contract does not declare",
        findings: refusedScenario,
        want: /getReadiness answer conflict, which its contract does not declare/,
      },
      {
        name: "an example the contract does not name",
        findings: () => refusedScenario({ listOrganizations: { example: "none" } }),
        want: /names the example none, which its contract does not declare/,
      },
      {
        name: "a named example of a response that has one example",
        findings: () => refusedScenario({ getReadiness: { example: "empty" } }),
        want: /names the example empty, which a response with one example does not have/,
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
        const walked = await inspect(browser, server.url, [
          "/",
          "/no/such/page",
          "/o/acme/members",
          "/repositories",
          "/pipelines",
          "/learn",
          "/settings",
          "/account/ssh-keys",
          "/account/tokens",
          "/deploy-keys",
          "/identity-providers",
          "/stations",
        ]);
        console.log(`web-e2e: walked ${[...walked.seen].join(", ")} in ${views.length} views each`);
        server.answer(nobody);
        const out = await inspect(
          browser,
          server.url,
          ["/", "/register", "/sign-in", "/setup", "/organization/sign-in", "/join", "/recover", cameBack],
          [me, memberMe],
        );
        server.answer({});
        console.log(`web-e2e: walked ${[...out.seen].join(", ")} signed out, in ${views.length} views each`);
        return [
          ...walked.findings,
          ...out.findings.map((f) => `signed out: ${f}`),
          ...(await operatorBehavior(browser, server)),
          ...(await visitorBehavior(browser, server)),
          ...(await notReady(browser, built.dist)),
          ...(await ceremonies(built.dist)),
          ...(await walkPages(browser, { update: false })),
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
