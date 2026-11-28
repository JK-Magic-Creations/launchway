// What the history and input pages add to the types of src/api.ts, kept here so that file does not grow.
import type { RunInput } from "./triggers";

/** The fields an input step asks and what it does when nobody answers in time. */
export interface AskForm { fields: RunInput[]; on_timeout?: "fail" | "default" }

declare module "./api" {
  interface RunDetail {
    /** The Flight is kept: pruning never removes it. */
    kept?: boolean;
  }
  interface StepView {
    /** An input step (kind "input"): what it asks. */
    ask?: AskForm;
  }
  interface Approval {
    /** "input" for an input step waiting for answers (ask holds its fields); absent for an approval. */
    kind?: "input";
    ask?: AskForm;
  }
}
