// web-types: the strict type check of everything web/tsconfig.json includes: the application, its tests, the gates and the build
// configuration. Every strict option is on; nothing is checked loosely.
import path from "node:path";
import { generate } from "./contract.ts";
import { failed, fixture, gate, tool, webRoot } from "./lib.ts";

function findings(dir: string): string[] {
  return failed(tool("typescript/bin/tsc", ["-p", path.join(dir, "tsconfig.json")], dir), "the type check");
}

generate();
await gate(
  "web-types",
  [
    { name: "a value of the wrong type", findings: () => findings(fixture("types/wrong-type")), want: /TS2322/ },
    {
      name: "an index read as if it were always there",
      findings: () => findings(fixture("types/unchecked-index")),
      want: /TS18048|TS2532/,
    },
    { name: "a well-typed module", findings: () => findings(fixture("types/clean")), want: null },
  ],
  () => findings(webRoot),
);
