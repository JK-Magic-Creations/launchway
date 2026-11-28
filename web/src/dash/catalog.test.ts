import { describe, expect, it } from "vitest";
import { catalogOf } from "./catalog";
import { registry } from "./registry";

// One source of truth: the web definitions in src/dash/widgets write internal/api/widgets.json, which the server embeds to check
// layouts and to answer the catalog (internal/api/dashboard_catalog.go). This test is the generator and the guard: with
// UPDATE_CATALOG=1 (npm run widgets:catalog) it rewrites the file; without, it fails when the file is not what the definitions
// say, so a widget that exists on one side only can never be silently hidden.

interface NodeFs { readFileSync(path: string, encoding: "utf8"): string; writeFileSync(path: string, data: string): void }
const fs = (globalThis as unknown as { process: { getBuiltinModule(name: string): NodeFs; env: Record<string, string | undefined> } }).process;
const FILE = "../internal/api/widgets.json";

describe("the catalog the server embeds", () => {
  it("is what the definitions in src/dash/widgets say", () => {
    const want = catalogOf(registry.values());
    if (fs.env.UPDATE_CATALOG) fs.getBuiltinModule("node:fs").writeFileSync(FILE, want);
    expect(fs.getBuiltinModule("node:fs").readFileSync(FILE, "utf8"), "internal/api/widgets.json is out of date: run npm run widgets:catalog").toBe(want);
  });

  it("lists every widget of the registry once, and nothing else", () => {
    const file = JSON.parse(fs.getBuiltinModule("node:fs").readFileSync(FILE, "utf8")) as { widgets: { id: string }[] };
    expect(file.widgets.map((w) => w.id).sort()).toEqual([...registry.keys()].sort());
  });

  it("says what a layout needs: sizes with the first as the default, levels, and a title and a question for the catalog panel", () => {
    const file = JSON.parse(catalogOf(registry.values())) as { widgets: { id: string; sizes: string[]; levels: string[]; title: string; description: string }[] };
    for (const w of file.widgets) {
      expect(w.sizes.length, w.id).toBeGreaterThan(0);
      expect(w.levels.length, w.id).toBeGreaterThan(0);
      expect(w.title, w.id).not.toBe("");
      expect(w.description, w.id).toMatch(/\?$/);
    }
  });

  it("maps the controls the way the server reads them", () => {
    const by = Object.fromEntries((JSON.parse(catalogOf(registry.values())) as { widgets: { id: string; viewing: string[]; filters?: string[]; views?: string[]; multiple?: boolean; who?: string; hide_when_empty?: boolean }[] }).widgets.map((w) => [w.id, w]));
    expect(by.needs.viewing).toEqual(["mine", "team", "all"]);
    expect(by.needs.filters).toEqual(["project"]); // a Repository is kept under the machine key
    expect(by.needs.views).toEqual(["list", "number"]);
    expect(by.clearances.viewing).toEqual(["mine", "team", "all"]); // it follows the page too
    expect(by.note.viewing).toEqual([]);
    expect(by.note.multiple).toBe(true);
    expect(by.setup).toMatchObject({ who: "administrator", hide_when_empty: true });
    expect(by.queue.who).toBe("runners");
  });
});
