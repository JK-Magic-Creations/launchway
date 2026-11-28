// Reads a file of the web source as text, for the few tests that check a stylesheet's rules (jsdom lays nothing out, and the
// stylesheet import is empty under the test runner). Paths are relative to web/.
interface NodeFs { readFileSync(path: string, encoding: "utf8"): string }
export function readSource(path: string): string {
  const fs = (globalThis as unknown as { process: { getBuiltinModule(name: string): NodeFs } }).process.getBuiltinModule("node:fs");
  return fs.readFileSync(path, "utf8");
}
