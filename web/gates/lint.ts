// web-lint: the linter's rules (web/biome.json: the recommended rules of every group, every accessibility rule, the React and
// test rules, and the stricter rules named there) with no finding of any level, and no comment anywhere that switches a check
// off: no lint or type suppression, no coverage exclusion, no double assertion that bypasses the types.
import { readdirSync, readFileSync } from "node:fs";
import path from "node:path";
import { generate } from "./contract.ts";
import { biome, fixture, gate, webRoot } from "./lib.ts";

function linted(dir: string): string[] {
  const r = biome(["lint", "--error-on-warnings", "--diagnostic-level=info", "--max-diagnostics=none", "."], dir);
  if (r.status !== 0 || /Found \d+ (error|warning|info)/.test(r.out)) {
    return [`the linter found something (exit ${r.status}):\n${r.out.trim()}`];
  }
  return [];
}

// The comments and constructs that switch a check off. Spelled in parts, so that this file does not hold them itself.
const switches: readonly [RegExp, string][] = [
  [new RegExp(["biome", "ignore"].join("-")), "a lint suppression"],
  [new RegExp(["eslint", "disable"].join("-")), "a lint suppression"],
  [new RegExp(`@ts-(${["ignore", "expect-error", "nocheck"].join("|")})`), "a type-check suppression"],
  [new RegExp(`(istanbul|c8|v8) ${"ignore"}`), "a coverage exclusion"],
  [new RegExp(`\\bas ${"unknown"} as\\b`), "a double assertion that bypasses the types"],
];

const sources = new Set([".ts", ".tsx", ".css", ".json", ".html"]);

function files(dir: string): string[] {
  return readdirSync(dir, { withFileTypes: true }).flatMap((e) => {
    const p = path.join(dir, e.name);
    if (e.name === "node_modules" || e.isSymbolicLink()) {
      return [];
    }
    if (e.isDirectory()) {
      return files(p);
    }
    return sources.has(path.extname(e.name)) && e.name !== "package-lock.json" ? [p] : [];
  });
}

function switchedOff(dir: string): string[] {
  const out: string[] = [];
  for (const f of files(dir)) {
    readFileSync(f, "utf8")
      .split("\n")
      .forEach((line, i) => {
        for (const [re, what] of switches) {
          if (re.test(line)) {
            out.push(`${path.relative(dir, f)}:${i + 1}: ${what}: ${line.trim()}`);
          }
        }
      });
  }
  return out;
}

function findings(dir: string): string[] {
  return [...linted(dir), ...switchedOff(dir)];
}

generate();
await gate(
  "web-lint",
  [
    {
      name: "an image with no text alternative",
      findings: () => findings(fixture("lint/no-alt")),
      want: /a11y\/useAltText/,
    },
    { name: "a non-null assertion", findings: () => findings(fixture("lint/non-null")), want: /noNonNullAssertion/ },
    { name: "a focused test", findings: () => findings(fixture("lint/focused-test")), want: /noFocusedTests/ },
    { name: "a lint suppression", findings: () => findings(fixture("lint/lint-comment")), want: /a lint suppression/ },
    {
      name: "a type-check suppression",
      findings: () => findings(fixture("lint/type-comment")),
      want: /a type-check suppression/,
    },
    {
      name: "a double assertion",
      findings: () => findings(fixture("lint/double-assertion")),
      want: /double assertion/,
    },
    { name: "a clean component", findings: () => findings(fixture("lint/clean")), want: null },
  ],
  () => findings(webRoot),
);
