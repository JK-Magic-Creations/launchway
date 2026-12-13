// web-format: every file of the application is formatted as the formatter writes it (web/biome.json). Nothing is skipped
// but what the configuration's includes leave out: the installed packages and the build output, which live outside the tree.
import { generate } from "./contract.ts";
import { biome, failed, fixture, gate, webRoot } from "./lib.ts";

function findings(dir: string): string[] {
  return failed(biome(["format", "--max-diagnostics=none", "."], dir), "the formatter");
}

generate();
await gate(
  "web-format",
  [
    {
      name: "a file the formatter would change",
      findings: () => findings(fixture("format/bad")),
      want: /formatter failed/,
    },
    { name: "a formatted file", findings: () => findings(fixture("format/good")), want: null },
  ],
  () => findings(webRoot),
);
