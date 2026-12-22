// Every routed page in a browser, in the order of the checks of pagecheck.ts: composition, accessibility and layout. The pages of a
// signed-in person and of the operator are drawn by a build with sample data, which stands in for the server's data on a development
// instance; the entrances (sign in, set up, join, recover) are drawn by the build that ships, signed out. web-e2e runs this with the
// committed layouts, or with WEB_LAYOUTS=update (see web/gates/e2e.ts) replaces them.
import { mkdirSync } from "node:fs";
import { tmpdir } from "node:os";
import path from "node:path";
import type { Browser } from "playwright-core";
import { readLayout, sampleApplication, writeLayout } from "./layoutfiles.ts";
import { bundle } from "./bundle.ts";
import { scratch } from "./lib.ts";
import {
  accessibility,
  composition,
  coverageOfBriefs,
  differences,
  frontTarget,
  layouts,
  requestsSeen,
  shippedTargets,
  startedTarget,
  signedOutTargets,
  type Target,
  targets,
} from "./pagecheck.ts";
import { serve } from "./serve.ts";

type Mode = { readonly update: boolean };

// A picture of each page in each view is saved as a file outside the repository (WEB_SHOTS, else a directory of the system's temporary
// one), for people to look at: no picture is committed.
const shots = process.env.WEB_SHOTS ?? path.join(tmpdir(), "launchway-web-shots");

async function checkPage(browser: Browser, origin: string, t: Target, mode: Mode): Promise<string[]> {
  const found = [...(await composition(browser, origin, t)), ...(await accessibility(browser, origin, t))];
  const name = t.baseline ?? t.path;
  const now = await layouts(browser, origin, t, shots);
  if (mode.update) {
    writeLayout(name, now);
    return found;
  }
  return [...found, ...differences(name, readLayout(name), now)];
}

// Pages checked at once. Each check opens browser contexts of its own and only reads, so pages do not touch each other.
const walkers = 4;

// checkPages checks pages side by side and returns what it found in the order of the pages.
async function checkPages(browser: Browser, origin: string, pages: readonly Target[], mode: Mode): Promise<string[]> {
  const found = new Map<Target, string[]>();
  const queue = [...pages];
  const walker = async () => {
    for (let t = queue.shift(); t !== undefined; t = queue.shift()) {
      found.set(t, await checkPage(browser, origin, t, mode));
    }
  };
  await Promise.all(Array.from({ length: walkers }, walker));
  return pages.flatMap((t) => found.get(t) ?? []);
}

/** walkPages checks every routed page and returns what it found, or (in update mode) writes the layouts and returns the rest. */
export async function walkPages(browser: Browser, mode: Mode): Promise<string[]> {
  mkdirSync(shots, { recursive: true });
  console.log(`web-e2e: pictures of the pages are saved in ${shots}`);
  const found: string[] = [...coverageOfBriefs()];
  const { server, organization } = await sampleApplication();
  try {
    found.push(...(await checkPages(browser, server.url, targets(organization), mode)));
  } finally {
    await server.close();
  }
  const built = await bundle(scratch("entrance-dist"));
  const entrance = await serve(built.dist, { getOperatorMe: "unauthenticated", getMemberMe: "unauthenticated" });
  try {
    const visitor = [frontTarget, ...signedOutTargets];
    found.push(...(await checkPages(browser, entrance.url, visitor, mode)).map((f) => `signed out: ${f}`));
  } finally {
    await entrance.close();
  }
  const shipped = await serve(built.dist, { getOperatorMe: "unauthenticated" });
  try {
    found.push(...(await checkPages(browser, shipped.url, shippedTargets, mode)).map((f) => `shipped build: ${f}`));
    shipped.answer({ getOperatorMe: "unauthenticated", listMembers: { example: "invited" } });
    found.push(...(await checkPages(browser, shipped.url, [startedTarget], mode)).map((f) => `shipped build: ${f}`));
  } finally {
    await shipped.close();
  }
  console.log(`web-e2e: requests while each page opened: ${[...requestsSeen].map(([p, n]) => `${p} ${n}`).join(", ")}`);
  return found;
}
