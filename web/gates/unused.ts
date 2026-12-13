// web-unused: no file and no export that nothing uses. A file of the application must be reached by imports from an entry: the
// application's own (src/main.tsx), the build configuration, a module's web package, or a gate the Makefile runs. An export must
// be imported by another file that is not a test. Code that only tests reach is dead code, and fails like any other.
import { readFileSync } from "node:fs";
import path from "node:path";
import ts from "typescript";
import { generate } from "./contract.ts";
import { fixture, gate, repoRoot, webRoot } from "./lib.ts";

function isTest(file: string): boolean {
  return /\.test\.tsx?$/.test(file) || path.basename(file).startsWith("testing.");
}

function program(dir: string): ts.Program {
  const config = ts.getParsedCommandLineOfConfigFile(
    path.join(dir, "tsconfig.json"),
    {},
    {
      ...ts.sys,
      onUnRecoverableConfigFileDiagnostic: (d) => {
        throw new Error(ts.flattenDiagnosticMessageText(d.messageText, "\n"));
      },
    },
  );
  if (config === undefined) {
    throw new Error(`web-unused: cannot read ${dir}/tsconfig.json`);
  }
  return ts.createProgram(config.fileNames, config.options);
}

type Uses = { readonly edges: Map<string, Set<string>>; readonly names: Map<string, Set<string>> };

function add(map: Map<string, Set<string>>, key: string, value: string): void {
  const set = map.get(key) ?? new Set<string>();
  set.add(value);
  map.set(key, set);
}

function target(checker: ts.TypeChecker, specifier: ts.Expression): string | undefined {
  const decl = checker.getSymbolAtLocation(specifier)?.declarations?.[0];
  return decl !== undefined && ts.isSourceFile(decl) ? path.resolve(decl.fileName) : undefined;
}

function importedNames(clause: ts.ImportClause | undefined): string[] {
  if (clause === undefined) {
    return [];
  }
  const names = clause.name === undefined ? [] : ["default"];
  const bindings = clause.namedBindings;
  if (bindings !== undefined && ts.isNamespaceImport(bindings)) {
    return [...names, "*"];
  }
  return [...names, ...(bindings?.elements.map((e) => (e.propertyName ?? e.name).text) ?? [])];
}

// imported finds what one node imports: the module it names and the names it takes ("*" for all of them).
function imported(node: ts.Node): { spec: ts.Expression; names: string[] } | undefined {
  if (ts.isImportDeclaration(node)) {
    return { spec: node.moduleSpecifier, names: importedNames(node.importClause) };
  }
  if (ts.isExportDeclaration(node) && node.moduleSpecifier !== undefined) {
    return { spec: node.moduleSpecifier, names: ["*"] };
  }
  const dynamic = ts.isCallExpression(node) && node.expression.kind === ts.SyntaxKind.ImportKeyword;
  return dynamic && node.arguments[0] !== undefined ? { spec: node.arguments[0], names: ["*"] } : undefined;
}

// uses reads every import of the files that are not tests: which file each imports, and which names.
function uses(p: ts.Program, files: readonly ts.SourceFile[]): Uses {
  const checker = p.getTypeChecker();
  const u: Uses = { edges: new Map(), names: new Map() };
  for (const sf of files) {
    const from = path.resolve(sf.fileName);
    const visit = (node: ts.Node): void => {
      const found = imported(node);
      const to = found === undefined ? undefined : target(checker, found.spec);
      if (found !== undefined && to !== undefined) {
        add(u.edges, from, to);
        for (const n of found.names) {
          add(u.names, to, n);
        }
      }
      ts.forEachChild(node, visit);
    };
    visit(sf);
  }
  return u;
}

// reach follows the imports from the entries and returns every file they reach.
function reach(entries: ReadonlySet<string>, edges: ReadonlyMap<string, ReadonlySet<string>>): Set<string> {
  const reached = new Set<string>();
  const queue = [...entries];
  while (queue.length > 0) {
    const f = queue.pop() ?? "";
    if (!reached.has(f)) {
      reached.add(f);
      queue.push(...(edges.get(f) ?? []));
    }
  }
  return reached;
}

// unusedExports lists the exports of one file that no other file that is not a test imports.
function unusedExports(checker: ts.TypeChecker, sf: ts.SourceFile, names: ReadonlySet<string>): string[] {
  const symbol = checker.getSymbolAtLocation(sf);
  if (symbol === undefined || names.has("*")) {
    return [];
  }
  return checker
    .getExportsOfModule(symbol)
    .filter((e) => !names.has(e.name))
    .map((e) => `the export ${e.name} is used by nothing but its own file or tests`);
}

/** unusedIn judges the project in dir, whose entries are the given files. */
function unusedIn(dir: string, entries: readonly string[]): string[] {
  const p = program(dir);
  const checker = p.getTypeChecker();
  const own = p.getSourceFiles().filter((sf) => !sf.fileName.includes("/node_modules/") && !sf.isDeclarationFile);
  const product = own.filter((sf) => !isTest(sf.fileName));
  const u = uses(p, product);
  const entrySet = new Set(entries.map((e) => path.resolve(dir, e)));
  const reached = reach(entrySet, u.edges);
  const out: string[] = [];
  for (const sf of product) {
    const file = path.resolve(sf.fileName);
    const rel = path.relative(dir, file);
    if (!reached.has(file)) {
      out.push(`${rel}: no entry reaches this file (only tests do, or nothing)`);
    } else if (!entrySet.has(file)) {
      out.push(...unusedExports(checker, sf, u.names.get(file) ?? new Set()).map((f) => `${rel}: ${f}`));
    }
  }
  return out;
}

// The entries of the web application: its page, its build configuration, the module web packages, and each gate the Makefile runs.
function entries(): string[] {
  const makefile = readFileSync(path.join(repoRoot, "Makefile"), "utf8");
  const gates = [...makefile.matchAll(/scripts\/web\/gate\.sh ([a-z0-9-]+)/g)].map((m) => `gates/${m[1]}.ts`);
  if (gates.length === 0) {
    throw new Error("web-unused: the Makefile runs no web gate");
  }
  const modules = program(webRoot)
    .getRootFileNames()
    .filter((f) => /\/modules\/[^/]+\/web\/index\.ts$/.test(f));
  return ["src/main.tsx", "vite.config.ts", ...modules, ...gates];
}

generate();
await gate(
  "web-unused",
  [
    {
      name: "an export nothing imports",
      findings: () => unusedIn(fixture("unused/dead"), ["src/main.ts"]),
      want: /the export spare is used by nothing/,
    },
    {
      name: "a file nothing imports",
      findings: () => unusedIn(fixture("unused/dead"), ["src/main.ts"]),
      want: /src\/orphan\.ts: no entry reaches/,
    },
    {
      name: "a file only its test imports",
      findings: () => unusedIn(fixture("unused/dead"), ["src/main.ts"]),
      want: /src\/tested\.ts: no entry reaches/,
    },
    { name: "code that is all used", findings: () => unusedIn(fixture("unused/clean"), ["src/main.ts"]), want: null },
  ],
  () => unusedIn(webRoot, entries()),
);
