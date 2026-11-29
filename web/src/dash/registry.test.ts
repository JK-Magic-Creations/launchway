import { describe, expect, it } from "vitest";
import type { AnyWidget } from "./contract";
import { registry, registryOf } from "./registry";

const files = import.meta.glob<{ default: AnyWidget }>("./widgets/*.tsx", { eager: true });

describe("the registry of widgets", () => {
  it("holds every file of widgets/, by an id that is the name of its file", () => {
    expect(Object.keys(files).length).toBeGreaterThan(0);
    for (const [path, mod] of Object.entries(files)) {
      expect(mod.default.id, path).toBe(path.replace(/^\.\/widgets\//, "").replace(/\.tsx$/, ""));
      expect(registry.get(mod.default.id)).toBe(mod.default);
    }
    expect(registry.size).toBe(Object.keys(files).length);
  });
  it("holds exactly the widgets of the directory, whatever they are", () => {
    const ids = Object.keys(files).map((p) => p.replace(/^\.\/widgets\//, "").replace(/\.tsx$/, "")).sort();
    expect([...registry.keys()].sort()).toEqual(ids);
  });
  it("makes every widget say what it is, in a well formed id", () => {
    for (const w of registry.values()) {
      expect(w.id).toMatch(/^[a-z][a-z0-9]{1,15}$/);
      expect(w.title.length).toBeGreaterThan(0);
      expect(w.question.endsWith("?")).toBe(true);
      expect(w.sizes.length).toBeGreaterThan(0);
      expect(w.levels.length).toBeGreaterThan(0);
      expect(typeof w.load).toBe("function");
      expect(w.show.kind === "list" ? typeof w.show.rows : w.show.kind === "number" ? typeof w.show.value : typeof w.show.body).not.toBe("undefined");
      expect(w.empty.length).toBeGreaterThan(0);
    }
  });
  it("does not let two widgets share an id: the later one would hide the first", () => {
    const [a] = [...registry.values()];
    expect(registryOf([a, { ...a }]).size).toBe(1);
  });
  it("makes no widget draw its own CSS or buttons: a widget file has no stylesheet import and no <button", async () => {
    const { readSource } = await import("../test/readSource");
    for (const path of Object.keys(files)) {
      const src = readSource("src/dash/" + path.slice(2));
      expect(src, path).not.toMatch(/\.css["']/);
      expect(src, path).not.toMatch(/<button|<a /);
    }
  });
});
