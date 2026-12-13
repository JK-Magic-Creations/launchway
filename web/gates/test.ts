// web-test: every unit test passes, none is focused or left out, and every file of the application is covered to the floor of
// quality/rules.json (coverage_floor), file by file, in statements, branches, functions and lines. The configuration is
// web/vite.config.ts (protected), named on the command line; any other test configuration is refused, and which files are
// measured is set here, so that no configuration can leave a file out.
import { readdirSync, readFileSync } from "node:fs";
import path from "node:path";
import { generate } from "./contract.ts";
import { failed, fixture, gate, rulesPath, tool, webRoot } from "./lib.ts";

const floor = (JSON.parse(readFileSync(rulesPath, "utf8")) as { coverage_floor: number }).coverage_floor;
if (typeof floor !== "number" || floor < 1) {
  throw new Error("web-test: quality/rules.json has no coverage_floor");
}

// configurations finds a test configuration other than vite.config.ts at the root: the test runner prefers its own file to it.
function configurations(dir: string): string[] {
  return readdirSync(dir, { recursive: true, encoding: "utf8" })
    .filter((f) => !f.split(path.sep).includes("node_modules"))
    .filter(
      (f) =>
        /^(vitest\.(config|workspace|projects)|vite\.config)\.[cm]?[jt]s$/.test(path.basename(f)) &&
        f !== "vite.config.ts",
    )
    .map((f) => `${f}: a test configuration other than vite.config.ts`);
}

function findings(dir: string): string[] {
  const refused = configurations(dir);
  if (refused.length > 0) {
    return refused;
  }
  const args = [
    "run",
    "--config",
    path.join(dir, "vite.config.ts"),
    "--coverage.include=src/**/*.{ts,tsx}",
    "--coverage.exclude=src/**/*.test.{ts,tsx}",
    "--allowOnly=false",
    "--passWithNoTests=false",
    "--coverage",
    "--coverage.thresholds.perFile",
    ...["statements", "branches", "functions", "lines"].map((m) => `--coverage.thresholds.${m}=${floor}`),
  ];
  return failed(tool("vitest/vitest.mjs", args, dir), "the unit tests");
}

generate();
await gate(
  "web-test",
  [
    { name: "a failing test", findings: () => findings(fixture("test/failing")), want: /AssertionError|expected/ },
    {
      name: "a file below the coverage floor",
      findings: () => findings(fixture("test/uncovered")),
      want: /does not meet .*threshold/,
    },
    { name: "a focused test", findings: () => findings(fixture("test/focused")), want: /unit tests failed/ },
    {
      name: "a test configuration that excludes a file",
      findings: () => findings(fixture("test/second-config")),
      want: /a test configuration other than vite.config.ts/,
    },
    { name: "a tested file", findings: () => findings(fixture("test/clean")), want: null },
  ],
  () => findings(webRoot),
);
