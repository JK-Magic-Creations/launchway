// The definition of a pipeline as the page understands it: a small typed model read from the file's text. The file lives in Git
// and wins: the model is only a reading of it, and every edit goes back into the file's text (edit.ts), keeping its comments.
import { isMap, isSeq, LineCounter, parseDocument } from "yaml";

const stepKinds = ["run", "test", "build", "scan", "deploy", "approval", "call"] as const;
export type StepKind = (typeof stepKinds)[number];

export type OptionValue = string | number | boolean;

export type Step = {
  readonly name: string;
  readonly kind: StepKind;
  /** The options of the step, other than its name, kind, condition and origin: what its module asks for. */
  readonly options: Readonly<Record<string, OptionValue>>;
  /** "only on main": the condition, in the words of the file. */
  readonly when: string | null;
  /** The line the file says the step is for, which the picture draws in a Name of its own (it is the file author's text). */
  readonly description?: string;
  /** The step comes from the project, not from this file's author: it cannot be removed here. */
  readonly fromProject: boolean;
};

/** One place in the pipeline: the step at a position of the list, or inside a "together" block at that position. */
export type StepRef = { readonly block: number; readonly sub?: number };

export type Block =
  | { readonly together: false; readonly steps: readonly [Step] }
  | { readonly together: true; readonly steps: readonly Step[] };

export type Definition = {
  readonly name: string;
  readonly starts: readonly string[];
  readonly blocks: readonly Block[];
};

/** Where in the file something is, in lines counted from one. */
export type Span = { readonly start: number; readonly end: number };

/** A problem with the file, and the line it is on (0 when the file as a whole has it). */
export type Located = { readonly line: number; readonly message: string };

type Parsed =
  | {
      readonly ok: true;
      readonly definition: Definition;
      /** The lines of each step. */
      readonly spans: readonly { readonly ref: StepRef; readonly span: Span }[];
    }
  | { readonly ok: false; readonly errors: readonly string[]; readonly located: readonly Located[] };

const reserved = new Set(["name", "kind", "when", "from"]);

function isRecord(v: unknown): v is Record<string, unknown> {
  return typeof v === "object" && v !== null && !Array.isArray(v);
}

function isKind(v: unknown): v is StepKind {
  return typeof v === "string" && (stepKinds as readonly string[]).includes(v);
}

function stepOf(v: unknown, where: string, errors: string[]): Step | null {
  if (!isRecord(v)) {
    errors.push(`${where} is not a step`);
    return null;
  }
  if (!isKind(v.kind)) {
    errors.push(`${where} has no known kind (one of ${stepKinds.join(", ")})`);
    return null;
  }
  const options: Record<string, OptionValue> = {};
  for (const [key, value] of Object.entries(v)) {
    if (!reserved.has(key) && (typeof value === "string" || typeof value === "number" || typeof value === "boolean")) {
      options[key] = value;
    }
  }
  return {
    name: typeof v.name === "string" ? v.name : v.kind,
    kind: v.kind,
    options,
    when: typeof v.when === "string" ? v.when : null,
    fromProject: v.from === "project",
  };
}

function blockOf(v: unknown, i: number, errors: string[]): Block | null {
  if (isRecord(v) && Array.isArray(v.together)) {
    const steps = v.together
      .map((s, j) => stepOf(s, `step ${i + 1}.${j + 1}`, errors))
      .filter((s): s is Step => s !== null);
    return steps.length === 0 ? null : { together: true, steps };
  }
  const step = stepOf(v, `step ${i + 1}`, errors);
  return step === null ? null : { together: false, steps: [step] };
}

function fail(located: readonly Located[]): Parsed {
  return { ok: false, errors: located.map((l) => l.message), located };
}

type Node = { readonly range?: readonly number[] | null };

function spanOf(node: unknown, lc: LineCounter): Span {
  const range = (node as Node | null)?.range;
  if (range === undefined || range === null) {
    return { start: 0, end: 0 };
  }
  const start = lc.linePos(range[0] ?? 0).line;
  return { start, end: Math.max(start, lc.linePos(Math.max(range[0] ?? 0, (range[1] ?? 0) - 1)).line) };
}

/** spansOf finds the lines of each step by reading the document's own positions. */
function spansOf(
  doc: ReturnType<typeof parseDocument>,
  lc: LineCounter,
): { readonly ref: StepRef; readonly span: Span }[] {
  const steps = doc.get("steps", true);
  const out: { ref: StepRef; span: Span }[] = [];
  if (!isSeq(steps)) {
    return out;
  }
  for (const [block, item] of steps.items.entries()) {
    const inner = isMap(item) ? item.get("together", true) : null;
    if (isSeq(inner)) {
      for (const [sub, s] of inner.items.entries()) {
        out.push({ ref: { block, sub }, span: spanOf(s, lc) });
      }
    } else {
      out.push({ ref: { block }, span: spanOf(item, lc) });
    }
  }
  return out;
}

function lineOfStep(doc: ReturnType<typeof parseDocument>, lc: LineCounter, i: number): number {
  const steps = doc.get("steps", true);
  return isSeq(steps) ? spanOf(steps.items[i], lc).start : 0;
}

/** parseDefinition reads the file's text. A file that cannot be read says why and where, in words, and the page keeps showing the
 * last picture it could read. */
export function parseDefinition(text: string): Parsed {
  const lc = new LineCounter();
  const doc = parseDocument(text, { lineCounter: lc });
  if (doc.errors.length > 0) {
    return fail(
      doc.errors.map((e) => ({ line: e.linePos?.[0].line ?? 0, message: e.message.split("\n")[0] ?? e.message })),
    );
  }
  const js: unknown = doc.toJS();
  if (!isRecord(js) || !Array.isArray(js.steps)) {
    return fail([{ line: 0, message: "the file has no list of steps" }]);
  }
  const errors: Located[] = [];
  const blocks: Block[] = [];
  for (const [i, s] of js.steps.entries()) {
    const found: string[] = [];
    const b = blockOf(s, i, found);
    if (b !== null) {
      blocks.push(b);
    }
    errors.push(...found.map((message) => ({ line: lineOfStep(doc, lc, i), message })));
  }
  if (errors.length > 0) {
    return fail(errors);
  }
  const starts = Array.isArray(js.on) ? js.on.filter((o): o is string => typeof o === "string") : [];
  return {
    ok: true,
    definition: { name: typeof js.name === "string" ? js.name : "pipeline", starts, blocks },
    spans: spansOf(doc, lc),
  };
}

/** stepAt finds the step a reference names. */
export function stepAt(definition: Definition, ref: StepRef): Step | undefined {
  const block = definition.blocks[ref.block];
  return block?.steps[ref.sub ?? 0];
}

/** refsOf lists every step's reference, in the order of the picture. */
export function refsOf(definition: Definition): readonly StepRef[] {
  return definition.blocks.flatMap((b, block) =>
    b.together ? b.steps.map((_, sub) => ({ block, sub })) : [{ block }],
  );
}

/** sentenceOf writes the one plain sentence that says what the pipeline does, from its steps. */
export function sentenceOf(definition: Definition): string {
  const parts = definition.blocks.map((b) =>
    b.together ? b.steps.map((s) => s.name).join(" and ") : (b.steps[0]?.name ?? ""),
  );
  const starts =
    definition.starts.length === 0
      ? "When asked"
      : `On ${definition.starts.join(" and ").replace("pull_request", "every pull request").replace("push", "every push")}`;
  return `${starts}: ${parts.join(", then ")}.`;
}
