// web-build: the application builds, and what it ships holds nothing it should not.
//  - Every module in the bundle is product code: a source of web/src (or a module's web package) that is not a test, or a package
//    the application depends on to run. A test, a test helper, a gate, a fixture or a development package in the bundle fails.
//  - No text of the contract's examples is in the bundle: the examples are what the browser gate's test server answers with, so
//    finding one in the bundle means the application carries invented data.
//  - index.html holds no inline script, inline style or event attribute; no source map ships.
//  - The content security policy (security-headers.json) names no origin but the page's own and allows no inline code or eval.
// It then reports the size of each file it ships. The sizes are a report, not a limit.
import { readdirSync, readFileSync, statSync } from "node:fs";
import path from "node:path";
import { gzipSync } from "node:zlib";
import { parse } from "yaml";
import { type Built, bundle } from "./bundle.ts";
import { generate } from "./contract.ts";
import { contractPath, fixture, gate, scratch, webRoot } from "./lib.ts";
import { policy } from "./serve.ts";

type Lock = { packages: Record<string, { dev?: boolean }> };

// shipped is the set of packages the application may ship: those of the lock file that are not for development only.
function shipped(): Set<string> {
  const lock = JSON.parse(readFileSync(path.join(webRoot, "package-lock.json"), "utf8")) as Lock;
  return new Set(
    Object.entries(lock.packages)
      .filter(([key, p]) => key !== "" && p.dev !== true)
      .map(([key]) => key.slice(key.lastIndexOf("node_modules/") + "node_modules/".length)),
  );
}

function isTest(file: string): boolean {
  return /\.test\.[jt]sx?$/.test(file) || path.basename(file).startsWith("testing.");
}

// foreign lists the modules of the bundle that are not product code of the application at root.
function foreign(modules: readonly string[], root: string, packages: ReadonlySet<string>): string[] {
  const out: string[] = [];
  const src = path.join(root, "src") + path.sep;
  for (const raw of modules) {
    const id = raw.split("?")[0] ?? raw;
    if (id.startsWith("\0") || id === path.join(root, "index.html")) {
      continue; // the bundler's own runtime helpers, and the page itself
    }
    const pkg = /node_modules\/((?:@[^/]+\/)?[^/]+)\//.exec(id)?.[1];
    if (pkg !== undefined) {
      if (!packages.has(pkg)) {
        out.push(`the bundle holds the package ${pkg}, which is not one the application depends on to run`);
      }
    } else if (!id.startsWith(src) || isTest(id)) {
      out.push(`the bundle holds ${path.relative(root, id)}, which is not product code`);
    } else if (!/\.(tsx?|css)$/.test(id)) {
      out.push(`the bundle holds ${path.relative(root, id)}, which is not TypeScript or CSS: no check reads it`);
    }
  }
  return out;
}

function examples(node: unknown, out: Set<string>, inExample: boolean): Set<string> {
  if (typeof node === "string" && inExample && node.length >= 12) {
    out.add(node);
  } else if (Array.isArray(node)) {
    for (const n of node) {
      examples(n, out, inExample);
    }
  } else if (typeof node === "object" && node !== null) {
    for (const [k, v] of Object.entries(node)) {
      examples(v, out, inExample || k === "example" || k === "examples");
    }
  }
  return out;
}

function files(dir: string): string[] {
  return readdirSync(dir, { withFileTypes: true }).flatMap((e) =>
    e.isDirectory() ? files(path.join(dir, e.name)) : [path.join(dir, e.name)],
  );
}

// pageFindings finds inline code in the page: a script without a source, a style, an event attribute.
function pageFindings(text: string): string[] {
  const checks: readonly [RegExp, string][] = [
    [/<script(?![^>]*\bsrc=)[^>]*>/i, "index.html: an inline script"],
    [/<style\b|\sstyle=/i, "index.html: an inline style"],
    [/\son[a-z]+=/i, "index.html: an event attribute"],
  ];
  return checks.filter(([re]) => re.test(text)).map(([, what]) => what);
}

// What the build writes, and nothing else: the page, the icon, and the hashed script and style sheet. Anything else in the output
// came from the public folder or a plugin and was checked by no gate.
const expectedOutput: readonly RegExp[] = [/^index\.html$/, /^icon\.svg$/, /^assets\/[\w-]+\.(js|css)$/];

// shippedText finds what the built files must not hold.
function shippedText(dist: string, forbidden: ReadonlySet<string>): string[] {
  const out: string[] = [];
  for (const f of files(dist)) {
    const rel = path.relative(dist, f);
    if (!expectedOutput.some((re) => re.test(rel))) {
      out.push(`${rel}: not a file the build is expected to write`);
    }
    const text = readFileSync(f, "utf8");
    if (rel.endsWith(".map") || text.includes("sourceMappingURL")) {
      out.push(`${rel}: a source map ships`);
    }
    const found = [...forbidden].filter((value) => text.includes(value));
    out.push(
      ...found.map(
        (v) => `${rel}: holds ${JSON.stringify(v)}, an example of the contract: invented data in the bundle`,
      ),
    );
    if (rel === "index.html") {
      out.push(...pageFindings(text));
    }
  }
  return out;
}

const allowedSources = new Set(["'self'", "'none'", "'script'"]);
const requiredDirectives = [
  "default-src",
  "script-src",
  "style-src",
  "connect-src",
  "frame-ancestors",
  "base-uri",
  "object-src",
];

// policyFindings judges a content security policy: only the page's own origin, nothing inline, no eval.
function policyFindings(csp: Readonly<Record<string, readonly string[]>>): string[] {
  const out: string[] = [];
  for (const d of requiredDirectives) {
    if (csp[d] === undefined) {
      out.push(`the content security policy has no ${d}`);
    }
  }
  if (csp["default-src"]?.join(" ") !== "'none'") {
    out.push("the content security policy's default-src is not 'none'");
  }
  for (const [d, sources] of Object.entries(csp)) {
    for (const s of sources) {
      if (!allowedSources.has(s)) {
        out.push(`the content security policy allows ${s} in ${d}: only 'self' and 'none' are allowed`);
      }
    }
  }
  return out;
}

function report(dist: string): void {
  console.log("web-build: what ships (a report, not a limit):");
  let raw = 0;
  let gz = 0;
  for (const f of files(dist).sort()) {
    const bytes = statSync(f).size;
    const zipped = gzipSync(readFileSync(f)).length;
    raw += bytes;
    gz += zipped;
    console.log(
      `  ${path.relative(dist, f).padEnd(40)} ${String(bytes).padStart(9)} bytes ${String(zipped).padStart(9)} gzip`,
    );
  }
  console.log(`  ${"total".padEnd(40)} ${String(raw).padStart(9)} bytes ${String(gz).padStart(9)} gzip`);
}

// The examples of the contract, less its vocabulary: an error code and its title (x-launchway-errors) are names the application
// may use, while an id, a slug or a message of an example is data.
function forbiddenText(): Set<string> {
  const contract = parse(readFileSync(contractPath, "utf8")) as {
    "x-launchway-errors"?: Record<string, { title?: string }>;
  };
  const out = examples(contract, new Set(), false);
  for (const [code, e] of Object.entries(contract["x-launchway-errors"] ?? {})) {
    out.delete(code);
    out.delete(e.title ?? "");
  }
  return out;
}

const forbidden = forbiddenText();

async function judged(built: Built, root: string): Promise<string[]> {
  return [...foreign(built.modules, root, shipped()), ...shippedText(built.dist, forbidden)];
}

async function fixtureBuild(name: string): Promise<string[]> {
  const root = fixture(name);
  return judged(await bundle(path.join(root, "dist"), root), root);
}

generate();
await gate(
  "web-build",
  [
    {
      name: "a test file in the bundle",
      findings: () => fixtureBuild("build/test-in-bundle"),
      want: /answers\.test\.ts, which is not product code/,
    },
    {
      name: "a development package in the bundle",
      findings: () => fixtureBuild("build/dev-package"),
      want: /the package yaml/,
    },
    {
      name: "an example of the contract in the bundle",
      findings: () => fixtureBuild("build/example-data"),
      want: /an example of the contract/,
    },
    {
      name: "an inline script in the page",
      findings: () => fixtureBuild("build/inline-script"),
      want: /an inline script/,
    },
    {
      name: "a JavaScript module in the bundle",
      findings: () => fixtureBuild("build/js-module"),
      want: /src\/extra.js, which is not TypeScript or CSS/,
    },
    {
      name: "a file of the public folder",
      findings: () => fixtureBuild("build/public-file"),
      want: /demo.json: not a file the build is expected to write/,
    },
    { name: "a clean application", findings: () => fixtureBuild("build/clean"), want: null },
    {
      name: "a policy that allows inline code",
      findings: () =>
        policyFindings({ ...policy().contentSecurityPolicy, "script-src": ["'self'", "'unsafe-inline'"] }),
      want: /allows 'unsafe-inline'/,
    },
    {
      name: "a policy that names another origin",
      findings: () =>
        policyFindings({ ...policy().contentSecurityPolicy, "connect-src": ["'self'", "https://example.com"] }),
      want: /allows https:\/\/example.com/,
    },
  ],
  async () => {
    const built = await bundle(scratch("build-dist"));
    const found = [...(await judged(built, webRoot)), ...policyFindings(policy().contentSecurityPolicy)];
    report(built.dist);
    return found;
  },
);
