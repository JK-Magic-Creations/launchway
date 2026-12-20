// web-design: the design rules that a program can check (docs/architecture/web/design.md).
//  - WD-30: no color outside tokens.css (hexadecimal, rgb, hsl), and no !important.
//  - WD-20, WD-21: no raw length for spacing, radius or shadow outside tokens.css (zero, 1px and percentages are allowed).
//  - WD-2: a block of the grid takes 3, 4, 6, 8, 9 or 12 columns, never another number.
//  - WD-1, WD-14: no layout in a page: a style sheet of a page (not the kit, the frame or a surface) places nothing in a grid and sets
//    no width, no float and no section-sized margin, and a page file uses no layout class of its own. Pages are composed from
//    Page, Grid, Split, Stack, Row and Focal of web/src/kit/layout.tsx.
//  - WD-50, WD-52: no name of another vendor's product, and U.S. spelling (web/gates/words.json).
import { readdirSync, readFileSync, writeFileSync } from "node:fs";
import path from "node:path";
import { fixture, gate, webRoot } from "./lib.ts";
import words from "./words.json" with { type: "json" };

const columns = new Set([3, 4, 6, 8, 9, 12]);
const spacing = /^\s*(padding|margin|gap|row-gap|column-gap|border-radius|box-shadow)[a-z-]*\s*:\s*([^;]+);/;

function sources(dir: string, ext: RegExp): string[] {
  return readdirSync(dir, { withFileTypes: true }).flatMap((e) => {
    const p = path.join(dir, e.name);
    return e.isDirectory() ? sources(p, ext) : ext.test(e.name) ? [p] : [];
  });
}

// rawLength finds a length in a value that is not a token: what is left after the tokens (var(...)) and the lengths that are allowed.
function rawLength(value: string): string | null {
  const rest = value.replace(/var\([^)]*\)/g, "").replace(/\b0(px|rem|em)?\b/g, "");
  return /(\d+(\.\d+)?)(px|rem|em)\b/.exec(rest.replace(/\b1px\b/g, ""))?.[0] ?? null;
}

function styleFindings(file: string, text: string): string[] {
  const out: string[] = [];
  const isTokens = path.basename(file) === "tokens.css";
  for (const [i, line] of text.split("\n").entries()) {
    const where = `${file}:${i + 1}`;
    if (!isTokens && /#[0-9a-fA-F]{3,8}\b|\b(rgba?|hsla?)\(/.test(line)) {
      out.push(`${where}: a color that is not a token (WD-30)`);
    }
    if (/!important/.test(line)) {
      out.push(`${where}: !important (WD-30)`);
    }
    const decl = spacing.exec(line);
    const raw = decl === null || isTokens ? null : rawLength(decl[2] ?? "");
    if (raw !== null) {
      out.push(`${where}: the raw length ${raw} for ${decl?.[1]}: use a token (WD-21)`);
    }
  }
  return out;
}

// A style sheet is a page's own when it is in the source of a page and is not the kit's, the frame's, a surface's (a drawing that
// places its own parts, named *.surface.css) or the tokens.
// The surfaces that place their own parts, each with its reason. Another file named *.surface.css is refused.
const surfaces: Readonly<Record<string, string>> = {
  "src/pipelines/editor.surface.css": "the runway of the pipeline editor, its step panel and file view are drawings",
  "src/projects/relations.surface.css": "the relationship map of a project is a drawing",
};

const inSurfaces = (file: string) => file.split(path.sep).join("/") in surfaces;

function surfaceFindings(file: string): string[] {
  return file.endsWith(".surface.css") && !inSurfaces(file)
    ? [`${file}: a surface that is not on the list of surfaces, with a reason, in web/gates/design.ts (WD-1)`]
    : [];
}

function isPageStyle(file: string): boolean {
  const parts = file.split(path.sep);
  return (
    parts[0] === "src" &&
    !["kit", "app"].includes(parts[1] ?? "") &&
    !inSurfaces(file) &&
    path.basename(file) !== "tokens.css"
  );
}

const layoutProperty =
  /^\s*(display\s*:\s*(inline-)?grid\b|grid[a-z-]*\s*:|float\s*:|(min-|max-)?width\s*:\s*[^;]*\b(\d+(\.\d+)?(rem|em|vw|ch)|min\()|(margin|margin-top|margin-bottom|margin-block|margin-block-start|margin-block-end)\s*:\s*[^;]*var\(--sp-[56]\)|flex-basis\s*:|flex-grow\s*:|flex\s*:(?!\s*(none\b|0 0 \d+px)))/;

function layoutFindings(file: string, text: string): string[] {
  if (!isPageStyle(file)) {
    return [];
  }
  return text
    .split("\n")
    .flatMap((line, i) =>
      layoutProperty.test(line)
        ? [
            `${file}:${i + 1}: layout in a page style sheet (${line.trim()}): use Grid, Split, Stack or Row of the kit (WD-1, WD-14)`,
          ]
        : [],
    );
}

// A page file names no layout class: it composes the kit's primitives instead.
const layoutClass = /className=(?:"([^"]*)"|\{`([^`]*)`\})/g;
const layoutTokens = /^(grid|split|stack|two|side-cards|cell|c[45]|span-\d+)$/;

function layoutClassFindings(file: string, text: string): string[] {
  const parts = file.split(path.sep);
  if (parts[0] !== "src" || ["kit", "app"].includes(parts[1] ?? "") || /\.test\.tsx?$/.test(file)) {
    return [];
  }
  return text.split("\n").flatMap((line, i) => {
    const where = `${file}:${i + 1}`;
    const classes = [...line.matchAll(layoutClass)].some((m) =>
      (m[1] ?? m[2] ?? "").split(/\s+/).some((t) => layoutTokens.test(t)),
    );
    return [
      ...(classes ? [`${where}: a layout class in a page file: use the kit's primitives (WD-1, WD-14)`] : []),
      ...(/\bstyle=[{"]/.test(line)
        ? [`${where}: an inline style in a page file: use the kit's primitives (WD-30)`]
        : []),
    ];
  });
}

function spanFindings(file: string, text: string): string[] {
  return [...text.matchAll(/\bspan(?:=\{|-)(\d+)\b/g)]
    .filter((m) => !columns.has(Number(m[1])))
    .map((m) => `${file}: a block of ${m[1]} columns: the grid takes 3, 4, 6, 8, 9 or 12 (WD-2)`);
}

// The names are kept encoded: a name written in the repository would itself be one.
const banned = words.banned.map((w) => Buffer.from(w, "base64").toString("utf8"));

const allowedNames = words.allowedVendorNames as Readonly<Record<string, string>>;

function wordFindings(file: string, text: string, allowed: Readonly<Record<string, string>> = allowedNames): string[] {
  const out: string[] = [];
  const lower = text.toLowerCase();
  const reason = allowed[file.split(path.sep).join("/")];
  if (reason !== undefined && reason.trim() === "") {
    out.push(`${file}: an allowance to name a vendor's product with no reason (WD-52)`);
  }
  for (const w of reason === undefined ? banned : []) {
    if (new RegExp(`\\b${w}\\b`).test(lower)) {
      out.push(`${file}: the name "${w}" of another vendor's product (WD-52)`);
    }
  }
  for (const [british, american] of Object.entries(words.spelling)) {
    if (new RegExp(`\\b${british}`).test(lower)) {
      out.push(`${file}: "${british}": spell it "${american}" (WD-50)`);
    }
  }
  return out;
}

function findings(dir: string, allowed: Readonly<Record<string, string>> = allowedNames): string[] {
  const src = path.join(dir, "src");
  const rel = (f: string) => path.relative(dir, f);
  const out: string[] = [];
  for (const f of sources(src, /\.css$/)) {
    out.push(
      ...styleFindings(rel(f), readFileSync(f, "utf8")),
      ...layoutFindings(rel(f), readFileSync(f, "utf8")),
      ...surfaceFindings(rel(f)),
    );
  }
  for (const f of sources(src, /\.tsx?$/)) {
    if (path.basename(f) === "contract.gen.ts") {
      continue; // generated from the contract, whose words are the contract's
    }
    const text = readFileSync(f, "utf8");
    out.push(
      ...spanFindings(rel(f), text),
      ...wordFindings(rel(f), text, allowed),
      ...layoutClassFindings(rel(f), text),
    );
  }
  return out;
}

await gate(
  "web-design",
  [
    { name: "a color that is not a token", findings: () => findings(fixture("design/color")), want: /not a token/ },
    { name: "!important", findings: () => findings(fixture("design/important")), want: /!important/ },
    { name: "a raw length for spacing", findings: () => findings(fixture("design/length")), want: /raw length 13px/ },
    { name: "a block of seven columns", findings: () => findings(fixture("design/span")), want: /7 columns/ },
    {
      name: "another vendor's product",
      findings: () => {
        const dir = fixture("design/clean");
        writeFileSync(path.join(dir, "src", "word.ts"), `export const x = "Compare with ${banned[0] ?? ""}";\n`);
        return findings(dir);
      },
      want: /another vendor's product/,
    },
    {
      name: "a vendor's name on a page that is not allowed it",
      findings: () => {
        const dir = fixture("design/clean");
        writeFileSync(path.join(dir, "src", "connect.ts"), `export const x = "Connect ${banned[0] ?? ""}";\n`);
        return findings(dir, { "src/other.ts": "a connector" });
      },
      want: /another vendor's product/,
    },
    {
      name: "a vendor's name on a connector's own page, allowed with a reason",
      findings: () => {
        const dir = fixture("design/clean");
        writeFileSync(path.join(dir, "src", "connect.ts"), `export const x = "Connect ${banned[0] ?? ""}";\n`);
        return findings(dir, { "src/connect.ts": "the page that connects this product" });
      },
      want: null,
    },
    {
      name: "an allowance to name a vendor with no reason",
      findings: () => {
        const dir = fixture("design/clean");
        writeFileSync(path.join(dir, "src", "connect.ts"), `export const x = "Connect ${banned[0] ?? ""}";\n`);
        return findings(dir, { "src/connect.ts": " " });
      },
      want: /with no reason/,
    },
    {
      name: "a surface that is not on the list",
      findings: () => findings(fixture("design/surface")),
      want: /not on the list of surfaces/,
    },
    {
      name: "an inline style in a page",
      findings: () => findings(fixture("design/inlinestyle")),
      want: /an inline style in a page file/,
    },
    {
      name: "flex sizing as layout",
      findings: () => findings(fixture("design/flexsize")),
      want: /layout in a page style sheet \(flex: 1 1 16rem;\)/,
    },
    { name: "a British spelling", findings: () => findings(fixture("design/spelling")), want: /spell it "color"/ },
    {
      name: "layout in a page style sheet",
      findings: () => findings(fixture("design/layout")),
      want: /layout in a page style sheet \(display: grid;\)/,
    },
    {
      name: "a layout class in a page file",
      findings: () => findings(fixture("design/layoutclass")),
      want: /a layout class in a page file/,
    },
    { name: "a clean source", findings: () => findings(fixture("design/clean")), want: null },
  ],
  () => findings(webRoot),
);
