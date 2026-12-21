// The pipeline file as the server reads it (modules/pipelines/definition), drawn as a runway. The file lives in Git and wins: this
// is only a reading of its text, never a second copy. A key the server would refuse is not judged here; only what the picture
// needs is read: the name, what starts a run, and each step with the steps it waits for.
import { flowItems, flowPairs, type Node, shapeOf, unquoted } from "./fileshape.ts";
import type { Definition } from "./definition.ts";

/** A step as the picture needs it: its name, the steps it waits for, and the words that go under its name. */
type LayerStep = { readonly name: string; readonly needs: readonly string[] };

/** layersOf puts each step on the row after the last step it waits for: steps with nothing to wait for are the first row, and steps
 * that wait for nothing in common sit on one row, side by side. A name that is waited for and is not in the list is ignored (the
 * list may be a page of the whole), and steps that wait for each other in a ring are put on a last row, so that nothing is lost. */
export function layersOf<T extends LayerStep>(steps: readonly T[]): readonly (readonly T[])[] {
  const row = new Map<string, number>();
  const names = new Set(steps.map((s) => s.name));
  let left = [...steps];
  const rows: T[][] = [];
  while (left.length > 0) {
    const ready = left.filter((s) => s.needs.every((n) => !names.has(n) || n === s.name || row.has(n)));
    const now = ready.length > 0 ? ready : left;
    const at = rows.length;
    for (const s of now) {
      row.set(s.name, at);
    }
    rows.push([...now]);
    left = left.filter((s) => !now.includes(s));
  }
  return rows;
}

/** definitionOf makes the model the picture draws from the rows of steps. */
export function definitionOf(
  name: string,
  starts: readonly string[],
  rows: readonly (readonly { readonly name: string; readonly words: string | null }[])[],
): Definition {
  return {
    name,
    starts,
    blocks: rows.map((row) => {
      const steps = row.map((s) => ({
        name: s.name,
        kind: "run" as const,
        options: {},
        when: s.words,
        fromProject: false,
      }));
      const [only] = steps;
      return steps.length === 1 && only !== undefined
        ? { together: false as const, steps: [only] as const }
        : { together: true as const, steps };
    }),
  };
}

type Read =
  | { readonly ok: true; readonly definition: Definition; readonly steps: number }
  | { readonly ok: false; readonly message: string };

const refused = (message: string): Read => ({ ok: false, message });

/** The most steps the picture draws: a file of more says so instead of drawing a runway no one can read. */
const drawnSteps = 200;

/** A key of a mapping as the picture reads it: what is written after it, its list, and whether anything is under it. */
type Field = { readonly inline: string; readonly items: readonly string[]; readonly body: boolean };

type Listed = { readonly name: string; readonly needs: readonly string[]; readonly words: string | null };

const fieldOf = (n: Node): Field => ({
  inline: n.inline,
  items: n.items,
  body: n.children.length + n.items.length > 0,
});

/** fieldsOf is the keys of a step, written under its name or in braces on its line. */
function fieldsOf(node: {
  readonly inline: string;
  readonly children: readonly Node[];
}): ReadonlyMap<string, Field> | null {
  if (node.inline !== "") {
    const pairs = flowPairs(node.inline);
    return pairs === null
      ? null
      : new Map([...pairs].map(([k, v]) => [k, { inline: v, items: [], body: v !== "" }] as const));
  }
  return node.children.length === 0 ? null : new Map(node.children.map((c) => [c.key, fieldOf(c)] as const));
}

/** needsOf is the names a step waits for: one, or a list in brackets or with dashes. */
function needsOf(field: Field | undefined): readonly string[] | null {
  if (field === undefined) {
    return [];
  }
  if (field.inline === "") {
    return field.items.map(unquoted);
  }
  const list = flowItems(field.inline);
  if (list !== null) {
    return list;
  }
  return field.inline.startsWith("[") || field.inline.startsWith("{") ? null : [unquoted(field.inline)];
}

/** wordsOf is what goes under a step's name: the one line the file says it is for, and that it has a condition. */
function wordsOf(fields: ReadonlyMap<string, Field>): string | null {
  const said = fields.get("description")?.inline ?? "";
  const description = /^[|>]/.test(said) ? "" : unquoted(said);
  const words = [
    description === "" ? null : description,
    fields.get("when")?.body === true ? "only on a condition" : null,
  ]
    .filter((w): w is string => w !== null)
    .join(" · ");
  return words === "" ? null : words;
}

/** stepOf reads one step of the file: its needs and its words, or why it cannot be read. */
function stepOf(
  name: string,
  node: { readonly inline: string; readonly children: readonly Node[] },
  names: ReadonlySet<string>,
): Listed | string {
  const fields = fieldsOf(node);
  if (fields === null) {
    return `the step ${name} is not a mapping of keys the page can read`;
  }
  const needs = needsOf(fields.get("needs"));
  if (needs === null) {
    return `the needs of the step ${name} are not a step name or a list of them`;
  }
  const unknown = needs.find((n) => !names.has(n));
  return unknown === undefined
    ? { name, needs, words: wordsOf(fields) }
    : `the step ${name} waits for ${unknown}, which is not a step of the file`;
}

const startWords: Readonly<Record<string, string>> = { push: "push", pull_request: "pull request" };

/** startsOf is what starts a run, in words: the keys under "on". */
function startsOf(on: Node | undefined): readonly string[] {
  const keys =
    on === undefined
      ? []
      : on.children.length > 0
        ? on.children.map((c) => c.key)
        : [...(flowPairs(on.inline)?.keys() ?? [])];
  return keys.map((k) => startWords[k] ?? k);
}

/** stepsOf is the steps of the file, each with the text it was written as: under the key "steps", or in braces after it. */
function stepsOf(
  node: Node | undefined,
): readonly { readonly key: string; readonly inline: string; readonly children: readonly Node[] }[] | null {
  if (node === undefined) {
    return null;
  }
  if (node.inline !== "") {
    const pairs = flowPairs(node.inline);
    return pairs === null ? null : [...pairs].map(([key, inline]) => ({ key, inline, children: [] }));
  }
  return node.children;
}

/** readRunway reads the text of a pipeline file. A file it cannot read says why in one plain sentence. */
export function readRunway(text: string): Read {
  const top = shapeOf(text);
  if (typeof top === "string") {
    return refused(top);
  }
  const steps = stepsOf(top.find((n) => n.key === "steps"));
  if (steps === null || steps.length === 0) {
    return refused("the file has no steps the page can read");
  }
  if (steps.length > drawnSteps) {
    return refused(`the file has more than ${drawnSteps} steps, more than the picture draws`);
  }
  const names = new Set(steps.map((s) => s.key));
  if (names.size !== steps.length) {
    return refused("a step name is written twice");
  }
  const listed: Listed[] = [];
  for (const step of steps) {
    const one = stepOf(step.key, step, names);
    if (typeof one === "string") {
      return refused(one);
    }
    listed.push(one);
  }
  const title = unquoted(top.find((n) => n.key === "pipeline")?.inline ?? "") || "pipeline";
  return {
    ok: true,
    definition: definitionOf(title, startsOf(top.find((n) => n.key === "on")), layersOf(listed)),
    steps: listed.length,
  };
}
