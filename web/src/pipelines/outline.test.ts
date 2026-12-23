import { describe, expect, it } from "vitest";
import {
  addStep,
  moveBefore,
  moveBy,
  moveTogether,
  outlineOf,
  removeStep,
  renameStep,
  setField,
  setStation,
} from "./outline.ts";
import { lineDiff, review } from "./review.ts";

const file = `# the build
on:
  push: {}
steps:
  # first
  - name: build
    image: registry.example.com/go:1 # pinned
    run: make build

  # these two
  - parallel:
      - name: lint
        run: make lint
      - name: test
        run: |
          make test
          make cover
        needs: [build]
        when: { if: "flight.branch == 'main'" }
  - name: package
    run: make package
    needs:
      - lint
      - test
    timeout: 5m
`;

const mapped = `steps:
  build:
    run: make build
  test:
    run: make test
    needs: build
`;

/** The same file with no step waiting by name, so that any order reads. */
const free = file.replace("        needs: [build]\n", "").replace("    needs:\n      - lint\n      - test\n", "");

const names = (text: string | null) => outlineOf(text ?? "")?.steps.map((s) => s.name);

describe("the steps of a file as lines", () => {
  it("reads each step, its keys and its lines", () => {
    const o = outlineOf(file);
    expect(o?.list).toBe(true);
    const [build, lint, test, pack] = o?.steps ?? [];
    expect(build).toMatchObject({ name: "build", image: "registry.example.com/go:1", run: "make build", needs: null });
    expect(build?.span).toEqual({ start: 6, end: 8 });
    expect(lint).toMatchObject({ name: "lint", together: true });
    expect(test).toMatchObject({ run: "make test\nmake cover", when: "flight.branch == 'main'", needs: ["build"] });
    expect(pack).toMatchObject({ needs: ["lint", "test"], timeout: "5m", together: false });
    expect(file.split("\n")[(pack?.span.start ?? 0) - 1]).toBe("  - name: package");
    expect(pack?.fixed.size).toBe(0);
  });

  it("reads the mapping form, and shows but does not change forms it cannot write", () => {
    expect(names(mapped)).toEqual(["build", "test"]);
    expect(outlineOf(mapped)?.list).toBe(false);
    expect(outlineOf(mapped)?.steps[1]?.needs).toEqual(["build"]);
    const odd = `steps:
  - name: a
    run: >
      make
      all
    description: one
      two
    when:
      if: "true"
    needs: []
  - {name: b, run: make}
  - name: c
    needs: {a: b}
    when: [1]
`;
    const [a, b, c] = outlineOf(odd)?.steps ?? [];
    expect(a?.run).toBe("make all");
    expect([...(a?.fixed ?? [])].sort()).toEqual(["description", "run"]);
    expect(a?.when).toBe("true");
    expect(b).toMatchObject({ name: "b", oneLine: true });
    expect([...(c?.fixed ?? [])].sort()).toEqual(["needs", "when"]);
    expect(setField(odd, "b", "run", "x")).toBeNull();
    expect(renameStep(odd, "b", "d")).toBeNull();
  });

  it("gives nothing for a file whose steps are not written one under another", () => {
    for (const text of ["", "on: {}", "steps: []", "steps:\n", "steps:\nbuild: x", "steps:\n  - parallel:\n"]) {
      expect(outlineOf(text)).toBeNull();
      expect(removeStep(text, "a")).toBeNull();
      expect(addStep(text, { name: "a", image: "", run: "x", needs: [] }, null)).toBeNull();
      expect(setField(text, "a", "run", "x")).toBeNull();
      expect(renameStep(text, "a", "b")).toBeNull();
      expect(moveBy(text, "a", 1)).toBeNull();
      expect(moveBefore(text, "a", null)).toBeNull();
      expect(moveTogether(text, "a", "b")).toBeNull();
    }
  });
});

describe("a change to a step keeps everything else as written", () => {
  it("rewrites a value in place, with its comment", () => {
    const next = setField(file, "build", "image", "registry.example.com/go:2");
    expect(next).toBe(file.replace("go:1 #", "go:2 #"));
  });

  it("writes text that YAML would read otherwise in quotes, and several lines as a block", () => {
    expect(setField(file, "build", "run", "echo a: b")).toContain('run: "echo a: b"');
    expect(setField(file, "build", "run", "true")).toContain('run: "true"');
    expect(setField(file, "build", "run", "a\n\nb")).toContain("    run: |-\n      a\n\n      b\n");
    expect(setField(file, "build", "run", "a\n")).toContain("    run: |\n      a\n");
    expect(setField(file, "build", "run", " a\nb")).toContain('run: " a\\nb"');
    expect(setField(file, "test", "run", "make")).toContain("        run: make\n        needs: [build]");
  });

  it("adds a key after the last one, and takes one out, even the one beside the dash", () => {
    expect(setField(file, "build", "description", "Builds it")).toContain(
      "    run: make build\n    description: Builds it\n",
    );
    expect(setField(file, "lint", "when", "flight.branch == 'main'")).toContain(
      `        run: make lint\n        when: { if: "flight.branch == 'main'" }\n`,
    );
    expect(setField(file, "package", "timeout", "")).not.toContain("timeout");
    expect(setField(file, "package", "needs", ["test"])).toContain("    needs: [test]\n    timeout: 5m");
    const first = "steps:\n  - image: a.example/i:1\n    name: x\n    run: y\n";
    expect(setField(first, "x", "image", "")).toBe("steps:\n  - name: x\n    run: y\n");
  });

  it("renames a step, and what waits for it", () => {
    const next = renameStep(file, "test", "unit");
    expect(next).toContain("      - name: unit");
    expect(next).toContain("needs: [lint, unit]");
    expect(renameStep(file, "test", "lint")).toBeNull();
    expect(renameStep(file, "test", "Not Allowed")).toBeNull();
    expect(renameStep(file, "nope", "x")).toBeNull();
    expect(renameStep(mapped, "build", "compile")).toBe(
      mapped.replace("  build:", "  compile:").replace("needs: build", "needs: [compile]"),
    );
  });

  it("removes a step with its comments and from what others wait for; a block of one is that step", () => {
    const next = removeStep(file, "lint") as string;
    expect(names(next)).toEqual(["build", "test", "package"]);
    expect(next).not.toContain("parallel");
    expect(next).toContain("  # these two\n  - name: test\n");
    expect(next).toContain("needs: [test]");
    expect(removeStep(file, "build")).not.toContain("# first");
    expect(removeStep(mapped, "build")).toBe("steps:\n  test:\n    run: make test\n");
    expect(removeStep(file, "nope")).toBeNull();
  });

  it("adds a step before another or at the end", () => {
    const step = { name: "new-step", image: "a.example/i:1", run: "make", needs: [] };
    expect(addStep(file, step, null)).toBe(`${file}  - name: new-step\n    image: a.example/i:1\n    run: make\n`);
    expect(names(addStep(file, step, "lint"))).toEqual(["build", "new-step", "lint", "test", "package"]);
    expect(addStep(mapped, { ...step, image: "", container: "go" }, null)).toContain("    container: go\n    run: ");
    expect(addStep(mapped, { ...step, image: "", needs: ["test"] }, null)).toBe(
      `${mapped}  new-step:\n    run: make\n    needs: [test]\n`,
    );
  });

  it("moves a step with its comments, into and out of parallel blocks", () => {
    expect(names(moveBefore(free, "package", "build"))).toEqual(["package", "build", "lint", "test"]);
    expect(moveBefore(free, "build", null)).toContain("    timeout: 5m\n  # first\n  - name: build");
    expect(moveBefore(free, "build", "build")).toBeNull();
    const together = moveTogether(free, "package", "build") as string;
    expect(together).toContain("  # first\n  - parallel:\n      - name: build\n");
    expect(together).toContain("      - name: package\n        run: make package");
    const joined = moveTogether(free, "package", "lint") as string;
    expect(outlineOf(joined)?.steps.filter((s) => s.together)).toHaveLength(3);
    expect(moveTogether(free, "lint", "test")).toBeNull();
    expect(moveTogether(free, "lint", "lint")).toBeNull();
    expect(moveTogether(free, "lint", "nope")).toBeNull();
    expect(moveTogether(mapped, "build", "test")).toBeNull();
    expect(moveBefore(mapped, "build", null)).toBeNull();
  });

  it("moves a step one place, out of a block at its edge, and stops at the ends", () => {
    expect(names(moveBy(free, "lint", 1))).toEqual(["build", "test", "lint", "package"]);
    const above = moveBy(free, "lint", -1) as string;
    expect(names(above)).toEqual(["build", "lint", "test", "package"]);
    expect(outlineOf(above)?.steps.filter((s) => s.together)).toHaveLength(0);
    expect(names(moveBy(free, "test", 1))).toEqual(["build", "lint", "test", "package"]);
    expect(names(moveBy(free, "package", -1))).toEqual(["build", "package", "lint", "test"]);
    expect(moveBy(free, "build", -1)).toBeNull();
    expect(moveBy(mapped, "build", 1)).toBeNull();
  });

  it("does not leave a step waiting for one below it", () => {
    expect(moveBefore(file, "package", "build")).toBeNull();
    expect(moveBefore(file, "build", null)).toBeNull();
  });

  it("keeps the line endings the file has", () => {
    const crlf = file.replaceAll("\n", "\r\n");
    expect(setField(crlf, "build", "run", "make all")).toBe(crlf.replace("run: make build", "run: make all"));
  });
});

describe("the change in words and in lines", () => {
  it("says what changed and what to look at first", () => {
    let next = setField(file, "test", "when", "") as string;
    next = removeStep(next, "lint") as string;
    next = setField(next, "build", "run", "make all\nmake more") as string;
    next = addStep(next, { name: "extra", image: "", run: "x", needs: [] }, "build") as string;
    const r = review(outlineOf(file), outlineOf(next));
    expect(r.changes).toEqual(
      expect.arrayContaining([
        "extra added",
        "lint removed",
        "build: what it runs make build → new text",
        "test now runs on its own",
        "package: waits for lint, test → test",
      ]),
    );
    expect(r.flags).toEqual(["test no longer has a condition: it runs every time", "a step was removed: lint"]);
    expect(review(outlineOf(free), outlineOf(moveBefore(free, "package", "build") as string)).changes).toContain(
      "steps reordered",
    );
    expect(review(null, null)).toEqual({ changes: [], flags: [] });
  });

  it("compares two texts line by line", () => {
    expect(lineDiff("a\nb", "a\nc").map((l) => l.kind)).toEqual(["same", "add", "del"]);
  });
});

describe("the station of a step", () => {
  const source = `steps:
  - name: build
    station:
      pool: cloud
      labels: [gpu]
    run: make
  - name: test
    station: { labels: [linux, x64] } # here
    run: make test
  - name: ship
    station:
      pool: cloud # keep
    run: make ship
`;

  it("reads both forms and shows one with a comment inside without changing it", () => {
    const [build, check, ship] = outlineOf(source)?.steps ?? [];
    expect(build?.station).toEqual({ pool: "cloud", labels: ["gpu"] });
    expect(check?.station).toEqual({ pool: "", labels: ["linux", "x64"] });
    expect(ship?.fixed.has("station")).toBe(true);
  });

  it("writes it on one line, keeps the comment of that line, and takes it out when it asks for nothing", () => {
    const changed = setStation(source, "test", { pool: "cloud", labels: ["x64"] });
    expect(changed).toContain("    station: { pool: cloud, labels: [x64] } # here\n");
    expect(setStation(source, "build", { pool: "", labels: [] })).not.toContain("labels: [gpu]");
  });
});
