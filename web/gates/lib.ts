// What the web gates share: where things are, how a tool is run, and the rule every gate follows: before it judges the
// application it proves that it bites, by judging its fixtures under web/gates/fixtures. A fixture that should be refused and
// is not, or a clean one that is refused, fails the gate before the real check runs.
import { spawnSync } from "node:child_process";
import { cpSync, existsSync, mkdtempSync, readdirSync, renameSync, rmSync, symlinkSync } from "node:fs";
import { tmpdir } from "node:os";
import path from "node:path";

export const webRoot = path.resolve(import.meta.dirname, "..");
export const repoRoot = path.resolve(webRoot, "..");
export const contractPath = path.join(repoRoot, "api", "openapi.yaml");
export const rulesPath = path.join(repoRoot, "quality", "rules.json");
const fixtureRoot = path.join(webRoot, "gates", "fixtures");

type Result = { status: number; out: string };

// run starts a program and waits for it; its output is returned, not printed.
export function run(cmd: string, args: readonly string[], cwd = webRoot, env: NodeJS.ProcessEnv = {}): Result {
  const r = spawnSync(cmd, args, {
    cwd,
    encoding: "utf8",
    env: { ...process.env, ...env, NO_COLOR: "1", FORCE_COLOR: "0" },
    maxBuffer: 64 * 1024 * 1024,
  });
  if (r.error !== undefined) {
    return { status: 127, out: String(r.error) };
  }
  return { status: r.status ?? 1, out: `${r.stdout}${r.stderr}` };
}

// tool runs a program of the installed packages.
export function tool(relative: string, args: readonly string[], cwd = webRoot, env: NodeJS.ProcessEnv = {}): Result {
  return run(process.execPath, [path.join(webRoot, "node_modules", relative), ...args], cwd, env);
}

// biome runs the linter and formatter with the configuration of cwd named explicitly, so that no setting of the environment
// points it at another.
export function biome(args: readonly string[], cwd = webRoot): Result {
  return tool("@biomejs/biome/bin/biome", args, cwd, { BIOME_CONFIG_PATH: path.join(cwd, "biome.json") });
}

const scratchDirs: string[] = [];
process.on("exit", () => {
  for (const dir of scratchDirs) {
    rmSync(dir, { recursive: true, force: true });
  }
});

// scratch makes an empty directory that is removed when the gate ends.
export function scratch(name: string): string {
  const dir = mkdtempSync(path.join(tmpdir(), `web-gate-${name}-`));
  scratchDirs.push(dir);
  return dir;
}

// fixture copies web/gates/fixtures/NAME into a scratch directory, with the application's own lint and type configuration, so that
// a fixture is judged by the same rules as the application. A fixture file is stored with the suffix .fixture, so that no tool of
// the application reads it as a source; the suffix is dropped in the copy. The copy can reach the installed packages.
export function fixture(name: string): string {
  const dir = scratch(name.replaceAll("/", "-"));
  for (const config of ["biome.json", "tsconfig.json"]) {
    cpSync(path.join(webRoot, config), path.join(dir, config));
  }
  cpSync(path.join(fixtureRoot, name), dir, { recursive: true });
  dropSuffix(dir);
  if (!existsSync(path.join(dir, "node_modules"))) {
    symlinkSync(path.join(webRoot, "node_modules"), path.join(dir, "node_modules"));
  }
  return dir;
}

function dropSuffix(dir: string): void {
  for (const entry of readdirSync(dir, { withFileTypes: true })) {
    const p = path.join(dir, entry.name);
    if (entry.isDirectory()) {
      dropSuffix(p);
    } else if (entry.name.endsWith(".fixture")) {
      renameSync(p, p.slice(0, -".fixture".length));
    }
  }
}

// A bite is one fixture case: the findings of the check on it, and what they must contain (null: nothing).
type Bite = {
  readonly name: string;
  readonly findings: () => readonly string[] | Promise<readonly string[]>;
  readonly want: RegExp | null;
};

// gate proves the bites, then runs the check of the application and exits with its verdict.
export async function gate(
  name: string,
  bites: readonly Bite[],
  check: () => readonly string[] | Promise<readonly string[]>,
): Promise<void> {
  const broken: string[] = [];
  for (const b of bites) {
    const found = await b.findings();
    if (b.want === null && found.length > 0) {
      broken.push(`the clean fixture "${b.name}" was refused:\n    ${found.join("\n    ")}`);
    }
    if (b.want !== null && !found.some((f) => b.want?.test(f))) {
      broken.push(
        `the fixture "${b.name}" was not refused (want ${b.want}); found:\n    ${found.join("\n    ") || "nothing"}`,
      );
    }
  }
  if (broken.length > 0) {
    console.error(`${name}: the gate does not bite:\n  ${broken.join("\n  ")}`);
    process.exit(1);
  }
  console.log(`${name}: ${bites.length} fixtures refused or passed as they should`);
  const findings = await check();
  if (findings.length > 0) {
    console.error(`${name}: ${findings.length} finding(s):\n  ${findings.join("\n  ")}`);
    process.exit(1);
  }
  console.log(`${name}: passed`);
}

// failed turns a tool's result into findings: none when it exited 0, else its output.
export function failed(r: Result, what: string): string[] {
  return r.status === 0 ? [] : [`${what} failed (exit ${r.status}):\n${r.out.trim()}`];
}
