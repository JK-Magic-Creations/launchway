// The committed layout baselines (WD-80): one JSON file for each routed page under web/gates/baselines, and the one command that
// replaces them after a change that was meant: `WEB_BASELINES=update sh scripts/web/gate.sh e2e` (it draws the pages, writes the files and runs nothing else).
import { existsSync, mkdirSync, readFileSync, writeFileSync } from "node:fs";
import path from "node:path";
import { bundle } from "./bundle.ts";
import type { Baseline } from "./layout.ts";
import { biome, scratch, webRoot } from "./lib.ts";
import { serve } from "./serve.ts";

type Running = Awaited<ReturnType<typeof serve>>;

const dir = path.join(webRoot, "gates", "baselines");

/** slugOf is the file name of a page's baseline: its name with the slashes, spaces and colons of its parameters made into hyphens; the shipped build's pages are named "shipped" and their path. */
function slugOf(pagePath: string): string {
  const slug = pagePath.replaceAll(/[/: ]+/g, "-").replaceAll(/^-+|-+$/g, "");
  return slug === "" ? "home" : slug;
}

export function readBaseline(pagePath: string): Baseline | undefined {
  const file = path.join(dir, `${slugOf(pagePath)}.json`);
  return existsSync(file) ? (JSON.parse(readFileSync(file, "utf8")) as Baseline) : undefined;
}

export function writeBaseline(pagePath: string, baseline: Baseline): void {
  mkdirSync(dir, { recursive: true });
  const file = path.join(dir, `${slugOf(pagePath)}.json`);
  writeFileSync(file, `${JSON.stringify(baseline, null, 1)}\n`);
  biome(["format", "--write", file]);
}

/** sampleApplication builds the application the way a development instance is built, with sample data, and serves it with the test
 * server, which answers everything else with the contract's own examples. It is a gate's own build: nothing of it is shipped. */
export async function sampleApplication(): Promise<{ readonly server: Running; readonly organization: string }> {
  const before = process.env.VITE_SAMPLE_DATA;
  process.env.VITE_SAMPLE_DATA = "1";
  try {
    const built = await bundle(scratch("sample-dist"));
    const server = await serve(built.dist);
    const answer = (await (await fetch(`${server.url}/v1/operator/organizations`)).json()) as {
      items?: readonly { id?: string }[];
    };
    return { server, organization: answer.items?.[0]?.id ?? "unknown" };
  } finally {
    if (before === undefined) {
      delete process.env.VITE_SAMPLE_DATA;
    } else {
      process.env.VITE_SAMPLE_DATA = before;
    }
  }
}
