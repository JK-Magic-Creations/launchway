// web-build: the application builds, and what it ships holds nothing it should not.
//  - Every module in the bundle is product code: a source of web/src (or a module's web package) that is not a test, or a package
//    the application depends on to run. A test, a test helper, a gate, a fixture or a development package in the bundle fails.
//  - No text of the contract's examples is in the bundle: the examples are what the browser gate's test server answers with, so
//    finding one in the bundle means the application carries invented data.
//  - index.html holds no inline script, inline style or event attribute; no source map ships.
//  - The content security policy (security-headers.json) names no origin but the page's own and allows no inline code or eval.
//  - One font file ships, our own, by its name, its SHA-256 and a size limit of its own (font.json); any other is refused.
// It then reports the size of each file it ships, and refuses the ones over the budgets of budgets.json (WD-70).
import { createHash, randomBytes } from "node:crypto";
import { mkdirSync, readdirSync, readFileSync, statSync, writeFileSync } from "node:fs";
import path from "node:path";
import { gzipSync } from "node:zlib";
import { parse } from "yaml";
import { type Built, bundle } from "./bundle.ts";
import font from "./font.json" with { type: "json" };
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

// isSample finds the sample data: everything under src/sample, and every sample.ts, except the flag that says whether a build has it.
function isSample(id: string, src: string): boolean {
  return (
    id.startsWith(src) &&
    id !== path.join(src, "sample", "flag.ts") &&
    (id.startsWith(path.join(src, "sample") + path.sep) || /\/sample\.ts$/.test(id))
  );
}

// foreign lists the modules of the bundle that are not product code of the application at root.
function foreign(modules: readonly string[], root: string, packages: ReadonlySet<string>): string[] {
  const src = path.join(root, "src") + path.sep;
  return modules.flatMap((raw) => {
    const id = raw.split("?")[0] ?? raw;
    return id.startsWith("\0") || id === path.join(root, "index.html") ? [] : judgeModule(id, root, src, packages);
  });
}

// judgeModule says what is wrong with one module of the bundle, if anything.
function judgeModule(id: string, root: string, src: string, packages: ReadonlySet<string>): string[] {
  const pkg = /node_modules\/((?:@[^/]+\/)?[^/]+)\//.exec(id)?.[1];
  if (pkg !== undefined) {
    return packages.has(pkg)
      ? []
      : [`the bundle holds the package ${pkg}, which is not one the application depends on to run`];
  }
  if (isSample(id, src)) {
    return [`the bundle holds ${path.relative(root, id)}, sample data: a production build holds none`];
  }
  if (!id.startsWith(src) || isTest(id)) {
    return [`the bundle holds ${path.relative(root, id)}, which is not product code`];
  }
  return /\.(tsx?|css)$/.test(id)
    ? []
    : [`the bundle holds ${path.relative(root, id)}, which is not TypeScript or CSS: no check reads it`];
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

// The one font file the build may write: our own cut of the title font. fontFindings holds it to its bytes.
const fontOutput = /^assets\/cantarell-extrabold-[\w-]+\.woff2$/;

// What the build writes, and nothing else: the page, the icon, the hashed script and style sheet, and the font. Anything else in the output
// came from the public folder or a plugin and was checked by no gate.
const expectedOutput: readonly RegExp[] = [/^index\.html$/, /^icon\.svg$/, /^assets\/[\w-]+\.(js|css)$/, fontOutput];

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

type Font = { readonly sha256: string; readonly limit: number };

// fontFindings holds the font of a build to the one that was reviewed: one file, with the recorded bytes, under its own limit.
function fontFindings(dist: string, want: Font): string[] {
  const found = files(dist).filter((f) => fontOutput.test(path.relative(dist, f)));
  const out = found.length === 1 ? [] : [`the build holds ${found.length} font files: exactly one is wanted`];
  for (const f of found) {
    const rel = path.relative(dist, f);
    const bytes = readFileSync(f);
    if (createHash("sha256").update(bytes).digest("hex") !== want.sha256) {
      out.push(`${rel}: the font is not the reviewed one: its SHA-256 differs from web/gates/font.json`);
    }
    if (bytes.length > want.limit) {
      out.push(`${rel} is ${bytes.length} bytes, over the font's limit of ${want.limit}`);
    }
  }
  return out;
}

// fontBuild writes a build that holds only the named files, for the fixtures of the font.
function fontBuild(names: readonly string[], text: string): string {
  const dist = scratch("font");
  mkdirSync(path.join(dist, "assets"));
  for (const name of names) {
    writeFileSync(path.join(dist, "assets", name), text);
  }
  return dist;
}

// fontOf is the record of a font that has these bytes.
function fontOf(text: string, limit: number): Font {
  return { sha256: createHash("sha256").update(text).digest("hex"), limit };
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

type Budgets = { readonly script: number; readonly later: number; readonly style: number; readonly total: number };

// limitOf is the limit of one built file. A script index.html names is part of the first load; any other script is loaded later.
function limitOf(file: string, page: string, budgets: Budgets): number | null {
  if (file.endsWith(".js")) {
    return page.includes(path.basename(file)) ? budgets.script : budgets.later;
  }
  return file.endsWith(".css") ? budgets.style : null;
}

// budgetFindings judges what the build wrote against the budgets (WD-70): each script, each style sheet and the whole, gzipped.
function budgetFindings(dist: string, budgets: Budgets): string[] {
  const out: string[] = [];
  let total = 0;
  const page = readFileSync(path.join(dist, "index.html"), "utf8");
  for (const f of files(dist)) {
    const zipped = gzipSync(readFileSync(f)).length;
    total += zipped;
    const limit = limitOf(f, page, budgets);
    if (limit !== null && zipped > limit) {
      out.push(`${path.relative(dist, f)} is ${zipped} bytes gzipped, over its budget of ${limit} (WD-70)`);
    }
  }
  return total > budgets.total
    ? [...out, `the build is ${total} bytes gzipped, over its budget of ${budgets.total} (WD-70)`]
    : out;
}

// builtOf writes what a build writes, a page with its first script and one loaded later, each of random text of about the size
// asked in bytes, which gzip cannot shrink below three quarters.
function builtOf(name: string, first: number, later: number): string {
  const dist = scratch(name);
  mkdirSync(path.join(dist, "assets"), { recursive: true });
  writeFileSync(path.join(dist, "index.html"), '<script type="module" src="/assets/index.js"></script>');
  writeFileSync(path.join(dist, "assets", "index.js"), randomBytes(first).toString("base64"));
  writeFileSync(path.join(dist, "assets", "Part.js"), randomBytes(later).toString("base64"));
  return dist;
}

function report(dist: string): void {
  console.log("web-build: what ships:");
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

// sampleFlagFindings refuses a build made with the sample-data flag on: such a build holds invented data and a fake session, and is for
// a development instance only.
function sampleFlagFindings(env: Readonly<Record<string, string | undefined>>): string[] {
  return env.VITE_SAMPLE_DATA === undefined || env.VITE_SAMPLE_DATA === ""
    ? []
    : ["VITE_SAMPLE_DATA is set: a build for production is made without it"];
}

// imageFindings judges the Containerfile of the server: its web stage declares the sample-data flag and refuses to build when it is set, so
// that no image of the server holds invented data and a fake session.
function imageFindings(text: string): string[] {
  const guarded =
    /^ARG VITE_SAMPLE_DATA=""$/m.test(text) && /^RUN test -z "\$VITE_SAMPLE_DATA" \|\| .*exit 1/m.test(text);
  const built = text.indexOf("vite.js build");
  const guard = text.indexOf('RUN test -z "$VITE_SAMPLE_DATA"');
  return guarded && guard >= 0 && guard < built
    ? []
    : [
        "the Containerfile of the server does not refuse a build with VITE_SAMPLE_DATA set, before it builds the application",
      ];
}

const imageFile = path.join(webRoot, "..", "deploy", "images", "server", "Containerfile");

const budgets = JSON.parse(readFileSync(path.join(webRoot, "gates", "budgets.json"), "utf8")) as Budgets;

async function judged(built: Built, root: string): Promise<string[]> {
  return [
    ...(root === webRoot ? budgetFindings(built.dist, budgets) : []),
    ...sampleFlagFindings(process.env),
    ...(root === webRoot ? imageFindings(readFileSync(imageFile, "utf8")) : []),
    ...foreign(built.modules, root, shipped()),
    ...shippedText(built.dist, forbidden),
    ...(root === webRoot ? fontFindings(built.dist, font) : []),
  ];
}

async function fixtureBuild(name: string): Promise<string[]> {
  const root = fixture(name);
  return judged(await bundle(path.join(root, "dist"), root), root);
}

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
      want: /the package lz-string/,
    },
    {
      name: "a bundle over its budget",
      findings: async () => {
        const root = fixture("build/clean");
        return budgetFindings((await bundle(path.join(root, "dist"), root)).dist, {
          script: 1,
          later: 1,
          style: 1,
          total: 1,
        });
      },
      want: /over its budget/,
    },
    {
      name: "a script loaded later over its budget",
      findings: () => Promise.resolve(budgetFindings(builtOf("big-later", 30_000, 30_000), budgets)),
      want: /^assets\/Part\.js is \d+ bytes gzipped, over its budget of 20000/,
    },
    {
      name: "a first script as large, and a small one loaded later",
      findings: () => Promise.resolve(budgetFindings(builtOf("big-first", 30_000, 1000), budgets)),
      want: null,
    },
    {
      name: "sample data in the bundle",
      findings: () => fixtureBuild("build/sample-in-bundle"),
      want: /src\/sample\/data.ts, sample data/,
    },
    {
      name: "a build made with the sample flag on",
      findings: () => Promise.resolve(sampleFlagFindings({ VITE_SAMPLE_DATA: "1" })),
      want: /VITE_SAMPLE_DATA is set/,
    },
    {
      name: "an image that would build with sample data",
      findings: () => Promise.resolve(imageFindings("FROM x AS web\nRUN node node_modules/vite/bin/vite.js build\n")),
      want: /does not refuse a build with VITE_SAMPLE_DATA set/,
    },
    {
      name: "an image that refuses sample data",
      findings: () =>
        Promise.resolve(
          imageFindings(
            'FROM x AS web\nARG VITE_SAMPLE_DATA=""\nRUN test -z "$VITE_SAMPLE_DATA" || { echo no; exit 1; }\nRUN node node_modules/vite/bin/vite.js build\n',
          ),
        ),
      want: null,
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
    {
      name: "a font of another name",
      findings: () => shippedText(fontBuild(["other-extrabold-a1.woff2"], "font"), new Set()),
      want: /other-extrabold-a1\.woff2: not a file the build is expected to write/,
    },
    {
      name: "a changed font under the right name",
      findings: () => fontFindings(fontBuild(["cantarell-extrabold-a1.woff2"], "changed"), fontOf("font", 100)),
      want: /its SHA-256 differs/,
    },
    {
      name: "a second font",
      findings: () =>
        fontFindings(
          fontBuild(["cantarell-extrabold-a1.woff2", "cantarell-extrabold-b2.woff2"], "font"),
          fontOf("font", 100),
        ),
      want: /2 font files: exactly one is wanted/,
    },
    {
      name: "a build that lost its font",
      findings: () => fontFindings(fontBuild([], ""), fontOf("font", 100)),
      want: /0 font files: exactly one is wanted/,
    },
    {
      name: "a font over its limit",
      findings: () => fontFindings(fontBuild(["cantarell-extrabold-a1.woff2"], "font"), fontOf("font", 3)),
      want: /over the font's limit of 3/,
    },
    {
      name: "the reviewed font",
      findings: () => {
        const dist = fontBuild(["cantarell-extrabold-a1.woff2"], "font");
        return [...shippedText(dist, new Set()), ...fontFindings(dist, fontOf("font", 4))];
      },
      want: null,
    },
    {
      name: "a policy that allows a font written in the page",
      findings: () => policyFindings({ ...policy().contentSecurityPolicy, "font-src": ["'self'", "data:"] }),
      want: /allows data: in font-src/,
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
