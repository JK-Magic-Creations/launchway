// web-types: the strict type check of everything web/tsconfig.json includes: the application, its tests, the gates and the build
// configuration. Every strict option is on; nothing is checked loosely. Its fixtures also prove the client generator: a cookie
// parameter is left to the browser, a parameter in an unknown place is refused, and a value that
// is only ever sent (writeOnly) is a field of a body and never of an answer.
import { readFileSync } from "node:fs";
import path from "node:path";
import { render } from "./contract.ts";
import { failed, fixture, gate, tool, webRoot } from "./lib.ts";

function findings(dir: string): string[] {
  return failed(tool("typescript/bin/tsc", ["-p", path.join(dir, "tsconfig.json")], dir), "the type check");
}

// generated returns what is wrong with the client generated from a fixture's contract: one operation, with a cookie and a
// header. The page can neither read nor set a cookie, so the call takes none; the header stays. A refusal is a finding.
function generated(name: string): string[] {
  try {
    const out = render(readFileSync(path.join(fixture(name), "contract.yaml"), "utf8"));
    return [
      ...(out.includes("lw_session") ? ["the generated client takes the cookie lw_session"] : []),
      ...(out.includes('"X-Example"') ? [] : ["the generated client lost the header X-Example"]),
    ];
  } catch (err) {
    return [String(err)];
  }
}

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
    {
      name: "a parameter in an unknown place, which the client generator refuses",
      findings: () => generated("types/unknown-parameter"),
      want: /has a parameter in matrix, which the generator does not know/,
    },
    {
      name: "a cookie parameter, which the generated client leaves to the browser",
      findings: () => generated("types/cookie-parameter"),
      want: null,
    },
    { name: "a secret in a body", findings: () => generated("types/secret-body"), want: null },
    {
      name: "a secret in an answer, which the client generator refuses",
      findings: () => generated("types/secret-answer"),
      want: /Connection\.client_secret is writeOnly and is in an answer/,
    },
  ],
  () => findings(webRoot),
);
