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

// The comments and constructs that switch a check off, in every form the tools of this application read. Spelled in parts, so
// that this file does not hold them itself.
const ignore = "ignore";
const switches: readonly [RegExp, string][] = [
  [new RegExp(["biome", ignore].join("-")), "a lint suppression"],
  [new RegExp(["eslint", "disable"].join("-")), "a lint suppression"],
  [new RegExp(`@ts-(${[ignore, "expect-error", "nocheck"].join("|")})`), "a type-check suppression"],
  [
    new RegExp(`\\b(istanbul|c8|v8|vitest|node:coverage)\\s+(${ignore}|disable|enable)\\b`, "i"),
    "a coverage exclusion",
  ],
  [new RegExp(`\\b${ignore}\\s+(next|start|stop|end|file|if|else)\\b`, "i"), "a coverage exclusion"],
  [new RegExp(`\\bas ${"unknown"} as\\b`), "a double assertion that bypasses the types"],
];

// files lists every file under dir: every text file is read, whatever its name. The installed packages, links and the gates'
// own fixtures (which hold these comments on purpose, and are protected) are not.
function files(dir: string): string[] {
  return readdirSync(dir, { withFileTypes: true }).flatMap((e) => {
    const p = path.join(dir, e.name);
    if (e.name === "node_modules" || e.isSymbolicLink() || p === path.join(webRoot, "gates", "fixtures")) {
      return [];
    }
    return e.isDirectory() ? files(p) : [p];
  });
}

function switchedOff(dir: string): string[] {
  const out: string[] = [];
  for (const f of files(dir)) {
    const bytes = readFileSync(f);
    if (bytes.includes(0)) {
      continue; // not text
    }
    bytes
      .toString("utf8")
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

// configurations finds a linter configuration other than the one at the root (web/biome.json, protected): a nested one can
// turn a rule off for its folder.
function configurations(dir: string): string[] {
  return files(dir)
    .filter((f) => /^\.?biome\.jsonc?$/.test(path.basename(f)) && f !== path.join(dir, "biome.json"))
    .map((f) => `${path.relative(dir, f)}: a linter configuration other than web/biome.json`);
}

function findings(dir: string): string[] {
  return [...configurations(dir), ...linted(dir), ...switchedOff(dir)];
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
    {
      name: "a nested configuration that turns a rule off",
      findings: () => findings(fixture("lint/nested-config")),
      want: /a linter configuration other than web\/biome.json/,
    },
    {
      name: "a coverage directive of Node",
      findings: () => findings(fixture("lint/coverage-comment")),
      want: /a coverage exclusion/,
    },
    {
      name: "a suppression in a JavaScript file",
      findings: () => findings(fixture("lint/js-file")),
      want: /a lint suppression/,
    },
    { name: "a clean component", findings: () => findings(fixture("lint/clean")), want: null },
  ],
  () => findings(webRoot),
);
