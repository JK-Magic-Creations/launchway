// web-test: every unit test passes, none is focused or left out, and every file of the application is covered to the floor of
// quality/rules.json (coverage_floor), file by file, in statements, branches, functions and lines.
import { readFileSync } from "node:fs";
import { generate } from "./contract.ts";
import { failed, fixture, gate, rulesPath, tool, webRoot } from "./lib.ts";

const floor = (JSON.parse(readFileSync(rulesPath, "utf8")) as { coverage_floor: number }).coverage_floor;
if (typeof floor !== "number" || floor < 1) {
  throw new Error("web-test: quality/rules.json has no coverage_floor");
}

function findings(dir: string): string[] {
  const args = [
    "run",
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
    { name: "a tested file", findings: () => findings(fixture("test/clean")), want: null },
  ],
  () => findings(webRoot),
);
