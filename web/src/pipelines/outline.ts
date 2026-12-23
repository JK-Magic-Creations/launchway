// The steps of a pipeline file as lines of its text, and the changes made to them. Nothing here writes the file out again from a model:
// a change cuts, moves or rewrites only the lines of the step it is about, so every comment, blank line and the author's own layout stay
// as written. A form this does not read (a step written on one line, a list in brackets) is not changed here: it is changed in File.
// Every change is read back with the runway's reader, and one that would not read is not made.
import type { Span } from "./definition.ts";
import { flowItems, flowPairs, shapeOf, unquoted, withoutComment } from "./fileshape.ts";
import { readRunway } from "./runway.ts";

/** The keys of a step the page gives a field of its own. */
export type Key = "image" | "run" | "description" | "when" | "timeout" | "needs" | "station";

export type Station = { readonly pool: string; readonly labels: readonly string[] };

export type StepText = {
  readonly name: string;
  readonly image: string;
  /** The container it runs in, by the name the file gives it: such a step writes no image. */
  readonly container: string;
  readonly run: string;
  readonly description: string;
  /** The expression under when.if. */
  readonly when: string;
  readonly timeout: string;
  /** The steps it says it waits for, or null when it writes none. */
  readonly needs: readonly string[] | null;
  /** The pool of Stations and the labels it writes under station; "" and none when it writes none. */
  readonly station: Station;
  /** The keys written in a form the page shows and does not change. */
  readonly fixed: ReadonlySet<Key>;
  /** The step is in a parallel block. */
  readonly together: boolean;
  /** The step is written on one line: none of it is changed here. */
  readonly oneLine: boolean;
  readonly span: Span;
};

type Step = { readonly kind: "step"; lead: string[]; body: string[] };
type Parallel = { readonly kind: "parallel"; lead: string[]; header: string[]; items: Step[] };
type Item = Step | Parallel;

type Tree = {
  readonly list: boolean;
  /** The indent of the items of the list (or of the step names of the mapping). */
  readonly indent: number;
  readonly head: string[];
  readonly items: Item[];
  readonly tail: string[];
  readonly newline: string;
};

const indentOf = (line: string): number => line.length - line.trimStart().length;
const significant = (line: string): boolean => {
  const t = line.trim();
  return t !== "" && !t.startsWith("#");
};
const dashed = (line: string): boolean => /^\s*-(\s|$)/.test(line);
const pad = (n: number): string => " ".repeat(n);

/** The lines from `from` that belong to the block of items at `indent`: up to the first line that ends it. */
function sectionEnd(lines: readonly string[], from: number, indent: number, list: boolean): number {
  let i = from;
  for (; i < lines.length; i += 1) {
    const line = lines[i] as string;
    if (significant(line) && (indentOf(line) < indent || (indentOf(line) === indent && list && !dashed(line)))) {
      break;
    }
  }
  return i;
}

/** The items of one level: each with the lines before it (its comments) and its own lines. What follows the last item is the rest. */
function itemsOf(
  lines: readonly string[],
  indent: number,
): { items: { lead: string[]; body: string[] }[]; rest: string[] } {
  const items: { lead: string[]; body: string[] }[] = [];
  let pending: string[] = [];
  for (const line of lines) {
    const starts = significant(line) && indentOf(line) === indent;
    const inside = line.trim() !== "" && indentOf(line) > indent;
    if (starts) {
      items.push({ lead: pending, body: [line] });
      pending = [];
    } else if (inside && items.length > 0) {
      items[items.length - 1]?.body.push(...pending, line);
      pending = [];
    } else {
      pending.push(line);
    }
  }
  return { items, rest: pending };
}

const parallelLine = /^\s*-\s+parallel:\s*(#.*)?$/;

/** An entry of the list: a step, or a parallel block with its own steps; null when the block is not written one step under another. */
function itemOf(raw: { lead: string[]; body: string[] }): Item | null {
  if (!parallelLine.test(raw.body[0] as string)) {
    return { kind: "step", ...raw };
  }
  const first = raw.body.findIndex((l, i) => i > 0 && significant(l));
  const nested = raw.body[first];
  if (first === -1 || nested === undefined || !dashed(nested)) {
    return null;
  }
  // The comments between "parallel:" and its first step go with that step.
  const inner = itemsOf(raw.body.slice(1), indentOf(nested));
  return {
    kind: "parallel",
    lead: raw.lead,
    header: [raw.body[0] as string],
    items: inner.items.map((i) => ({ kind: "step", ...i })),
  };
}

function treeOf(text: string): Tree | null {
  const newline = text.includes("\r\n") ? "\r\n" : "\n";
  const lines = text.split(newline);
  const at = lines.findIndex((l) => /^steps:\s*(#.*)?$/.test(l));
  const first = lines.findIndex((l, i) => i > at && significant(l));
  const opening = lines[first];
  if (at === -1 || opening === undefined) {
    return null;
  }
  const list = dashed(opening);
  const indent = indentOf(opening);
  if (!list && indent === 0) {
    return null;
  }
  const end = sectionEnd(lines, first, indent, list);
  const raw = itemsOf(lines.slice(at + 1, end), indent);
  const items = raw.items.map((r) => (list ? itemOf(r) : ({ kind: "step", ...r } as const)));
  if (items.some((i) => i === null)) {
    return null;
  }
  return {
    list,
    indent,
    head: lines.slice(0, at + 1),
    items: items as Item[],
    tail: [...raw.rest, ...lines.slice(end)],
    newline,
  };
}

const linesOfItem = (i: Item): string[] =>
  i.kind === "step" ? [...i.lead, ...i.body] : [...i.lead, ...i.header, ...i.items.flatMap(linesOfItem)];

const textOf = (tree: Tree): string =>
  [...tree.head, ...tree.items.flatMap(linesOfItem), ...tree.tail].join(tree.newline);

/** The keys of a step as their own block of lines: the dash of a list entry stands for two of its spaces. */
type Keys = { lines: string[]; readonly indent: number; readonly oneLine: boolean };

function keysOf(step: Step, list: boolean): Keys {
  const first = step.body[0] as string;
  if (list) {
    const opened = first.replace(/^(\s*)-/, "$1 ");
    const indent = indentOf(opened);
    return { lines: [opened, ...step.body.slice(1)], indent, oneLine: opened.trimStart().startsWith("{") };
  }
  const child = step.body.slice(1).find(significant);
  return {
    lines: step.body.slice(1),
    indent: child === undefined ? indentOf(first) + 2 : indentOf(child),
    oneLine: !/:\s*(#.*)?$/.test(withoutComment(first).trimEnd()),
  };
}

/** bodyOf puts the keys back as the lines of the step: the dash goes to the first line of a list entry. */
function bodyOf(step: Step, keys: Keys, list: boolean): string[] {
  if (!list) {
    return [step.body[0] as string, ...keys.lines];
  }
  const dash = indentOf(step.body[0] as string);
  const lines = [...keys.lines];
  const at = lines.findIndex(significant);
  const line = lines[at] as string;
  lines[at] = `${pad(dash)}-${pad(keys.indent - dash - 1)}${line.slice(keys.indent)}`;
  return lines;
}

/** Where a key and what is written under it stand among the keys of a step. */
function extent(keys: Keys, key: string): { readonly from: number; readonly to: number } | null {
  const from = keys.lines.findIndex((l) => indentOf(l) === keys.indent && l.slice(keys.indent).startsWith(`${key}:`));
  if (from === -1) {
    return null;
  }
  const bare = /:\s*$/.test(withoutComment(keys.lines[from] as string).trimEnd());
  let to = from + 1;
  let end = to;
  for (; to < keys.lines.length; to += 1) {
    const line = keys.lines[to] as string;
    const under = indentOf(line) > keys.indent || (bare && indentOf(line) === keys.indent && dashed(line));
    if (line.trim() !== "" && !under) {
      break;
    }
    end = line.trim() === "" ? end : to + 1;
  }
  return { from, to: end };
}

type Value = { readonly said: string; readonly under: readonly string[] };

function valueAt(keys: Keys, key: string): Value | null {
  const at = extent(keys, key);
  if (at === null) {
    return null;
  }
  const line = withoutComment(keys.lines[at.from] as string).trimEnd();
  return { said: line.slice(keys.indent + key.length + 1).trim(), under: keys.lines.slice(at.from + 1, at.to) };
}

type Read = { readonly value: string; readonly fixed: boolean };

/** scalarOf reads a key written as one value or a block of lines; a folded block, or a value over several lines, is shown only. */
function scalarOf(value: Value | null): Read {
  if (value === null) {
    return { value: "", fixed: false };
  }
  const { said, under } = value;
  if (/^[|>]/.test(said)) {
    const indent = Math.min(...under.filter((l) => l.trim() !== "").map(indentOf));
    const body = under.map((l) => l.slice(indent));
    return { value: body.join(said.startsWith(">") ? " " : "\n").trimEnd(), fixed: !/^\|[-+]?$/.test(said) };
  }
  if (under.some(significant)) {
    return { value: [said, ...under.map((l) => l.trim())].join(" ").trim(), fixed: true };
  }
  const plain = unquoted(said);
  return plain === null ? { value: said, fixed: true } : { value: plain, fixed: false };
}

function whenOf(value: Value | null): Read {
  if (value === null) {
    return { value: "", fixed: false };
  }
  const inline = value.said === "" ? null : flowPairs(value.said);
  const child = value.under.find((l) => l.trim().startsWith("if:"));
  const said =
    inline === null ? (child === undefined ? undefined : withoutComment(child).trim().slice(3)) : inline.get("if");
  const plain = said === undefined ? null : unquoted(said);
  return plain === null ? { value: value.said, fixed: true } : { value: plain, fixed: false };
}

function needsOf(value: Value | null): { readonly value: readonly string[] | null; readonly fixed: boolean } {
  if (value === null) {
    return { value: null, fixed: false };
  }
  const items =
    value.said === ""
      ? value.under.filter(significant).map((l) => unquoted(withoutComment(l).trim().replace(/^-\s*/, "")))
      : value.said.startsWith("[")
        ? flowItems(value.said)
        : [unquoted(value.said)];
  const read = items?.every((n): n is string => n !== null) === true ? (items as string[]) : null;
  return { value: read ?? [], fixed: read === null };
}

/** listOf is a list written on its line, in brackets or as one value; null when it is in another form. */
function listOf(said: string): readonly string[] | null {
  const items = said.startsWith("[") ? flowItems(said) : [unquoted(said)];
  return items?.every((n): n is string => n !== null) === true ? (items as string[]) : null;
}

/** stationOf reads station written on its line in braces, or with pool and labels one under the other. A form with a comment inside
 * is shown only, so that writing it again loses none. */
function stationOf(value: Value | null): { readonly value: Station; readonly fixed: boolean } {
  const none = { pool: "", labels: [] };
  if (value === null) {
    return { value: none, fixed: false };
  }
  const under = value.under.filter((l) => l.trim() !== "");
  const flow = value.said === "" ? null : flowPairs(value.said);
  const pairs =
    flow ??
    (value.said === ""
      ? new Map(
          under.map((l) => {
            const at = l.indexOf(":");
            return [l.slice(0, Math.max(at, 0)).trim(), l.slice(at + 1).trim()] as const;
          }),
        )
      : null);
  if (pairs === null || (flow === null && under.some((l) => withoutComment(l).trimEnd() !== l.trimEnd()))) {
    return { value: none, fixed: true };
  }
  const pool = pairs.has("pool") ? unquoted(pairs.get("pool") ?? "") : "";
  const labels = pairs.has("labels") ? listOf(pairs.get("labels") ?? "") : [];
  const known = [...pairs.keys()].every((k) => k === "pool" || k === "labels");
  return pool === null || labels === null || !known
    ? { value: none, fixed: true }
    : { value: { pool, labels }, fixed: false };
}

function nameOf(step: Step, list: boolean): string {
  if (!list) {
    return (step.body[0] as string).trim().split(":")[0] as string;
  }
  const keys = keysOf(step, true);
  if (keys.oneLine) {
    return unquoted(flowPairs(withoutComment(keys.lines[0] as string))?.get("name") ?? "") ?? "";
  }
  return scalarOf(valueAt(keys, "name")).value;
}

function stepText(step: Step, list: boolean, together: boolean, start: number): StepText {
  const keys = keysOf(step, list);
  const image = scalarOf(valueAt(keys, "image"));
  const run = scalarOf(valueAt(keys, "run"));
  const description = scalarOf(valueAt(keys, "description"));
  const timeout = scalarOf(valueAt(keys, "timeout"));
  const when = whenOf(valueAt(keys, "when"));
  const needs = needsOf(valueAt(keys, "needs"));
  const station = stationOf(valueAt(keys, "station"));
  const read = { image, run, description, timeout, when, needs, station };
  return {
    name: nameOf(step, list),
    image: image.value,
    container: scalarOf(valueAt(keys, "container")).value,
    run: run.value,
    description: description.value,
    timeout: timeout.value,
    when: when.value,
    needs: needs.value,
    station: station.value,
    fixed: new Set((Object.keys(read) as Key[]).filter((k) => read[k].fixed)),
    together,
    oneLine: keys.oneLine,
    span: { start, end: start + step.body.length - 1 },
  };
}

export type Outline = { readonly list: boolean; readonly steps: readonly StepText[] };

/** outlineOf is the steps of a file and the lines of each, or null when the steps are not written one under another. */
export function outlineOf(text: string): Outline | null {
  const tree = treeOf(text);
  if (tree === null) {
    return null;
  }
  const steps: StepText[] = [];
  let line = tree.head.length;
  const add = (step: Step, together: boolean) => {
    line += step.lead.length;
    steps.push(stepText(step, tree.list, together, line + 1));
    line += step.body.length;
  };
  for (const item of tree.items) {
    if (item.kind === "step") {
      add(item, false);
    } else {
      line += item.lead.length + item.header.length;
      for (const s of item.items) {
        add(s, true);
      }
    }
  }
  return { list: tree.list, steps };
}

const namesOf = (tree: Tree): string[] =>
  tree.items.flatMap((i) => (i.kind === "step" ? [i] : i.items)).map((s) => nameOf(s, tree.list));

/** checked gives the new text when it still reads as a pipeline of the steps the change was meant to leave, else nothing. */
function checked(tree: Tree, names: readonly string[]): string | null {
  const next = textOf(tree);
  const read = readRunway(next, "default");
  if (!read.ok) {
    return null;
  }
  const have = read.graph.steps.map((s) => s.name);
  return have.length === names.length && names.every((n) => have.includes(n)) ? next : null;
}

/** Where a step is: the list that holds it, its place there, and the parallel block it is in. */
type Found = { readonly holder: Item[]; readonly at: number; readonly step: Step; readonly block: Parallel | null };

function find(tree: Tree, name: string): Found | null {
  for (const [at, item] of tree.items.entries()) {
    if (item.kind === "step") {
      if (nameOf(item, tree.list) === name) {
        return { holder: tree.items, at, step: item, block: null };
      }
    } else {
      const inner = item.items.findIndex((s) => nameOf(s, tree.list) === name);
      const step = item.items[inner];
      if (step !== undefined) {
        return { holder: item.items, at: inner, step, block: item };
      }
    }
  }
  return null;
}

const safe = /^[A-Za-z0-9_./$(](?:[^\n]*[^\s:])?$/;
/** A value as it is written after its key: plain when YAML reads it as the same text, else in double quotes. */
function written(value: string): string {
  const plain =
    safe.test(value) &&
    !/: |\s#|\t/.test(value) &&
    !/^(?:true|false|null|yes|no|on|off|[-+.]?[0-9][0-9._]*)$/i.test(value);
  return plain ? value : JSON.stringify(value);
}

function rendered(key: Key | "name", value: string | readonly string[] | Station, indent: number): string[] {
  const at = `${pad(indent)}${key}:`;
  if (typeof value !== "string" && "pool" in value) {
    const said = [
      ...(value.pool === "" ? [] : [`pool: ${written(value.pool)}`]),
      ...(value.labels.length === 0 ? [] : [`labels: [${value.labels.map(written).join(", ")}]`]),
    ];
    return [`${at} { ${said.join(", ")} }`];
  }
  if (typeof value !== "string") {
    return [`${at} [${value.join(", ")}]`];
  }
  if (key === "when") {
    return [`${at} { if: ${JSON.stringify(value)} }`];
  }
  if (value.includes("\n") && !/^\s/.test(value)) {
    const body = value.replace(/\n+$/, "").split("\n");
    return [
      `${at} |${value.endsWith("\n") ? "" : "-"}`,
      ...body.map((l) => (l === "" ? "" : `${pad(indent + 2)}${l}`)),
    ];
  }
  return [`${at} ${written(value)}`];
}

/** write gives a key of a step a new value in place, adds it after the last key, or takes it out. A comment on the key's line stays. */
function write(
  step: Step,
  list: boolean,
  key: Key | "name",
  value: string | readonly string[] | Station | undefined,
): void {
  const keys = keysOf(step, list);
  const at = extent(keys, key);
  const lines = value === undefined ? [] : rendered(key, value, keys.indent);
  if (at === null) {
    let last = keys.lines.length;
    while (
      last > 0 &&
      !significant(keys.lines[last - 1] as string) &&
      indentOf(keys.lines[last - 1] as string) <= keys.indent
    ) {
      last -= 1;
    }
    keys.lines.splice(last, 0, ...lines);
  } else {
    const line = keys.lines[at.from] as string;
    const comment = line.slice(withoutComment(line).trimEnd().length);
    if (lines.length > 0) {
      lines[0] += comment;
    }
    keys.lines.splice(at.from, at.to - at.from, ...lines);
  }
  step.body = bodyOf(step, keys, list);
}

/** What a step that names neither image nor container runs in, in words: what the file writes under defaults, or "" when that is nothing. */
export function defaultPlaceOf(text: string): string {
  const top = shapeOf(text);
  const defaults = typeof top === "string" ? undefined : top.find((n) => n.key === "defaults");
  if (defaults === undefined) {
    return "";
  }
  const of = (key: string): string =>
    unquoted(
      (defaults.inline === ""
        ? defaults.children.find((n) => n.key === key)?.inline
        : flowPairs(defaults.inline)?.get(key)) ?? "",
    ) ?? "";
  const [image, container] = [of("image"), of("container")];
  if (image !== "") {
    return `${image}, from the defaults`;
  }
  return container === "" ? "" : `the container ${container}, from the defaults`;
}

/** setField gives a step's key a value, or takes it out when the value is empty. */
export function setField(text: string, name: string, key: Key, value: string | readonly string[]): string | null {
  const tree = treeOf(text);
  const found = tree === null ? null : find(tree, name);
  if (tree === null || found === null || keysOf(found.step, tree.list).oneLine) {
    return null;
  }
  write(found.step, tree.list, key, value.length === 0 ? undefined : value);
  return checked(tree, namesOf(tree));
}

/** setStation says which pool and labels a step asks for, or takes the key out when it asks for neither. */
export function setStation(text: string, name: string, station: Station): string | null {
  const tree = treeOf(text);
  const found = tree === null ? null : find(tree, name);
  if (tree === null || found === null || keysOf(found.step, tree.list).oneLine) {
    return null;
  }
  const none = station.pool === "" && station.labels.length === 0;
  write(found.step, tree.list, "station", none ? undefined : station);
  return checked(tree, namesOf(tree));
}

/** A step's name as the server allows it. */
export const stepName = /^[a-z0-9][a-z0-9_-]{0,62}$/;

/** Every step that waits for `name` waits for `next` instead, or no longer waits for it when there is none. */
function retarget(tree: Tree, name: string, next: string | null): void {
  for (const step of tree.items.flatMap((i) => (i.kind === "step" ? [i] : i.items))) {
    const needs = needsOf(valueAt(keysOf(step, tree.list), "needs")).value;
    if (needs?.includes(name) === true) {
      const kept = needs.flatMap((n) => (n !== name ? [n] : next === null ? [] : [next]));
      write(step, tree.list, "needs", kept.length === 0 ? undefined : kept);
    }
  }
}

/** renameStep gives a step another name, and every step that waits for it the new one. */
export function renameStep(text: string, name: string, next: string): string | null {
  const tree = treeOf(text);
  const found = tree === null ? null : find(tree, name);
  if (tree === null || found === null || !stepName.test(next) || namesOf(tree).includes(next)) {
    return null;
  }
  if (keysOf(found.step, tree.list).oneLine) {
    return null;
  }
  retarget(tree, name, next);
  if (tree.list) {
    write(found.step, true, "name", next);
  } else {
    found.step.body[0] = (found.step.body[0] as string).replace(`${name}:`, `${next}:`);
  }
  return checked(tree, namesOf(tree));
}

const reindent = (lines: readonly string[], by: number): string[] =>
  lines.map((l) => (l.trim() === "" ? l : by >= 0 ? `${pad(by)}${l}` : l.slice(Math.min(-by, indentOf(l)))));

const shifted = (step: Step, by: number): Step => ({
  kind: "step",
  lead: reindent(step.lead, by),
  body: reindent(step.body, by),
});

/** takeOut removes a step from where it is; a parallel block left with one step is that step, written at the list's own indent. */
function takeOut(tree: Tree, found: Found): Step {
  found.holder.splice(found.at, 1);
  const { block } = found;
  if (block === null) {
    return found.step;
  }
  const by = tree.indent - indentOf(found.step.body[0] as string);
  if (block.items.length === 1) {
    const only = shifted(block.items[0] as Step, by);
    tree.items.splice(tree.items.indexOf(block), 1, { ...only, lead: [...block.lead, ...only.lead] });
  }
  return shifted(found.step, by);
}

/** removeStep takes a step out of the file, and out of what every other step waits for. */
export function removeStep(text: string, name: string): string | null {
  const tree = treeOf(text);
  const found = tree === null ? null : find(tree, name);
  if (tree === null || found === null) {
    return null;
  }
  takeOut(tree, found);
  retarget(tree, name, null);
  return checked(tree, namesOf(tree));
}

type NewStep = {
  readonly name: string;
  readonly image: string;
  /** The container to run in instead of an image. */
  readonly container?: string;
  readonly run: string;
  /** For a file that names its steps as a mapping: what the new step waits for. */
  readonly needs: readonly string[];
};

/** The place in the list before the item that holds `before`, or the end. */
function placeOf(tree: Tree, before: string | null): number {
  const at = tree.items.findIndex((i) =>
    (i.kind === "step" ? [i] : i.items).some((s) => nameOf(s, tree.list) === before),
  );
  return at === -1 ? tree.items.length : at;
}

/** addStep adds a command step before the item that holds a named step, or at the end. */
export function addStep(text: string, step: NewStep, before: string | null): string | null {
  const tree = treeOf(text);
  if (tree === null) {
    return null;
  }
  const at = pad(tree.indent);
  const key = pad(tree.indent + 2);
  const keys = [
    ...(step.image === "" ? [] : [`${key}image: ${written(step.image)}`]),
    ...(step.container === undefined || step.container === "" ? [] : [`${key}container: ${written(step.container)}`]),
    `${key}run: ${written(step.run)}`,
  ];
  const body = tree.list
    ? [`${at}- name: ${step.name}`, ...keys]
    : [`${at}${step.name}:`, ...keys, ...(step.needs.length === 0 ? [] : [`${key}needs: [${step.needs.join(", ")}]`])];
  const names = namesOf(tree);
  tree.items.splice(placeOf(tree, before), 0, { kind: "step", lead: [], body });
  return checked(tree, [...names, step.name]);
}

/** moveBefore moves a step, with its comments, to stand alone before the item that holds another step, or at the end. */
export function moveBefore(text: string, name: string, before: string | null): string | null {
  const tree = treeOf(text);
  const found = tree === null || !tree.list ? null : find(tree, name);
  if (tree === null || found === null || name === before) {
    return null;
  }
  const names = namesOf(tree);
  const step = takeOut(tree, found);
  tree.items.splice(placeOf(tree, before), 0, step);
  return checked(tree, names);
}

/** moveTogether moves a step to run together with another: into its parallel block, or into a new one with it. */
export function moveTogether(text: string, name: string, other: string): string | null {
  const tree = treeOf(text);
  const found = tree === null || !tree.list ? null : find(tree, name);
  if (tree === null || found === null || name === other) {
    return null;
  }
  const names = namesOf(tree);
  if (found.block !== null && find(tree, other)?.block === found.block) {
    return null;
  }
  const step = takeOut(tree, found);
  const target = find(tree, other);
  if (target === null) {
    return null;
  }
  if (target.block !== null) {
    const by = indentOf(target.step.body[0] as string) - tree.indent;
    target.block.items.push(shifted(step, by));
  } else {
    const first = shifted({ ...target.step, lead: [] }, 4);
    target.holder.splice(target.at, 1, {
      kind: "parallel",
      lead: target.step.lead,
      header: [`${pad(tree.indent)}- parallel:`],
      items: [first, shifted(step, 4)],
    });
  }
  return checked(tree, names);
}

/** moveBy moves a step one place up or down, the way the keyboard does: within its parallel block, out of it at its edge, or past the
 * next item of the list. */
export function moveBy(text: string, name: string, delta: -1 | 1): string | null {
  const tree = treeOf(text);
  const found = tree === null || !tree.list ? null : find(tree, name);
  if (tree === null || found === null) {
    return null;
  }
  const names = namesOf(tree);
  const next = found.at + delta;
  if (next >= 0 && next < found.holder.length) {
    const [taken] = found.holder.splice(found.at, 1);
    found.holder.splice(next, 0, taken as Item & Step);
    return checked(tree, names);
  }
  if (found.block === null) {
    return null;
  }
  const at = tree.items.indexOf(found.block);
  const step = takeOut(tree, found);
  tree.items.splice(delta < 0 ? at : at + 1, 0, step);
  return checked(tree, names);
}
