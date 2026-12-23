// Saving from a page: one commit through the server's commit operation, the reads that tell whether someone else got there first,
// and the words for a commit that was not made.
import { csrf, memberCall } from "../access/operatorCall.ts";
import type { Schemas } from "../api/contract.gen.ts";
import { ApiError } from "../api/http.ts";

export type NewCommit = Schemas["GitNewCommit"];
export type Made = Schemas["GitCommitMade"];

/** A file as a branch holds it now. */
export type Held = { readonly content: string; readonly blob: string; readonly commit: string };

/** What a page needs of one repository to save into it. */
export type Saving = {
  readonly repository: string;
  /** Makes the commit. The same request sent again answers with the commit the first one made. */
  readonly commit: (body: NewCommit) => Promise<Made>;
  /** The file at a ref, or null when it is not there. */
  readonly read: (ref: string, path: string) => Promise<Held | null>;
  /** The commit a branch is at, or undefined when the repository has no such branch (as when it is empty). */
  readonly head: (branch: string) => Promise<string | undefined>;
};

export function serverSaving(organization: string, repository: string): Saving {
  const path = { organization, repository };
  return {
    repository,
    commit: async (body) => (await memberCall("gitCommitFiles", { path, headers: csrf, body })).data,
    read: async (ref, file) => {
      try {
        const { data } = await memberCall("gitGetBlob", { path, query: { ref, path: file } });
        return { content: data.content ?? "", blob: data.id, commit: data.commit };
      } catch (err) {
        if (err instanceof ApiError && err.kind === "not_found") {
          return null;
        }
        throw err;
      }
    },
    head: async (branch) => {
      const { data } = await memberCall("gitListRefs", { path, query: { kind: "branch", q: branch, limit: 100 } });
      return data.items.find((r) => r.name === branch)?.tip.id;
    },
  };
}

/** Whether the commit was refused because a file it changes is no longer the one that was read. */
export function isConflict(err: unknown): boolean {
  return err instanceof ApiError && err.status === 409 && err.violations.some((v) => v.pointer.startsWith("/changes"));
}

type Words = { readonly title: string; readonly advice: string };

/** commitWords says in plain words why nothing was saved, or why it is not known whether it was. */
export function commitWords(error: ApiError, onBranch: boolean): Words | undefined {
  if (error.status === null) {
    return {
      title: "No answer from the server",
      advice:
        "It is not known whether the commit was made. Your text is kept here. Press the button again when you are connected: the same request makes one commit only.",
    };
  }
  if (error.status === 404) {
    return {
      title: "You may not save to this repository",
      advice:
        "Saving is a push, and today only Owners may push. Copy or download the file and ask an Owner to commit it. A repository that was deleted answers the same way.",
    };
  }
  if (error.status === 409) {
    return { title: "Nothing was saved", advice: "Your text is kept here. The server says why:" };
  }
  if (error.status === 422) {
    const other = onBranch ? " If the branch is protected, save on a new branch with a pull request instead." : "";
    return {
      title: "The server refused the commit",
      advice: `Nothing was saved, and your text is kept here.${other} The server says why:`,
    };
  }
  if (error.status === 503) {
    return { title: "The server could not finish", advice: "Your text is kept here. The server says:" };
  }
  return;
}

/** mark is a short name for a text (FNV-1a): not a proof of anything, only the same for the same text. */
export function mark(text: string): string {
  let hash = 0x811c9dc5;
  for (let i = 0; i < text.length; i += 1) {
    hash = Math.imul(hash ^ text.charCodeAt(i), 0x01000193) >>> 0;
  }
  return hash.toString(16).padStart(8, "0");
}
