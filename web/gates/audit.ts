// web-audit: npm audit finds no advisory of any severity for any locked package, for development or not. It asks the registry
// for the advisories, so it is the one web gate that needs the network; every other check of the packages is web-dependencies'.
// It runs in a scratch directory that holds only package.json and the lock file, with the registry, the packages it judges and
// an empty npm configuration given on the command line, so that no .npmrc can leave packages out or send the question elsewhere;
// and it refuses an .npmrc in web/.
import { copyFileSync, existsSync, writeFileSync } from "node:fs";
import path from "node:path";
import { fixture, gate, run, scratch, webRoot } from "./lib.ts";

function findings(dir: string): string[] {
  if (existsSync(path.join(dir, ".npmrc"))) {
    return [".npmrc: an npm configuration in web/, which could change what is installed or audited"];
  }
  const copy = scratch("audit");
  for (const f of ["package.json", "package-lock.json"]) {
    copyFileSync(path.join(dir, f), path.join(copy, f));
  }
  const user = path.join(copy, "user-npmrc");
  const global = path.join(copy, "global-npmrc");
  writeFileSync(user, "");
  writeFileSync(global, "");
  const args = [
    "audit",
    "--package-lock-only",
    "--audit-level=low",
    "--no-fund",
    "--registry=https://registry.npmjs.org/",
  ];
  const env = {
    npm_config_userconfig: user,
    npm_config_globalconfig: global,
    npm_config_omit: "",
    npm_config_include: "dev",
  };
  const r = run("npm", [...args, "--include=dev", "--include=optional", "--include=peer"], copy, env);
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
    {
      name: "an npm configuration that leaves out the development packages",
      findings: () => findings(fixture("audit/omit-dev")),
      want: /an npm configuration in web/,
    },
    { name: "a lock file with no advisory", findings: () => findings(fixture("audit/clean")), want: null },
  ],
  () => findings(webRoot),
);
