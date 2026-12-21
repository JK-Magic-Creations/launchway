import { describe, expect, it } from "vitest";
import { parseDefinition, refsOf, sentenceOf, stepAt } from "./definition.ts";
import { addStep, moveBy, moveStep, removeStep, setOption } from "./edit.ts";
import { lineDiff, review } from "./review.ts";
import { schemas } from "./schema.ts";

const text = `# build and test: the file wins.
name: build and test
on: [push, pull_request]
steps:
  - name: fetch the code
    kind: run
    command: git fetch
  # lint and test do not depend on each other
  - together:
      - name: lint
        kind: run
        command: make lint
      - name: test # the one that matters
        kind: test
        command: make test
        coverage: 75
  - name: build image
    kind: build
    image: app
  - name: gate
    kind: scan
    fail_on: high
    from: project
  - name: push image
    kind: run
    command: make push
    when: only on main
`;

function names(t: string): string[] {
  const p = parseDefinition(t);
  if (!p.ok) {
    throw new Error(p.errors.join());
  }
  return p.definition.blocks.map((b) => b.steps.map((s) => s.name).join("+"));
}

describe("reading a definition", () => {
  it("reads steps, a together block, conditions and steps from the project", () => {
    const p = parseDefinition(text);
    if (!p.ok) {
      throw new Error("it should parse");
    }
    expect(p.definition.name).toBe("build and test");
    expect(names(text)).toEqual(["fetch the code", "lint+test", "build image", "gate", "push image"]);
    expect(stepAt(p.definition, { block: 1, sub: 1 })?.options.coverage).toBe(75);
    expect(stepAt(p.definition, { block: 3 })?.fromProject).toBe(true);
    expect(stepAt(p.definition, { block: 4 })?.when).toBe("only on main");
    expect(refsOf(p.definition)).toHaveLength(6);
    expect(sentenceOf(p.definition)).toBe(
      "On every push and every pull request: fetch the code, then lint and test, then build image, then gate, then push image.",
    );
  });

  it("says where a step that is not a step, or is not known, is", () => {
    const together = parseDefinition("steps:\n  - together:\n      - name: a\n        kind: dance\n      - nope\n");
    expect(together.ok ? [] : together.errors).toHaveLength(2);
    expect(parseDefinition("steps:\n  - together: []\n")).toMatchObject({ ok: true, definition: { blocks: [] } });
    expect(parseDefinition("steps:\n  - name: x\n    kind: run\n    extra: [1]\n")).toMatchObject({ ok: true });
    const plain = parseDefinition("steps:\n  - kind: run\n");
    expect(plain.ok ? plain.definition.blocks[0]?.steps[0]?.name : "").toBe("run");
    expect(parseDefinition("on: [push]\nsteps: []\n")).toMatchObject({ ok: true, definition: { starts: ["push"] } });
    expect(parseDefinition("steps: 3\n")).toMatchObject({ ok: false });
  });

  it("says why a file cannot be read", () => {
    expect(parseDefinition("steps: [")).toMatchObject({ ok: false });
    expect(parseDefinition("name: x")).toEqual({
      ok: false,
      errors: ["the file has no list of steps"],
      located: [{ line: 0, message: "the file has no list of steps" }],
    });
    expect(parseDefinition("steps:\n  - name: x\n    kind: dance\n")).toEqual({
      ok: false,
      errors: ["step 1 has no known kind (one of run, test, build, scan, deploy, approval, call)"],
      located: [
        { line: 2, message: "step 1 has no known kind (one of run, test, build, scan, deploy, approval, call)" },
      ],
    });
    const broken = parseDefinition("name: x\nsteps: [");
    expect(broken.ok ? 0 : (broken.located[0]?.line ?? 0)).toBeGreaterThan(0);
    expect(parseDefinition("steps:\n  - nope\n")).toMatchObject({ ok: false });
  });
});

describe("where each step is in the file", () => {
  it("gives the lines of every step, so a step and its lines can find each other", () => {
    const p = parseDefinition(text);
    if (!p.ok) {
      throw new Error("it should parse");
    }
    const lines = text.split("\n");
    const start = (needle: string) => lines.findIndex((l) => l.includes(needle)) + 1;
    const span = (block: number, sub?: number) => p.spans.find((x) => x.ref.block === block && x.ref.sub === sub)?.span;
    expect(span(0)?.start).toBe(start("fetch the code"));
    expect(span(1, 0)?.start).toBe(start("name: lint"));
    expect(span(1, 1)?.start).toBe(start("name: test"));
    expect(span(1, 1)?.end).toBe(start("coverage: 75"));
    expect(span(4)?.end).toBe(start("when: only on main"));
    expect(p.spans).toHaveLength(6);
  });
});

describe("editing the file in place", () => {
  it("changes one value and keeps every comment and the layout", () => {
    const next = setOption(text, { block: 1, sub: 1 }, "coverage", 80);
    expect(next).toBe(text.replace("coverage: 75", "coverage: 80"));
    expect(next).toContain("# the one that matters");
    expect(next).toContain("# lint and test do not depend on each other");
    expect(setOption(text, { block: 4 }, "when", undefined)).not.toContain("only on main");
  });

  it("moves a step with its comment, into a together block and out of one", () => {
    const into = moveStep(text, { block: 2 }, { into: 1 });
    expect(names(into)).toEqual(["fetch the code", "lint+test+build image", "gate", "push image"]);
    const out = moveStep(text, { block: 1, sub: 0 }, { before: 3 });
    expect(names(out)).toEqual(["fetch the code", "test", "build image", "lint", "gate", "push image"]);
    expect(out).toContain("# the one that matters");
    const pair = moveStep(text, { block: 0 }, { into: 2 });
    expect(names(pair)).toEqual(["lint+test", "build image+fetch the code", "gate", "push image"]);
    expect(moveStep(text, { block: 9 }, { before: 0 })).toBe(text);
    expect(moveStep("name: x", { block: 0 }, { before: 0 })).toBe("name: x");
  });

  it("moves a step up or down with the keyboard's rule", () => {
    expect(names(moveBy(text, { block: 2 }, -1, 5))).toEqual([
      "fetch the code",
      "build image",
      "lint+test",
      "gate",
      "push image",
    ]);
    expect(names(moveBy(text, { block: 2 }, 1, 5))).toEqual([
      "fetch the code",
      "lint+test",
      "gate",
      "build image",
      "push image",
    ]);
    expect(moveBy(text, { block: 0 }, -1, 5)).toBe(text);
    expect(names(moveBy(text, { block: 1, sub: 0 }, 1, 5))).toEqual([
      "fetch the code",
      "test+lint",
      "build image",
      "gate",
      "push image",
    ]);
    expect(names(moveBy(text, { block: 1, sub: 1 }, 1, 5))).toEqual([
      "fetch the code",
      "lint",
      "test",
      "build image",
      "gate",
      "push image",
    ]);
    expect(names(moveBy(text, { block: 1, sub: 0 }, -1, 5))).toEqual([
      "fetch the code",
      "lint",
      "test",
      "build image",
      "gate",
      "push image",
    ]);
  });

  it("adds and removes steps", () => {
    const s = schemas.scan;
    const added = addStep(text, { name: s.defaultName, kind: "scan", options: s.defaults }, { before: 3 });
    expect(names(added)).toEqual(["fetch the code", "lint+test", "build image", "scan image", "gate", "push image"]);
    expect(added).toContain("fail_on: high");
    expect(names(addStep(text, { name: "x", kind: "run", options: {} }, { into: 2 }))).toContain("build image+x");
    expect(names(removeStep(text, { block: 1, sub: 0 }))).toEqual([
      "fetch the code",
      "test",
      "build image",
      "gate",
      "push image",
    ]);
    expect(addStep("name: x", { name: "x", kind: "run", options: {} }, { before: 0 })).toBe("name: x");
    expect(removeStep("name: x", { block: 0 })).toBe("name: x");
  });
});

describe("reviewing a change", () => {
  function def(t: string) {
    const p = parseDefinition(t);
    if (!p.ok) {
      throw new Error("it should parse");
    }
    return p.definition;
  }

  it("sums up what changed in plain words", () => {
    const after = setOption(
      addStep(text, { name: "scan image", kind: "scan", options: {} }, { before: 3 }),
      { block: 1, sub: 1 },
      "coverage",
      80,
    );
    const r = review(def(text), def(after));
    expect(r.changes).toEqual(["test: coverage at least 75% → 80%", "scan image added"]);
    expect(r.flags).toEqual([]);
    expect(review(def(text), def(moveBy(text, { block: 2 }, -1, 5))).changes).toEqual(["steps reordered"]);
    expect(review(def(text), def(setOption(text, { block: 4 }, "when", "always"))).changes).toEqual([
      "push image: only when only on main → always",
    ]);
  });

  it("flags a new secret, production without approval, a gate removed and lowered coverage", () => {
    const secret = setOption(text, { block: 4 }, "secret_token", "REGISTRY");
    expect(review(def(text), def(secret)).flags.map((f) => f.id)).toEqual(["secret:push image"]);
    const deploy = addStep(
      text,
      { name: "deploy", kind: "deploy", options: { environment: "production", secret_key: "K" } },
      { before: 5 },
    );
    expect(review(def(text), def(deploy)).flags.map((f) => f.id)).toEqual(["secret:deploy", "production"]);
    const approved = addStep(
      addStep(text, { name: "approval", kind: "approval", options: {} }, { before: 5 }),
      { name: "deploy", kind: "deploy", options: { environment: "production" } },
      { before: 6 },
    );
    expect(review(def(text), def(approved)).flags).toEqual([]);
    const gone = removeStep(text, { block: 3 });
    expect(review(def(text), def(gone)).flags.map((f) => f.id)).toEqual(["gate:gate"]);
    const lowered = setOption(text, { block: 1, sub: 1 }, "coverage", undefined);
    expect(review(def(text), def(lowered)).flags.map((f) => f.id)).toEqual(["coverage:test"]);
  });

  it("compares two files line by line", () => {
    expect(lineDiff("a\nb\nc", "a\nc\nd")).toEqual([
      { kind: "same", text: "a" },
      { kind: "del", text: "b" },
      { kind: "same", text: "c" },
      { kind: "add", text: "d" },
    ]);
    expect(lineDiff("", "")).toEqual([{ kind: "same", text: "" }]);
  });
});
