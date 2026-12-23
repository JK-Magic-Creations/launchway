import type { Schemas } from "../api/contract.gen.ts";
import type { RepositoriesSource } from "./model.ts";

// Read where asked for, by a dynamic import behind the build's own flag: a production build holds none of the sample data.
const sample: RepositoriesSource = {
  repositories: async (signal) => (await import("./sample.ts")).sampleRepositories.repositories(signal),
};

/** repositoriesSource is where the repository pages read what the server has no operation for yet: the sample data on a development
 * build, and nothing in a production build, which then shows only the repository list the server does give. */
export function repositoriesSource(): RepositoriesSource | null {
  return import.meta.env.VITE_SAMPLE_DATA === "1" ? sample : null;
}

/** A page of a list as the server gives it. */
type Paged<T> = { readonly items: readonly T[]; readonly next: string | undefined };

/** CodeSource is what the page of a repository reads on real data: the repository and its code, each read the server's own operation
 * answers, for one Organization and one repository name. The sample data (which has no code to browse) does not implement it. */
export type CodeSource = {
  /** Commits a file given as its bytes to a branch. Sample data has nothing to write. */
  readonly upload?: (branch: string, path: string, data: ArrayBuffer, replace: boolean) => Promise<void>;
  readonly repository: (signal: AbortSignal) => Promise<Schemas["GitRepository"]>;
  /** Branches or tags by name, a page at a time, the ones whose name holds q when it is given. */
  readonly refs: (
    query: { readonly kind: "branch" | "tag"; readonly q?: string; readonly limit?: number },
    cursor: string | undefined,
    signal: AbortSignal,
  ) => Promise<Paged<Schemas["GitRef"]>>;
  /** A directory at a ref ("" is the root; an undefined ref is the default branch). */
  readonly tree: (ref: string | undefined, path: string, signal: AbortSignal) => Promise<Schemas["GitTree"]>;
  readonly blob: (ref: string | undefined, path: string, signal: AbortSignal) => Promise<Schemas["GitBlob"]>;
  readonly commits: (
    query: { readonly ref?: string; readonly path?: string },
    cursor: string | undefined,
    signal: AbortSignal,
  ) => Promise<Paged<Schemas["GitCommitEntry"]>>;
  /** Who last changed each line of a file, from one line on; an answer holds at most as many lines as the server allows. */
  readonly blame: (
    ref: string | undefined,
    path: string,
    from: number,
    signal: AbortSignal,
  ) => Promise<Schemas["GitBlame"]>;
  /** One commit; with path, the patch of that file against its first parent too. */
  readonly commit: (id: string, signal: AbortSignal, path?: string) => Promise<Schemas["GitCommit"]>;
  /** Where the browser downloads a file as the repository holds it. */
  readonly rawAddress: (ref: string, path: string) => string;
  /** What the head has that the base lacks; with path, the patch of that file too. */
  readonly compare: (
    query: { readonly base: string; readonly head: string; readonly path?: string },
    signal: AbortSignal,
  ) => Promise<Schemas["GitCompare"]>;
};
