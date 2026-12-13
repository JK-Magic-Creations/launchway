// The generated client, src/api/contract.gen.ts, is committed and is what the contract, api/openapi.yaml, generates: a stale,
// edited or missing copy fails, so no gate needs another to have written it first. Part of the generated gate.
import { readFileSync, writeFileSync } from "node:fs";
import path from "node:path";
import { formatted, generatedPath, stale } from "./contract.ts";
import { contractPath, fixture, gate, scratch } from "./lib.ts";

const contract = readFileSync(contractPath, "utf8");
const other = readFileSync(path.join(fixture("types/cookie-parameter"), "contract.yaml"), "utf8");

// copy writes text as a committed module in a scratch directory and returns its path.
function copy(text: string): string {
  const file = path.join(scratch("generated"), "contract.gen.ts");
  writeFileSync(file, text);
  return file;
}

await gate(
  "generated (web)",
  [
    {
      name: "a client generated from another contract",
      findings: () => stale(copy(formatted(other)), contract),
      want: /differs/,
    },
    {
      name: "a client edited by hand",
      findings: () => stale(copy(`${formatted(contract)}// edited\n`), contract),
      want: /differs/,
    },
    { name: "no client", findings: () => stale(path.join(scratch("generated"), "none.ts"), contract), want: /missing/ },
    { name: "the client of the contract", findings: () => stale(copy(formatted(contract)), contract), want: null },
  ],
  () => stale(generatedPath, contract),
);
