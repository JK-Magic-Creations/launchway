// What stands between a pull request and its merge, as the server answers it.
import type { Schemas } from "../api/contract.gen.ts";

export type Mergeability = Schemas["GitPullMergeability"];
export type MergeRequest = Schemas["GitPullMerge"];
export type MergeMade = Schemas["GitPullMerged"];
export type MergeMethod = Mergeability["default_method"];
export type Blocker = Schemas["GitMergeBlocker"];
