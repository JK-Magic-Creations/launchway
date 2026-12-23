import { csrf, memberCall } from "../access/operatorCall.ts";
import { operations, type Schemas } from "../api/contract.gen.ts";
import { address } from "../api/http.ts";
import type { BranchCore } from "./model.ts";
import type { CodeSource } from "./source.ts";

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
    blame: async (ref, file, from, signal) =>
      (
        await memberCall(
          "gitGetBlame",
          { path, query: { ...(ref === undefined ? {} : { ref }), path: file, from } },
          signal,
        )
      ).data,
    commit: async (id, signal, file) =>
      (
        await memberCall(
          "gitGetCommit",
          { path: { ...path, commit: id }, query: file === undefined ? {} : { path: file } },
          signal,
        )
      ).data,
    upload: async (branch, file, data, replace) => {
      const digest = new Uint8Array(await crypto.subtle.digest("SHA-256", data));
      const hex = Array.from(digest, (b) => b.toString(16).padStart(2, "0")).join("");
      await memberCall("gitUploadFile", {
        path,
        query: { branch, path: file, ...(replace ? { replace: "true" } : {}) },
        headers: { ...csrf, "X-Content-SHA256": hex },
        body: new Uint8Array(data),
      });
    },
    // The browser sends its session cookie to its own origin; nothing that authorizes the download is put in the address.
    rawAddress: (ref, file) => address(operations.gitGetRawFile.path, { path, query: { ref, path: file } }),
    compare: async (query, signal) => (await memberCall("gitCompare", { path, query }, signal)).data,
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
