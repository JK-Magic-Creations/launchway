// What stands between a pull request and its merge, in the server's final shapes. These types give way to the contract's when
// the operations are in it.

export type MergeMethod = "merge" | "squash" | "rebase";

export type Blocker = {
  readonly code: string;
  /** One finished sentence, shown as it is. */
  readonly text: string;
  readonly whose: "author" | "reviewers" | "machine";
};

export type Mergeability = {
  readonly head: string;
  readonly base: string;
  readonly state: "ready" | "waiting" | "blocked" | "checking" | "merged" | "closed";
  /** False also for somebody who may not merge, when the state is ready. */
  readonly can_merge: boolean;
  readonly blockers: readonly Blocker[];
  readonly conflicts: readonly string[];
  readonly conflicts_more: boolean;
  /** Whether results of checks were judged, and the server's sentence about it, which stands beside the button. */
  readonly checks_judged: boolean;
  readonly checks_text: string;
  readonly methods: readonly MergeMethod[];
  readonly default_method: MergeMethod;
};

export type MergeRequest = {
  readonly head: string;
  readonly method: MergeMethod;
  readonly title?: string;
  readonly body?: string;
  readonly delete_branch: boolean;
};

/** What a merge made: the commit, and why the branch was kept when it was to be deleted and was not. */
export type MergeMade = { readonly branch_deleted: boolean; readonly branch_kept?: string };
