// web-audit: npm audit finds no advisory of any severity for any locked package, for development or not. It asks the registry
// for the advisories, so it is the one web gate that needs the network; every other check of the packages is web-dependencies'.
import { fixture, gate, run, webRoot } from "./lib.ts";

function findings(dir: string): string[] {
  const r = run("npm", ["audit", "--package-lock-only", "--audit-level=low", "--no-fund"], dir);
  return r.status === 0 ? [] : [`npm audit (exit ${r.status}):\n${r.out.trim()}`];
}

await gate(
  "web-audit",
  [
    {
      name: "a package with a known advisory",
      findings: () => findings(fixture("audit/vulnerable")),
      want: /npm audit/,
    },
    { name: "a lock file with no advisory", findings: () => findings(fixture("audit/clean")), want: null },
  ],
  () => findings(webRoot),
);
