// The pipeline file as the server reads it (modules/pipelines/definition), drawn as a runway. The file lives in Git and wins: this
// is only a reading of its text, never a second copy. Only what the picture needs is read: the name, what starts a run, and each step
// with the steps it waits for and the line it says it is for. A file the page does not fully understand is refused, never guessed at: the
// picture is the graph the server reads from the file, or none. A server operation that checks a file and answers its steps is coming;
// this reader is then what draws a file the server cannot be asked about.

import type { Definition } from "./definition.ts";
import { type Entry, entriesOf, flowItems, flowPairs, type Node, shapeOf, unquoted } from "./fileshape.ts";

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

/** A step as the picture draws it: its name, the line it is for, and whether it has a condition. */
type Drawn = {
  readonly name: string;
  readonly description?: string;
  readonly conditional?: boolean;
  readonly after?: After;
};

/** What a step runs after, when that is not the success of everything before it. */
type After = "" | "failed" | "always";

const afterWords: Readonly<Record<After, string | null>> = {
  "": null,
  failed: "only after a failure",
  always: "always, also after a failure",
};

/** whenOf says in words when a step runs; null for one that runs after every success. */
function whenOf(s: Drawn): string | null {
  const words = [afterWords[s.after ?? ""], s.conditional === true ? "only on a condition" : null];
  return words.filter((w) => w !== null).join("; ") || null;
}

/** definitionOf makes the model the picture draws from the rows of steps. */
export function definitionOf(name: string, starts: readonly string[], rows: readonly (readonly Drawn[])[]): Definition {
  return {
    name,
    starts,
    blocks: rows.map((row) => {
      const steps = row.map((s) => ({
        name: s.name,
        kind: "run" as const,
        options: {},
        when: whenOf(s),
        ...(s.description === undefined || s.description === "" ? {} : { description: s.description }),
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
  | { readonly ok: true; readonly definition: Definition; readonly graph: Graph }
  | { readonly ok: false; readonly message: string };

const refused = (message: string): Read => ({ ok: false, message });

/** The most steps the picture draws: a file of more says so instead of drawing a runway no one can read. */
const drawnSteps = 200;

/** The longest pipeline file the server reads (the file_bytes limit of the definition). */
const maxFileBytes = 256 * 1024;

/** tooLong says why a file of this many bytes is not read, or nothing when it is short enough. */
export function tooLong(bytes: number): string | null {
  return bytes > maxFileBytes
    ? `the file is ${bytes.toLocaleString("en-US")} bytes long and the longest the server reads is ${maxFileBytes.toLocaleString("en-US")}`
    : null;
}

/** fallbackName is the name of a pipeline whose file writes none, as the server names it from the file's path: the file's own name for
 * one in the folder of further pipelines, else the name of the default pipeline. */
export function fallbackName(path: string): string {
  return /^\.launchway\/pipelines\/([^/]+)\.yaml$/.exec(path)?.[1] ?? "default";
}

/** A pipeline's name as the server has it: lower-case letters, digits and hyphens. */
const pipelineName = /^[a-z0-9][a-z0-9-]{0,62}$/;

/** A key of a mapping as the picture reads it: what is written after it, its list, and whether anything is under it. */
type Field = {
  readonly inline: string;
  readonly items: readonly string[];
  readonly children: readonly Node[];
  readonly body: boolean;
};

/** A step as the file says it: its name, the steps it waits for, the line it says it is for, and whether it has a condition. */
type Listed = {
  readonly name: string;
  readonly needs: readonly string[];
  readonly description: string;
  readonly conditional: boolean;
  readonly after: After;
};

/** The graph a file draws: its name, the keys under "on", and its steps in the order it wrote them. */
type Graph = { readonly name: string; readonly starts: readonly string[]; readonly steps: readonly Listed[] };

const fieldOf = (n: Node): Field => ({
  inline: n.inline,
  items: n.items,
  children: n.children,
  body: n.inline !== "" || n.children.length + n.items.length > 0,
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
      : new Map([...pairs].map(([k, v]) => [k, { inline: v, items: [], children: [], body: v !== "" }] as const));
  }
  return node.children.length === 0 ? null : new Map(node.children.map((c) => [c.key, fieldOf(c)] as const));
}

const isText = (n: string | null): n is string => n !== null;

/** needsOf is the names a step waits for: one, or a list in brackets or with dashes; null when it is none of these. */
function needsOf(field: Field | undefined): readonly string[] | null {
  const said = field?.inline ?? "";
  const list =
    field === undefined || /^(?:~|null|Null|NULL)$/.test(said)
      ? []
      : said === ""
        ? field.items.map(unquoted)
        : /^[[{]/.test(said)
          ? flowItems(said)
          : [unquoted(said)];
  return list?.every(isText) === true ? list : null;
}

/** descriptionOf is the one line a step says it is for; null when the file writes it in a form the page does not read. */
function descriptionOf(field: Field | undefined): string | null {
  const said = field?.inline ?? "";
  return said === "" ? "" : /^[|>]/.test(said) ? null : (unquoted(said)?.trim() ?? null);
}

/** conditionsOf reads the key "when": failed, always, or a mapping with "after", "if" or both; null when it is none of these. */
function conditionsOf(field: Field | undefined): Pick<Listed, "after" | "conditional"> | null {
  if (field === undefined || !field.body) {
    return { conditional: false, after: "" };
  }
  if (field.inline !== "" && !field.inline.startsWith("{")) {
    const after = afterOf(field.inline);
    return after === null ? null : { conditional: false, after };
  }
  const keys = fieldsOf(field);
  const said = keys?.get("after");
  const after = said === undefined ? "" : afterOf(said.inline);
  return keys === null || after === null ? null : { conditional: keys.has("if"), after };
}

function afterOf(written: string): After | null {
  const word = unquoted(written);
  return word === "failed" || word === "always" ? word : null;
}

/** waitingFor gives each step that runs after a failure, or always, and writes no needs the ones it means: every step in a group above it,
 * or in a mapping (groups is null) every step that is not such a step; of those the ones no other of them waits for. It answers the
 * name of a step with nothing before it instead. */
function waitingFor(
  listed: readonly Listed[],
  wrote: ReadonlySet<string>,
  groups: ReadonlyMap<string, number> | null,
): readonly Listed[] | string {
  const out: Listed[] = [];
  for (const step of listed) {
    if (step.after === "" || wrote.has(step.name)) {
      out.push(step);
      continue;
    }
    const at = groups?.get(step.name) ?? 0;
    const before = [...out, ...listed.slice(out.length)].filter(
      (s) => s.name !== step.name && (groups === null ? s.after === "" : (groups.get(s.name) ?? 0) < at),
    );
    const waited = new Set(before.flatMap((s) => s.needs));
    if (before.length === 0) {
      return `no step comes before ${step.name}, which runs after others have ended`;
    }
    out.push({ ...step, needs: before.map((s) => s.name).filter((n) => !waited.has(n)) });
  }
  return out;
}

/** stepOf reads one step of the file, or says why it cannot. */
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
  const description = descriptionOf(fields.get("description"));
  if (needs === null || description === null) {
    return `the ${needs === null ? "needs" : "description"} of the step ${name} are not written in a form the page reads`;
  }
  const conditions = conditionsOf(fields.get("when"));
  if (conditions === null) {
    return `when the step ${name} runs is not written in a form the page reads`;
  }
  const unknown = needs.find((n) => !names.has(n));
  if (unknown !== undefined) {
    return `the step ${name} waits for ${unknown}, which is not a step of the file`;
  }
  return new Set(needs).size === needs.length
    ? { name, needs, description, ...conditions }
    : `the step ${name} lists a step it waits for twice`;
}

/** startsOf is what starts a run: the keys under "on"; null when they are written in a form the page does not read. */
function startsOf(on: Node | undefined): readonly string[] | null {
  if (on === undefined || (on.inline === "" && on.items.length === 0)) {
    return on?.children.map((c) => c.key) ?? [];
  }
  const pairs = on.inline === "" ? null : flowPairs(on.inline);
  return pairs === null ? null : [...pairs.keys()];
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

/** A step of the file, with the text it was written as, before what it waits for is read. */
type Written = {
  readonly key: string;
  readonly inline: string;
  readonly children: readonly Node[];
};

/** A step of the list form: what it is written as, and the names it waits for when it writes no needs. */
type Ordered = Written & { readonly implicit: readonly string[] };

/** A step's name in the list form, as the server allows it: it holds "gate" back for itself. */
const stepName = /^[a-z0-9][a-z0-9_-]{0,62}$/;

/** keysOf is the keys of an entry of the list as they are written, so that name and parallel can be looked at first. */
function keysOf(entry: Entry): readonly Node[] | null {
  if (entry.inline === "") {
    return entry.children;
  }
  const pairs = flowPairs(entry.inline);
  return pairs === null ? null : [...pairs].map(([key, inline]) => ({ key, inline, items: [], children: [] }));
}

const notRead = "the list of steps is not written in a form the page reads";

/** namedStep takes the name out of an entry of the list. */
function namedStep(keys: readonly Node[], implicit: readonly string[]): Ordered | string {
  const name = unquoted(keys.find((k) => k.key === "name")?.inline ?? "");
  if (name === null || !stepName.test(name) || name === "gate") {
    return "a step of the list has no name a step can have";
  }
  return { key: name, inline: "", children: keys.filter((k) => k.key !== "name"), implicit };
}

/** groupOf is the steps one entry of the list holds: itself, or the steps of its parallel block. */
function groupOf(entry: Entry, before: readonly string[]): readonly Ordered[] | string {
  const keys = keysOf(entry);
  if (keys === null) {
    return notRead;
  }
  const block = keys.find((k) => k.key === "parallel");
  const inner = block === undefined ? [entry] : entriesOf(block);
  if (typeof inner === "string") {
    return inner;
  }
  if (block !== undefined && (keys.length !== 1 || inner.length < 2)) {
    return "a parallel block is written alone and holds at least two steps";
  }
  const group: Ordered[] = [];
  for (const one of inner) {
    const own = keysOf(one);
    const step = own === null || own.some((k) => k.key === "parallel") ? notRead : namedStep(own, before);
    if (typeof step === "string") {
      return step;
    }
    group.push(step);
  }
  return group;
}

/** orderedSteps reads the list form: the steps run top to bottom, each group waiting for the one above it. */
function orderedSteps(node: Node):
  | {
      readonly steps: readonly Ordered[];
      readonly above: ReadonlySet<string>[];
      readonly groups: ReadonlyMap<string, number>;
    }
  | string {
  const entries = entriesOf(node);
  if (typeof entries === "string") {
    return entries;
  }
  const steps: Ordered[] = [];
  const above: ReadonlySet<string>[] = [];
  const seen = new Set<string>();
  const groups = new Map<string, number>();
  let before: readonly string[] = [];
  for (const [i, entry] of entries.entries()) {
    const group = groupOf(entry, before);
    if (typeof group === "string") {
      return group;
    }
    const earlier = new Set(seen);
    for (const step of group) {
      if (seen.has(step.key)) {
        return `the step name ${step.key} is used twice`;
      }
      seen.add(step.key);
      groups.set(step.key, i);
      steps.push(step);
      above.push(earlier);
    }
    before = group.map((s) => s.key);
  }
  return { steps, above, groups };
}

/** listedOf reads the steps of the list form into what the picture draws. */
function listedOf(node: Node): readonly Listed[] | string {
  const read = orderedSteps(node);
  if (typeof read === "string") {
    return read;
  }
  if (read.steps.length > drawnSteps) {
    return tooMany;
  }
  const names = new Set(read.steps.map((s) => s.key));
  const listed: Listed[] = [];
  for (const [i, step] of read.steps.entries()) {
    const one = stepOf(step.key, step, names);
    if (typeof one === "string") {
      return one;
    }
    const needs = step.children.some((c) => c.key === "needs") ? one.needs : step.implicit;
    const later = needs.find((n) => !read.above[i]?.has(n));
    if (later !== undefined) {
      return `the step ${step.key} waits for ${later}, which is not above it`;
    }
    listed.push({ ...one, needs });
  }
  return waitingFor(listed, wroteNeeds(read.steps), read.groups);
}

/** wroteNeeds is the steps that write needs themselves. */
const wroteNeeds = (steps: readonly Written[]): ReadonlySet<string> =>
  new Set(steps.filter((s) => fieldsOf(s)?.has("needs") === true).map((s) => s.key));

const tooMany = `the file has more than ${drawnSteps} steps, more than the picture draws`;

/** mappedOf reads the steps written as a mapping of names to keys. */
function mappedOf(steps: readonly Written[]): readonly Listed[] | string {
  if (steps.length > drawnSteps) {
    return tooMany;
  }
  const names = new Set(steps.map((s) => s.key));
  const listed: Listed[] = [];
  for (const step of steps) {
    const one = stepOf(step.key, step, names);
    if (typeof one === "string") {
      return one;
    }
    listed.push(one);
  }
  return waitingFor(listed, wroteNeeds(steps), null);
}

/** listedSteps reads the steps of the file, in either of its two forms. */
function listedSteps(node: Node | undefined): readonly Listed[] | string {
  if (node?.list !== undefined) {
    return listedOf(node);
  }
  const steps = stepsOf(node);
  return steps === null || steps.length === 0 ? noSteps : mappedOf(steps);
}

const noSteps = "the file has no steps, or no starts, that the page can read";

/** readGraph reads the text of a pipeline file into the graph it draws, or says in one plain sentence why it cannot. fallback is the
 * name of a file that writes none: the one its path gives, as the server names it. */
function readGraph(text: string, fallback: string): Graph | string {
  const long = tooLong(new TextEncoder().encode(text).length);
  const top = long === null ? shapeOf(text.replace(/^\uFEFF/, "")) : long;
  if (typeof top === "string") {
    return top;
  }
  const listed = listedSteps(top.find((n) => n.key === "steps"));
  const starts = startsOf(top.find((n) => n.key === "on"));
  if (typeof listed === "string") {
    return listed;
  }
  if (starts === null) {
    return noSteps;
  }
  const written = top.find((n) => n.key === "pipeline");
  const name = written === undefined ? fallback : unquoted(written.inline);
  if (name === null || !pipelineName.test(name)) {
    return "the name of the pipeline is not one a pipeline can have";
  }
  const at = new Map(layersOf(listed).flatMap((row, i) => row.map((s) => [s.name, i] as const)));
  if (listed.some((s) => s.needs.some((n) => (at.get(n) ?? 0) >= (at.get(s.name) ?? 0)))) {
    return "steps wait for each other in a ring";
  }
  return { name, starts, steps: listed };
}

/** The trigger that is read and starts nothing yet: the server says so in a warning, and the picture does not name it as a start. */
const idleTrigger = "pull_request";

/** readRunway reads the text of a pipeline file and draws it as a runway. A file it cannot read says why in one plain sentence. */
export function readRunway(text: string, fallback = "pipeline"): Read {
  const graph = readGraph(text, fallback);
  return typeof graph === "string"
    ? refused(graph)
    : {
        ok: true,
        definition: definitionOf(
          graph.name,
          graph.starts.filter((k) => k !== idleTrigger),
          layersOf(graph.steps),
        ),
        graph,
      };
}
