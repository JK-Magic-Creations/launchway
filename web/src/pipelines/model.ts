// What the pipeline pages read beyond the list the server gives today (pipelinesListPipelines and pipelinesListFlights): the file's text
// and where it starts from, the steps of a run with their logs, tests and coverage. See the "Pipelines" section of
// the API proposal for Projects and the repository pages.
export type Result = "passed" | "failed" | "running" | "queued" | "waiting" | "canceled";

export type PipelineRow = {
  readonly name: string;
  readonly repository: string;
  readonly file: string;
  readonly project: string | null;
  readonly starts: string | null;
  readonly mine: boolean;
  readonly latest: {
    readonly status: Result;
    readonly number: number;
    readonly at: string;
    /** The id of the run, when the server gave it: its page then opens with one read. */
    readonly id?: string;
  } | null;
  /** The last ten runs, oldest first, so the newest is on the right. */
  readonly strip: readonly { readonly result: Result; readonly seconds: number | null }[];
};

export type StepResult = {
  readonly name: string;
  readonly state: "ok" | "failed" | "skipped" | "running" | "waiting";
  readonly note: string;
  readonly locked: boolean;
  readonly block: number;
  readonly together: boolean;
};

export type RunDetail = {
  readonly pipeline: string;
  readonly number: number;
  readonly status: Result;
  readonly ref: string;
  readonly commit: string;
  readonly subject: string;
  readonly startedBy: string;
  readonly at: string;
  readonly took: string;
  readonly steps: readonly StepResult[];
  readonly why: string | null;
  readonly log: {
    readonly step: string;
    readonly lines: readonly { readonly at: string; readonly text: string; readonly tone: "plain" | "good" | "bad" }[];
  } | null;
  readonly tests: {
    readonly passed: number;
    readonly failed: readonly { readonly name: string; readonly detail: string }[];
  } | null;
  readonly coverage: { readonly percent: number; readonly gate: number; readonly against: string } | null;
  readonly about: readonly { readonly name: string; readonly value: string }[];
};

export type PipelineDetail = { readonly row: PipelineRow; readonly text: string };

export type PipelinesSource = {
  readonly list: (signal: AbortSignal) => Promise<readonly PipelineRow[]>;
  readonly get: (name: string, signal: AbortSignal) => Promise<PipelineDetail | null>;
  /** Keeps the file's new text, in the sample repository of this page only: the server has no operation to write a file yet. */
  readonly save: (name: string, text: string) => void;
  readonly run: (name: string, number: number, signal: AbortSignal) => Promise<RunDetail | null>;
};
