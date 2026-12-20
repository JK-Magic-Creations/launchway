// Edits to the file's text, made in place: the text is read as a document that keeps its comments and layout, one change is made to
// it, and it is written out again. Nothing here re-serializes the model, so what the author wrote and did not touch stays as written.
import { type Document, isMap, isSeq, parseDocument, type YAMLMap, type YAMLSeq } from "yaml";
import type { OptionValue, StepKind, StepRef } from "./definition.ts";

/** Where a moved or added step goes: as its own step before the block at an index (the length of the list means the end), or
 * together with the block at an index. */
export type Place = { readonly before: number } | { readonly into: number };

function stepsOf(doc: Document): YAMLSeq | null {
  const steps = doc.get("steps", true);
  return isSeq(steps) ? steps : null;
}

function pathOf(ref: StepRef): (string | number)[] {
  return ref.sub === undefined ? ["steps", ref.block] : ["steps", ref.block, "together", ref.sub];
}

/** setOption gives one option of a step a value, or takes it out when the value is undefined. */
export function setOption(text: string, ref: StepRef, key: string, value: OptionValue | undefined): string {
  const doc = parseDocument(text);
  const path = [...pathOf(ref), key];
  if (value === undefined) {
    doc.deleteIn(path);
  } else {
    doc.setIn(path, value);
  }
  return doc.toString({ flowCollectionPadding: false });
}

function takeOut(steps: YAMLSeq, ref: StepRef): unknown {
  if (ref.sub === undefined) {
    return steps.items.splice(ref.block, 1)[0];
  }
  const block = steps.items[ref.block];
  const inner = isMap(block) ? block.get("together", true) : null;
  if (!isSeq(inner)) {
    return undefined;
  }
  const taken = inner.items.splice(ref.sub, 1)[0];
  if (inner.items.length === 1) {
    // A "together" block of one is just that step.
    steps.items[ref.block] = inner.items[0];
  } else if (inner.items.length === 0) {
    steps.items.splice(ref.block, 1);
  }
  return taken;
}

/** The block index after a whole top-level step was taken out of the list: the ones after it moved up by one. */
function shifted(index: number, ref: StepRef): number {
  return ref.sub === undefined && index > ref.block ? index - 1 : index;
}

function put(doc: Document, steps: YAMLSeq, node: unknown, place: Place): void {
  if ("before" in place) {
    steps.items.splice(Math.max(0, Math.min(place.before, steps.items.length)), 0, node);
    return;
  }
  const target = steps.items[place.into];
  const existing = isMap(target) ? target.get("together", true) : null;
  if (isSeq(existing)) {
    existing.items.push(node);
    return;
  }
  const together: YAMLMap = doc.createNode({ together: [] });
  const inner = together.get("together", true);
  if (isSeq(inner)) {
    inner.items.push(target, node);
    steps.items[place.into] = together;
  }
}

/** moveStep moves a step, with its comments, to another place in the list. It changes nothing when the step or place is not there. */
export function moveStep(text: string, from: StepRef, to: Place): string {
  const doc = parseDocument(text);
  const steps = stepsOf(doc);
  if (steps === null || steps.items[from.block] === undefined) {
    return text;
  }
  const node = takeOut(steps, from);
  if (node === undefined) {
    return text;
  }
  const at = "before" in to ? to.before : to.into;
  const adjusted = shifted(at, from);
  put(doc, steps, node, "before" in to ? { before: adjusted } : { into: adjusted });
  return doc.toString({ flowCollectionPadding: false });
}

/** addStep adds a new step of a kind, with its first options, at a place. */
export function addStep(
  text: string,
  step: { readonly name: string; readonly kind: StepKind; readonly options: Readonly<Record<string, OptionValue>> },
  to: Place,
): string {
  const doc = parseDocument(text);
  const steps = stepsOf(doc);
  if (steps === null) {
    return text;
  }
  put(doc, steps, doc.createNode({ name: step.name, kind: step.kind, ...step.options }), to);
  return doc.toString({ flowCollectionPadding: false });
}

/** removeStep takes a step out of the file. */
export function removeStep(text: string, ref: StepRef): string {
  const doc = parseDocument(text);
  const steps = stepsOf(doc);
  if (steps === null) {
    return text;
  }
  takeOut(steps, ref);
  return doc.toString({ flowCollectionPadding: false });
}

/** moveBy moves a step one place up or down, the way the keyboard does: within its "together" block, out of it at its edge, or past
 * the next block. */
export function moveBy(text: string, ref: StepRef, delta: -1 | 1, blocks: number): string {
  if (ref.sub !== undefined) {
    const doc = parseDocument(text);
    const inner = doc.getIn(["steps", ref.block, "together"], true);
    const length = isSeq(inner) ? inner.items.length : 0;
    const next = ref.sub + delta;
    if (next >= 0 && next < length && isSeq(inner)) {
      const [taken] = inner.items.splice(ref.sub, 1);
      inner.items.splice(next, 0, taken);
      return doc.toString({ flowCollectionPadding: false });
    }
    return moveStep(text, ref, { before: delta < 0 ? ref.block : ref.block + 1 });
  }
  const target = ref.block + delta;
  if (target < 0 || target >= blocks) {
    return text;
  }
  return moveStep(text, ref, { before: delta < 0 ? target : target + 1 });
}
