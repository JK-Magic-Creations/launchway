/** What the branch bar shows of one branch. Everything on a repository page follows the branch picked, so the Code page draws this
 * as a bar under its tabs and the Branches page draws the same cells in each row. */
export type Check = { readonly words: string; readonly tone: "neutral" | "ok" | "info" | "warn" | "bad" };

export type BranchView = {
  readonly name: string;
  /** The result of each pipeline's newest run on this branch; a repository may have several pipelines. */
  readonly pipelines: readonly (Check & { readonly pipeline: string })[];
  /** The scan of this branch: pills such as "1 high", and a line such as "fixes 1 high from main"; null when it was not scanned. */
  readonly security: { readonly pills: readonly Check[]; readonly line: string } | null;
  /** Tests and coverage; null when no run reported them. */
  readonly tests: {
    readonly coverage: string;
    readonly coverageCheck: Check;
    readonly line: string;
  } | null;
  /** Where this branch's build is live, and how far behind it is. */
  readonly live: { readonly environment: string; readonly check: Check; readonly line: string } | null;
  /** The pull requests into or from this branch. */
  readonly pulls: { readonly title: string; readonly line: string } | null;
};
