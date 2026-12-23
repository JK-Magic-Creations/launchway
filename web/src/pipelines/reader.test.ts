import { readFileSync } from "node:fs";
import path from "node:path";
import { describe, expect, it } from "vitest";
import { flowItems, flowPairs, shapeOf, unquoted } from "./fileshape.ts";
import { fallbackName, readRunway, tooLong } from "./runway.ts";

// The reader of a pipeline file (fileshape.ts, runway.ts) must draw the graph the server reads from a file, or say it cannot: never
// another graph. The table is made by the server's own parser (modules/pipelines/definition, webreader_test.go, which fails when the
// file is out of date): for each file, what the parser does with it.

type Server = {
  readonly accepted: boolean;
  readonly problem?: string;
  readonly name?: string;
  readonly starts?: readonly string[];
  readonly steps?: readonly {
    name: string;
    needs: readonly string[];
    description: string;
    conditional: boolean;
    after: string;
  }[];
};
type Case = {
  readonly name: string;
  readonly text: string;
  readonly pad_to?: number;
  readonly key: string;
  readonly server: Server;
};

/** readGraph is what the reader reads from a file as a graph (the name, the starts, the steps with what each waits for), or why it cannot. */
function readGraph(text: string, fallback: string) {
  const read = readRunway(text, fallback);
  return read.ok ? read.graph : read.message;
}

const maxFileBytes = 262_144;

const table = JSON.parse(
  readFileSync(
    path.join(process.cwd(), "..", "modules", "pipelines", "definition", "testdata", "web-reader.json"),
    "utf8",
  ),
) as readonly Case[];

/** textOf is the file of a case: made up to its length with a comment, as the Go test makes it. */
const textOf = (c: Case): string =>
  c.pad_to === undefined || c.pad_to <= c.text.length
    ? c.text
    : `${c.text}\n#${"x".repeat(c.pad_to - c.text.length - 2)}`;

/** The name of a file that writes none, as the page works it out from the path (the server's Options.Key). */
const fallbackOf = (c: Case): string => (c.key === "" ? "default" : c.key);

/** The files the server refuses for what they mean (a key it does not know, a condition that does not hold together, a password in an
 * address): the reader judges the shape of a file and not its meaning, so it may draw these, and the server says what is wrong when a
 * run starts. Every other file the server refuses, the reader refuses too. */
const refusedForMeaning = new Set([
  "invalid/condition",
  "invalid/not-yet",
  "invalid/other-tools-steps",
  "invalid/other-tools",
  "invalid/secrets",
  "invalid/short-image",
  "invalid/unknown-key",
  "invalid/values",
]);

describe("the table of the server's own reading", () => {
  it("holds every fixture of the server and the forms that tripped the reader", () => {
    const names = table.map((c) => c.name);
    for (const must of [
      "valid/diamond",
      "valid/after",
      "invalid/needs",
      "invalid/anchors",
      "m1 flow mapping on the line after its key",
      "m2 escaped quote in a flow step",
      "two needs",
      "two steps",
      "byte order mark",
      "end marker after the file",
      "a file one byte too long",
      "tab indent",
      "anchor",
      "flow sequence needs",
      "block sequence needs",
      "quoted key of a step",
      "a step named on",
      "a step named yes",
      "a step named 1",
      "crlf lines",
    ]) {
      expect(names, must).toContain(must);
    }
    expect(table.filter((c) => c.server.accepted).length).toBeGreaterThan(40);
  });

  /** disagreement says how the reader's answer differs from the server's for a file, or nothing when it does not. */
  function disagreement(c: Case): string | null {
    const got = readGraph(textOf(c), fallbackOf(c));
    if (typeof got === "string") {
      return null; // refusing is always allowed
    }
    if (!c.server.accepted) {
      return refusedForMeaning.has(c.name)
        ? null
        : `the server refuses it (${c.server.problem}) and the reader draws it`;
    }
    // The server keeps the needs of a step in order of name.
    const sorted = (steps: readonly { needs: readonly string[] }[] | undefined) =>
      steps?.map((s) => ({ ...s, needs: [...s.needs].sort() }));
    const same =
      got.name === c.server.name &&
      JSON.stringify([...got.starts].sort()) === JSON.stringify([...(c.server.starts ?? [])].sort()) &&
      JSON.stringify(sorted(got.steps)) === JSON.stringify(sorted(c.server.steps));
    return same ? null : `the reader draws ${JSON.stringify(got)} and the server reads ${JSON.stringify(c.server)}`;
  }

  it.each(table.map((c) => [c.name, c] as const))("never draws a picture that is not the server's: %s", (_name, c) => {
    expect(disagreement(c)).toBeNull();
  });

  it("reads the files of the format (every valid fixture, and the forms the reviewer named) and does not refuse them all", () => {
    const read = table.filter((c) => c.server.accepted && typeof readGraph(textOf(c), fallbackOf(c)) !== "string");
    for (const c of table.filter((x) => x.name.startsWith("valid/"))) {
      expect(
        read.map((r) => r.name),
        c.name,
      ).toContain(c.name);
    }
    for (const must of [
      "list form, flow steps and a block",
      "list form at the key's indent",
      "m2 escaped quote in a flow step",
      "escaped quote then comma in a flow step",
      "byte order mark",
      "end marker after the file",
      "start marker",
      "flow sequence needs",
      "block sequence needs",
      "crlf lines",
      "crlf lines in a text block",
      "a step named on",
      "a step named 1",
      "a quote in the middle of a plain value",
      "an escape in a quoted description",
      "a description with spaces round it",
      "needs left empty",
      "no pipeline name, the default file",
      "no pipeline name, a file in the folder",
      "the longest file",
    ]) {
      expect(
        read.map((r) => r.name),
        must,
      ).toContain(must);
    }
  });

  it("refuses with a plain reason the forms it does not fully read, and says which", () => {
    const why = (name: string): string => {
      const c = table.find((x) => x.name === name);
      const got = c === undefined ? "no such case" : readGraph(textOf(c), fallbackOf(c));
      return typeof got === "string" ? got : "drawn";
    };
    expect(why("m1 flow mapping on the line after its key")).toMatch(/not a key of a mapping/);
    expect(why("two needs")).toMatch(/needs is written twice/);
    expect(why("two steps")).toMatch(/steps is written twice/);
    expect(why("the same step twice")).toMatch(/a is written twice/);
    expect(why("the same key twice in a flow step")).toMatch(/not a mapping of keys/);
    expect(why("a file one byte too long")).toMatch(/262,145 bytes long and the longest the server reads is 262,144/);
    expect(why("quoted key of a step")).toMatch(/not a key of a mapping/);
    expect(why("a double quoted value over two lines")).toMatch(/goes over more than one line/);
    expect(why("a single quoted value over two lines")).toMatch(/goes over more than one line/);
    expect(why("tab indent")).toMatch(/tab/);
    expect(why("anchor")).toMatch(/anchor/);
    expect(why("a second document")).toMatch(/more than one YAML document/);
    expect(why("end marker then more")).toMatch(/more than one YAML document/);
    expect(why("a description as a text block")).toMatch(/description of the step a/);
    expect(why("a hex escape in a quoted description")).toMatch(/description of the step a/);
    expect(why("a step that waits for itself")).toMatch(/ring/);
    expect(why("invalid/cycle")).toMatch(/ring/);
    expect(why("a flow mapping over two lines")).toMatch(/not a mapping of keys/);
    expect(why("a flow sequence over two lines")).toMatch(/needs of the step b/);
  });
});

describe("the pieces of the reader", () => {
  it("reads quoted text as the format does", () => {
    expect(unquoted(`"a \\"b\\" \\\\ c"`)).toBe('a "b" \\ c');
    expect(unquoted("'it''s'")).toBe("it's");
    expect(unquoted("plain # not cut here")).toBe("plain # not cut here");
    for (const odd of [
      `"a"b"`,
      "'a'b'",
      `"\\x41"`,
      "{a: b}",
      "[a]",
      "*a",
      "&a x",
      "!tag x",
      "|",
      ">",
      "\\a",
      "'",
      `"`,
    ]) {
      expect(unquoted(odd), odd).toBeNull();
    }
  });

  it("splits a flow list and a flow mapping at the commas that are not quoted or inside brackets", () => {
    expect(flowItems("[a, \"b, c\", 'd']")).toEqual(["a", "b, c", "d"]);
    expect(flowItems('["a\\", b", c]')).toEqual(['a", b', "c"]);
    expect(flowItems("[a, [b]]")).toBeNull();
    expect(flowItems("[a, {b: 1}]")).toBeNull();
    expect(flowItems("[]")).toEqual([]);
    expect(flowItems("a, b")).toBeNull();
    expect([...(flowPairs('{ a: 1, b: "x, \\"y\\"", c: [1, 2], d: { e: 3 } }') ?? [])]).toEqual([
      ["a", "1"],
      ["b", '"x, \\"y\\""'],
      ["c", "[1, 2]"],
      ["d", "{ e: 3 }"],
    ]);
    expect(flowPairs("{ a: 1, a: 2 }")).toBeNull();
    expect(flowPairs('{ "a": 1 }')).toBeNull();
    expect(flowPairs("{ [a]: 1 }")).toBeNull();
    expect(flowPairs("{}")?.size).toBe(0);
    expect(flowPairs("a: 1")).toBeNull();
  });

  it("reads the keys of a file, a key under a key, and refuses a line that is not one", () => {
    const shape = shapeOf("a:\n  b: 1\n  c:\n    - x\n    - y\nd: [1, 2]\n");
    expect(
      typeof shape === "string" ? shape : shape.map((n) => [n.key, n.inline, n.children.map((c) => c.key), n.items]),
    ).toEqual([
      ["a", "", ["b", "c"], []],
      ["d", "[1, 2]", [], []],
    ]);
    expect(shapeOf("")).toMatch(/not a mapping/);
    expect(shapeOf("a: 1\n  b: 2\nc: 3\n  - x\n")).not.toBe(shapeOf("a: 1\n"));
    expect(shapeOf("a: [x\nb: 1\n")).toBeTypeOf("object");
  });

  it("counts the length of a file in bytes against the server's limit, and a short one is read", () => {
    expect(maxFileBytes).toBe(262_144);
    expect(tooLong(maxFileBytes)).toBeNull();
    expect(tooLong(maxFileBytes + 1)).toMatch(/262,144/);
    const wide = `steps:\n  a: { run: x, description: "${"é".repeat(maxFileBytes / 2)}" }\n`;
    expect(wide.length).toBeLessThan(maxFileBytes);
    expect(readRunway(wide).ok).toBe(false);
  });

  it("works out the name of a file that writes none from its path", () => {
    expect(fallbackName(".launchway/pipeline.yaml")).toBe("default");
    expect(fallbackName(".launchway/pipelines/nightly.yaml")).toBe("nightly");
    expect(fallbackName("ci/build.yaml")).toBe("default");
  });

  it("names a file that writes no name by its path, and draws what the server draws for a file", () => {
    const read = readRunway("steps:\n  a: { image: x, run: y }\n  b: { image: x, run: y, needs: a }\n", "nightly");
    expect(read.ok && read.definition.name).toBe("nightly");
    expect(read.ok && read.definition.blocks.map((b) => b.steps.map((s) => s.name))).toEqual([["a"], ["b"]]);
    expect(readRunway("steps:\n  a: { image: x, run: y }\n").ok).toBe(true);
  });
});
