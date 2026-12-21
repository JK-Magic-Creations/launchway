import { memberCall } from "../access/operatorCall.ts";
import type { BranchCore } from "./model.ts";
import type { CodeSource } from "./source.ts";
import type { Schemas } from "../api/contract.gen.ts";

/** serverCode reads one repository of an Organization through the server's own operations. */
export function serverCode(organization: string, repository: string): CodeSource {
  const path = { organization, repository };
  return {
    repository: async (signal) => (await memberCall("gitGetRepository", { path }, signal)).data,
    refs: async (query, cursor, signal) => {
      const { data } = await memberCall(
        "gitListRefs",
        {
          path,
          query: {
            kind: query.kind,
            limit: query.limit ?? 50,
            ...(query.q === undefined || query.q === "" ? {} : { q: query.q }),
            ...(cursor === undefined ? {} : { cursor }),
          },
        },
        signal,
      );
      return { items: data.items, next: data.next_cursor };
    },
    tree: async (ref, dir, signal) =>
      (
        await memberCall(
          "gitListTree",
          {
            path,
            query: {
              ...(ref === undefined ? {} : { ref }),
              ...(dir === "" ? {} : { path: dir }),
              last_commits: "true",
            },
          },
          signal,
        )
      ).data,
    blob: async (ref, file, signal) =>
      (await memberCall("gitGetBlob", { path, query: { ...(ref === undefined ? {} : { ref }), path: file } }, signal))
        .data,
    commits: async (query, cursor, signal) => {
      const { data } = await memberCall(
        "gitListCommits",
        {
          path,
          query: {
            limit: 30,
            ...(query.ref === undefined ? {} : { ref: query.ref }),
            ...(query.path === undefined ? {} : { path: query.path }),
            ...(cursor === undefined ? {} : { cursor }),
          },
        },
        signal,
      );
      return { items: data.items, next: data.next_cursor };
    },
    commit: async (id, signal) => (await memberCall("gitGetCommit", { path: { ...path, commit: id } }, signal)).data,
  };
}

/** branchOf is a branch as the one model has it, from what gitListRefs answers. */
export function branchOf(ref: Schemas["GitRef"]): BranchCore {
  return {
    name: ref.name,
    isDefault: ref.is_default,
    commit: { subject: ref.tip.subject, author: ref.tip.author, sha: ref.tip.id, at: ref.tip.authored_at },
    behind: ref.behind,
    ahead: ref.ahead,
    bounded: ref.counts_bounded,
  };
}

/** The address to clone from over HTTPS and over SSH, as this installation's documentation gives them: the server's own address and
 * the Organization and name. The API names no clone address, so a server that serves Git from another address is not described. */
export function cloneAddresses(
  where: { readonly origin: string; readonly hostname: string },
  organization: string,
  name: string,
): { readonly https: string; readonly ssh: string } {
  return {
    https: `${where.origin}/${organization}/${name}.git`,
    ssh: `git@${where.hostname}:${organization}/${name}.git`,
  };
}

const units = ["bytes", "KiB", "MiB", "GiB"] as const;

/** sizeWords writes a size in bytes in the largest unit that keeps it above one. */
export function sizeWords(bytes: number): string {
  let value = bytes;
  let unit = 0;
  while (value >= 1024 && unit < units.length - 1) {
    value /= 1024;
    unit += 1;
  }
  return unit === 0 ? `${bytes} bytes` : `${value.toFixed(value < 10 ? 1 : 0)} ${units[unit]}`;
}

/** shellWord writes a value so that a shell reads it as one word and nothing else: as it is when it holds only letters, digits and
 * . _ / -, else in single quotes with each single quote written '\'' . Every value put into a command shown on the page goes through it. */
export function shellWord(value: string): string {
  return /^[A-Za-z0-9._/-]+$/.test(value) ? value : `'${value.replaceAll("'", "'\\''")}'`;
}

/** What the contract allows as the commit of gitGetCommit (the pattern of that parameter in api/openapi.yaml; a test keeps the two the
 * same). A value that does not match is never sent: the browser would read a dot segment as part of the address. */
export const commitIdPattern = /^[A-Za-z0-9][A-Za-z0-9._/-]{0,199}$/;

/** Characters that change how text is ordered or that cannot be seen: the embedded and isolating direction controls (and the Arabic
 * letter mark), the zero-width and mark characters, the word joiner and the invisible operators, the byte order mark, and the tag
 * characters. A name or a file that holds one can show text in a different order from the one it is stored in, or hide text. */
const hidden = /[\u061C\u200B-\u200F\u202A-\u202E\u2060-\u2064\u2066-\u2069\uFEFF\u{E0000}-\u{E007F}]/u;

/** hasHidden says whether any of the texts holds a hidden or direction-changing character. */
export function hasHidden(...texts: readonly (string | undefined)[]): boolean {
  return texts.some((t) => t !== undefined && hidden.test(t));
}

/** orEmpty is the text of a value the server may leave out: nothing, never the word "undefined". */
export function orEmpty(value: string | undefined): string {
  return value ?? "";
}
