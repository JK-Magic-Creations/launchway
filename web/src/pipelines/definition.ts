// The definition of a pipeline as the runway draws it. The file lives in Git and wins: the model is only a reading of it (runway.ts),
// and every change goes back into the lines of the file (outline.ts), keeping its comments.
/** The server runs command steps only today; the other kinds are drawn where sample data has them, and refused by the server. */
type StepKind = "run" | "approval" | "scan";

type OptionValue = string | number | boolean;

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
      : `On ${definition.starts
          .join(" and ")
          .replace(/pull[ _]request/, "every pull request")
          .replace("push", "every push")}`;
  return `${starts}: ${parts.join(", then ")}.`;
}
