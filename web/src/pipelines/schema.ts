// What a step's module publishes about its options: which fields it has, how each is typed, and which are the main ones. The page
// draws the panel from this and nothing else, so a module that adds a kind or an option needs no change to the page. The sample below
// stands in for what modules will publish (see the proposal's "Pipelines" section).
import type { OptionValue, StepKind } from "./definition.ts";

export type OptionField = {
  readonly key: string;
  readonly label: string;
  readonly type: "text" | "code" | "number" | "choice" | "toggle";
  readonly choices?: readonly string[];
  readonly unit?: string;
  /** One line, shown only where the field needs it. */
  readonly help?: string;
  /** Shown at once; the others are behind "More options". */
  readonly main: boolean;
};

type KindSchema = {
  readonly kind: StepKind;
  readonly title: string;
  readonly defaultName: string;
  readonly defaults: Readonly<Record<string, OptionValue>>;
  readonly fields: readonly OptionField[];
};

const f = (
  key: string,
  label: string,
  type: OptionField["type"],
  main: boolean,
  extra: Partial<OptionField> = {},
): OptionField => ({
  key,
  label,
  type,
  main,
  ...extra,
});

export const schemas: Readonly<Record<StepKind, KindSchema>> = {
  run: {
    kind: "run",
    title: "Run a command",
    defaultName: "run a command",
    defaults: { command: "make" },
    fields: [
      f("command", "Command", "code", true),
      f("image", "Image", "text", true),
      f("shell", "Shell", "choice", false, { choices: ["sh", "bash"] }),
    ],
  },
  test: {
    kind: "test",
    title: "Test",
    defaultName: "test",
    defaults: { command: "make test", coverage: 80 },
    fields: [
      f("command", "Command", "code", true),
      f("image", "Image", "text", true),
      f("coverage", "Coverage at least", "number", true, { unit: "%", help: "The step fails below this." }),
      f("timeout", "Time limit", "number", false, { unit: "minutes" }),
    ],
  },
  build: {
    kind: "build",
    title: "Build an image",
    defaultName: "build image",
    defaults: { image: "app" },
    fields: [
      f("image", "Image name", "text", true),
      f("context", "Folder", "text", false),
      f("platforms", "Platforms", "choice", false, { choices: ["linux/amd64", "linux/amd64 and linux/arm64"] }),
    ],
  },
  scan: {
    kind: "scan",
    title: "Scan",
    defaultName: "scan image",
    defaults: { target: "image", fail_on: "high" },
    fields: [
      f("target", "What to scan", "choice", true, { choices: ["image", "source", "dependencies"] }),
      f("fail_on", "Fail on", "choice", true, {
        choices: ["critical", "high", "medium"],
        help: "Findings at or above this fail the step.",
      }),
    ],
  },
  deploy: {
    kind: "deploy",
    title: "Deploy",
    defaultName: "deploy",
    defaults: { environment: "development" },
    fields: [
      f("environment", "Where", "choice", true, { choices: ["development", "production"] }),
      f("app", "Application", "text", true),
      f("secret", "Secret it is given", "text", false),
    ],
  },
  approval: {
    kind: "approval",
    title: "Wait for approval",
    defaultName: "approval",
    defaults: { approvers: "owners" },
    fields: [
      f("approvers", "Who may approve", "text", true),
      f("timeout", "Give up after", "number", false, { unit: "hours" }),
    ],
  },
  call: {
    kind: "call",
    title: "Call a pipeline",
    defaultName: "call a pipeline",
    defaults: { pipeline: "" },
    fields: [f("pipeline", "Pipeline", "text", true)],
  },
};

export function fieldOf(kind: StepKind, key: string): OptionField | undefined {
  return schemas[kind].fields.find((x) => x.key === key);
}
