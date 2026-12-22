import type { CodeSource } from "./source.ts";

/** isBranch says whether a ref names a branch: nothing can be committed to a tag or a commit. No ref is the default branch. */
export async function isBranch(source: CodeSource, ref: string | undefined, signal: AbortSignal): Promise<boolean> {
  if (ref === undefined) {
    return true;
  }
  const found = await source.refs({ kind: "branch", q: ref, limit: 100 }, undefined, signal);
  return found.items.some((r) => r.name === ref);
}
