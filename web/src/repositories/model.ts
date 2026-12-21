// The shapes the repository pages read beyond the repository list, which the server gives today (gitListRepositories). Files, commits,
// branch comparisons, pull requests, scan and coverage results and quality gates have no operation yet: see
// the API proposal for Projects and the repository pages. A page reads them only through a RepositoriesSource.
import type { BranchView, Check } from "../kit/branch.ts";

type Commit = { readonly subject: string; readonly author: string; readonly sha: string; readonly at: string };

/** What the server knows of a branch (gitListRefs): its name, the commit it ends at and how far it is from the default branch. The
 * sample page's Branch adds what has no operation yet; the page on real data shows only this. */
export type BranchCore = {
  readonly name: string;
  readonly isDefault: boolean;
  readonly commit: Commit;
  /** Commits the default branch has that this lacks; -1 when the server did not count them. */
  readonly behind: number;
  /** Commits this has that the default branch lacks; -1 when the server did not count them. */
  readonly ahead: number;
  /** The counts stopped at a bound, so they are at least these numbers. */
  readonly bounded?: boolean;
};

export type Branch = BranchCore & {
  readonly view: BranchView;
  readonly mine: boolean;
  readonly stale: boolean;
  readonly findings: boolean;
  /** The number of its pull request, if it has one. */
  readonly pull: number | null;
  /** What a scan of this branch adds or fixes against the default branch, in words. */
  readonly securityChange: Check | null;
};

export type PullState = "ready" | "waiting" | "blocked" | "merged" | "closed";

export type PullRequest = {
  readonly number: number;
  readonly title: string;
  readonly from: string;
  readonly into: string;
  readonly author: string;
  readonly mine: boolean;
  readonly openedAt: string;
  readonly files: number;
  readonly added: number;
  readonly removed: number;
  readonly state: PullState;
  /** Each answer to "can this merge?" as a pill with words. */
  readonly signals: readonly Check[];
  /** What it touches in the software graph. */
  readonly touches: string;
  /** The one thing it waits for. */
  readonly waitsFor: string;
};

type Gate = {
  readonly id: string;
  readonly title: string;
  readonly detail: string;
  readonly met: boolean;
  readonly from: "project" | "repository";
};

type PipelineDefinition = {
  readonly name: string;
  readonly file: string;
  readonly trigger: string;
  readonly latest: Check;
  readonly run: string;
};

type FileEntry = {
  readonly name: string;
  readonly kind: "folder" | "file";
  readonly subject: string;
  readonly when: string;
};

export type Repository = {
  readonly name: string;
  readonly summary: string;
  readonly visibility: "private" | "internal" | "public";
  readonly starred: boolean;
  readonly product: string | null;
  readonly project: { readonly id: string; readonly name: string } | null;
  readonly owner: string;
  readonly mirror: { readonly to: string; readonly state: Check } | null;
  readonly size: string;
  readonly languages: readonly { readonly name: string; readonly percent: number }[];
  readonly pipelines: readonly PipelineDefinition[];
  readonly gates: readonly Gate[];
  readonly files: readonly FileEntry[];
  readonly readme: { readonly title: string; readonly text: string; readonly commands: string };
  readonly clone: { readonly https: string; readonly ssh: string };
  readonly branches: readonly Branch[];
  readonly pulls: readonly PullRequest[];
  readonly latest: Check;
  readonly lastPush: string;
};

export type RepositoriesSource = { readonly repositories: (signal: AbortSignal) => Promise<readonly Repository[]> };
