// web-dependencies: the packages of web/package.json and web/package-lock.json.
//  - package.json names every package at one exact version, and nothing that changes what is installed behind the lock file
//    (overrides, resolutions, bundled or peer packages, install scripts).
//  - The lock file agrees with package.json, and every package in it comes from the public registry at an https address with a
//    sha512 integrity hash: no link, no Git or file source. npm checks the hash on every install, and no install runs a script.
//  - Every package, for development or not, carries a license that quality/rules.json lists (the list the Go gate uses).
// It needs no network. The advisories are web-audit's.
import { existsSync, readFileSync } from "node:fs";
import path from "node:path";
import { fixture, gate, rulesPath, webRoot } from "./lib.ts";

type Manifest = Record<string, unknown> & {
  dependencies?: Record<string, string>;
  devDependencies?: Record<string, string>;
  scripts?: Record<string, string>;
};
type LockEntry = { resolved?: string; integrity?: string; link?: boolean; license?: string; version?: string };
type Lock = { lockfileVersion?: number; packages?: Record<string, LockEntry & Manifest> };

const allowed = new Set((JSON.parse(readFileSync(rulesPath, "utf8")) as { licenses: string[] }).licenses);
const exact = /^\d+\.\d+\.\d+$/;
const refusedKeys = [
  "overrides",
  "resolutions",
  "bundleDependencies",
  "bundledDependencies",
  "peerDependencies",
  "optionalDependencies",
];
const installHooks = ["preinstall", "install", "postinstall", "prepare"];

// licensed says whether an SPDX expression is satisfied by the allowed licenses: each side of an AND, either side of an OR.
function licensed(expression: string): boolean {
  const e = expression.trim().replace(/^\((.*)\)$/, "$1");
  if (/\sOR\s/.test(e)) {
    return e.split(/\sOR\s/).some(licensed);
  }
  if (/\sAND\s/.test(e)) {
    return e.split(/\sAND\s/).every(licensed);
  }
  return allowed.has(e);
}

function manifestFindings(m: Manifest): string[] {
  const out: string[] = [];
  for (const key of refusedKeys) {
    if (m[key] !== undefined) {
      out.push(`package.json: ${key} changes what is installed behind the lock file`);
    }
  }
  for (const hook of installHooks) {
    if (m.scripts?.[hook] !== undefined) {
      out.push(`package.json: the script ${hook} would run on install`);
    }
  }
  for (const [name, version] of Object.entries({ ...m.dependencies, ...m.devDependencies })) {
    if (!exact.test(version)) {
      out.push(`package.json: ${name} is ${version}, not one exact version`);
    }
  }
  return out;
}

function lockFindings(m: Manifest, lock: Lock): string[] {
  const out: string[] = [];
  if (lock.lockfileVersion !== 3) {
    out.push("package-lock.json: not a lock file of version 3");
  }
  const root = lock.packages?.[""];
  for (const kind of ["dependencies", "devDependencies"] as const) {
    if (JSON.stringify(root?.[kind] ?? {}) !== JSON.stringify(m[kind] ?? {})) {
      out.push(`package-lock.json: its ${kind} differ from package.json`);
    }
  }
  for (const [key, p] of Object.entries(lock.packages ?? {})) {
    if (key !== "") {
      out.push(...entryFindings(key, p));
    }
  }
  return out;
}

// entryFindings judges one package of the lock file: where it comes from, its hash and its license.
function entryFindings(key: string, p: LockEntry): string[] {
  const out: string[] = [];
  if (p.link === true || !(p.resolved ?? "").startsWith("https://registry.npmjs.org/")) {
    out.push(`package-lock.json: ${key} does not come from https://registry.npmjs.org/ (${p.resolved ?? "a link"})`);
  }
  if (!(p.integrity ?? "").startsWith("sha512-")) {
    out.push(`package-lock.json: ${key} has no sha512 integrity hash`);
  }
  if (p.license === undefined || !licensed(p.license)) {
    const license = p.license ?? "(none)";
    out.push(
      `package-lock.json: ${key} ${p.version ?? ""} has the license ${license}, which quality/rules.json does not list`,
    );
  }
  return out;
}

// installedFindings compares the license each installed package states in its own package.json with the one the lock file
// records, so that a hand-edited lock cannot name a license the package does not carry. A package installed at another version
// than the lock names (an install older than the lock) is not compared: the lock is judged before anything is installed from it.
function installedFindings(dir: string, lock: Lock): string[] {
  const out: string[] = [];
  for (const [key, p] of Object.entries(lock.packages ?? {})) {
    const manifest = path.join(dir, key, "package.json");
    if (key === "" || !existsSync(manifest)) {
      continue;
    }
    const own = JSON.parse(readFileSync(manifest, "utf8")) as { version?: string; license?: unknown };
    const license = typeof own.license === "string" ? own.license : JSON.stringify(own.license ?? null);
    if (own.version === p.version && license !== p.license) {
      out.push(`${key}: the package says its license is ${license}, the lock file says ${p.license ?? "(none)"}`);
    }
  }
  return out;
}

function findings(dir: string): string[] {
  const m = JSON.parse(readFileSync(path.join(dir, "package.json"), "utf8")) as Manifest;
  const lock = JSON.parse(readFileSync(path.join(dir, "package-lock.json"), "utf8")) as Lock;
  return [...manifestFindings(m), ...lockFindings(m, lock), ...installedFindings(dir, lock)];
}

await gate(
  "web-dependencies",
  [
    {
      name: "a license the rules do not list",
      findings: () => findings(fixture("dependencies/license")),
      want: /GPL-3.0-only, which quality\/rules.json does not list/,
    },
    {
      name: "a version range",
      findings: () => findings(fixture("dependencies/range")),
      want: /\^1\.2\.8, not one exact version/,
    },
    {
      name: "a package from Git",
      findings: () => findings(fixture("dependencies/source")),
      want: /does not come from https:\/\/registry.npmjs.org/,
    },
    {
      name: "a package without an integrity hash",
      findings: () => findings(fixture("dependencies/integrity")),
      want: /no sha512 integrity hash/,
    },
    {
      name: "a lock file that names another license than the package",
      findings: () => findings(fixture("dependencies/license-differs")),
      want: /the package says its license is GPL-3.0-only, the lock file says MIT/,
    },
    { name: "a clean lock file", findings: () => findings(fixture("dependencies/clean")), want: null },
  ],
  () => findings(webRoot),
);
