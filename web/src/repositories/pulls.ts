// The pull requests of one repository through the server's own operations.
import { asSession, csrf, memberCall } from "../access/operatorCall.ts";
import type { Schemas } from "../api/contract.gen.ts";
import { exchange } from "../api/http.ts";
import type { Mergeability, MergeMade, MergeRequest } from "./merge.ts";

type Pull = Schemas["GitPull"];
export type PullSummary = Schemas["GitPullSummary"];
export type PullChanges = Schemas["GitPullChanges"];
export type PullThread = Schemas["GitPullThread"];
export type PullComment = Schemas["GitPullComment"];
export type PullReview = Schemas["GitPullReview"];
export type PullStanding = Schemas["GitPullReviewStanding"];
export type Verdict = Schemas["GitNewPullReview"]["verdict"];

/** The first page of a list, and whether the server holds more. */
type Read<T> = { readonly items: readonly T[]; readonly more: boolean };

/** Which pull requests a list asks for: a state, or those one person opened. The server reads each through its own index. */
export type PullQuery = { readonly state?: "open" | "merged" | "closed"; readonly author?: string };

/** A pull request as read, with the ETag that names that version of it. */
export type VersionedPull = { readonly pull: Pull; readonly etag: string };

export type Pulls = {
  readonly repository: string;
  readonly list: (
    query: PullQuery,
    cursor: string | undefined,
    signal: AbortSignal,
  ) => Promise<{ readonly items: readonly PullSummary[]; readonly next: string | undefined }>;
  readonly read: (number: string, signal: AbortSignal) => Promise<VersionedPull>;
  readonly changes: (number: string, signal: AbortSignal) => Promise<PullChanges>;
  readonly patch: (number: string, path: string, signal: AbortSignal) => Promise<Schemas["GitPatch"]>;
  /** Opens a pull request. The same key with the same request opens one only. */
  readonly open: (body: Schemas["GitNewPull"], key: string) => Promise<Pull>;
  readonly change: (number: number, body: Schemas["GitPullChange"], etag: string) => Promise<void>;
  readonly close: (number: number, etag: string) => Promise<void>;
  readonly reopen: (number: number, etag: string) => Promise<void>;
  /** What the reviewers say now, who is asked, and what the rule of approvals asks of them. */
  readonly standing: (number: string, signal: AbortSignal) => Promise<PullStanding>;
  readonly reviews: (number: string, signal: AbortSignal) => Promise<Read<PullReview>>;
  readonly threads: (number: string, signal: AbortSignal) => Promise<Read<PullThread>>;
  readonly review: (number: string, body: Schemas["GitNewPullReview"], key: string) => Promise<void>;
  readonly comment: (number: string, body: Schemas["GitNewPullThread"], key: string) => Promise<void>;
  readonly reply: (number: string, thread: string, body: string, key: string) => Promise<void>;
  readonly resolve: (number: string, thread: string, resolved: boolean) => Promise<void>;
  readonly editComment: (number: string, thread: string, comment: string, body: string) => Promise<void>;
  readonly deleteComment: (number: string, thread: string, comment: string) => Promise<void>;
  /** Makes one commit of the suggestions of the comments, on the source branch, or nothing. */
  readonly apply: (number: string, comments: readonly string[], head: string) => Promise<void>;
  readonly viewed: (number: string, mark: Schemas["GitPullViewedMark"]) => Promise<void>;
  readonly mergeability: (number: string, signal: AbortSignal) => Promise<Mergeability>;
  /** Merges the head that was read; the server refuses when the branch has moved. */
  readonly merge: (number: string, request: MergeRequest) => Promise<MergeMade>;
};

/** The most pages of threads or of reviews read for one screen. */
const mostPages = 5;

/** pagesOf reads a list's pages one after another, as far as the most that are read. */
async function pagesOf<T>(
  page: (cursor: {
    readonly cursor?: string;
  }) => Promise<{ readonly items: readonly T[]; readonly next_cursor?: string }>,
): Promise<Read<T>> {
  const items: T[] = [];
  let next: string | undefined;
  for (let n = 0; n < mostPages; n++) {
    const got = await page(next === undefined ? {} : { cursor: next });
    items.push(...got.items);
    next = got.next_cursor;
    if (next === undefined) {
      break;
    }
  }
  return { items, more: next !== undefined };
}

export function serverPulls(organization: string, repository: string): Pulls {
  const path = { organization, repository };
  const at = (number: number | string) => ({ ...path, number: String(number) });
  const versioned = (etag: string) => ({ ...csrf, "If-Match": etag });
  const keyed = (key: string) => ({ ...csrf, "Idempotency-Key": key });
  const inThread = (number: string, thread: string) => ({ ...at(number), thread });
  return {
    repository,
    list: async (query, cursor, signal) => {
      const { data } = await memberCall(
        "gitListPullRequests",
        { path, query: { ...query, limit: 30, ...(cursor === undefined ? {} : { cursor }) } },
        signal,
      );
      return { items: data.items, next: data.next_cursor };
    },
    read: (number, signal) =>
      asSession(
        "member",
        true,
        async () => {
          const answer = await exchange("gitGetPullRequest", { path: at(number) }, signal);
          if (answer.problem !== null) {
            throw answer.problem;
          }
          return {
            // The server answers the operation with its contract's document.
            pull: JSON.parse(answer.text) as Pull,
            etag: answer.headers.find(([name]) => name === "etag")?.[1] ?? "",
          };
        },
        signal,
      ),
    changes: async (number, signal) => (await memberCall("gitGetPullFiles", { path: at(number) }, signal)).data,
    patch: async (number, file, signal) =>
      (await memberCall("gitGetPullDiff", { path: at(number), query: { path: file } }, signal)).data,
    open: async (body, key) =>
      (await memberCall("gitOpenPullRequest", { path, headers: { ...csrf, "Idempotency-Key": key }, body })).data,
    change: async (number, body, etag) => {
      await memberCall("gitUpdatePullRequest", { path: at(number), headers: versioned(etag), body });
    },
    close: async (number, etag) => {
      await memberCall("gitClosePullRequest", { path: at(number), headers: versioned(etag), body: {} });
    },
    reopen: async (number, etag) => {
      await memberCall("gitReopenPullRequest", { path: at(number), headers: versioned(etag), body: {} });
    },
    standing: async (number, signal) =>
      (await memberCall("gitGetPullReviewStanding", { path: at(number) }, signal)).data,
    reviews: (number, signal) =>
      pagesOf(async (cursor) => {
        const query = { limit: 50, ...cursor };
        return (await memberCall("gitListPullReviews", { path: at(number), query }, signal)).data;
      }),
    threads: (number, signal) =>
      pagesOf(async (cursor) => {
        const query = { limit: 20, ...cursor };
        return (await memberCall("gitListPullThreads", { path: at(number), query }, signal)).data;
      }),
    review: async (number, body, key) => {
      await memberCall("gitReviewPullRequest", { path: at(number), headers: keyed(key), body });
    },
    comment: async (number, body, key) => {
      await memberCall("gitStartPullThread", { path: at(number), headers: keyed(key), body });
    },
    reply: async (number, thread, body, key) => {
      await memberCall("gitReplyPullThread", { path: inThread(number, thread), headers: keyed(key), body: { body } });
    },
    resolve: async (number, thread, resolved) => {
      await memberCall("gitResolvePullThread", { path: inThread(number, thread), headers: csrf, body: { resolved } });
    },
    editComment: async (number, thread, comment, body) => {
      const path = { ...inThread(number, thread), comment };
      await memberCall("gitEditPullComment", { path, headers: csrf, body: { body } });
    },
    deleteComment: async (number, thread, comment) => {
      await memberCall("gitDeletePullComment", { path: { ...inThread(number, thread), comment }, headers: csrf });
    },
    apply: async (number, comments, head) => {
      const body = { head, comments: [...comments] };
      await memberCall("gitApplyPullSuggestions", { path: at(number), headers: csrf, body });
    },
    viewed: async (number, mark) => {
      await memberCall("gitMarkPullFileViewed", { path: at(number), headers: csrf, body: mark });
    },
    mergeability: async (number, signal) =>
      (await memberCall("gitGetPullMergeability", { path: at(number) }, signal)).data,
    merge: async (number, request) =>
      (await memberCall("gitMergePullRequest", { path: at(number), headers: csrf, body: request })).data,
  };
}

/** The word and the weight of where a pull request is in its life. */
export function pullState(p: { readonly state: Pull["state"]; readonly draft: boolean }): {
  readonly words: string;
  readonly tone: "ok" | "warn" | "neutral" | "info";
} {
  if (p.state === "open") {
    return p.draft ? { words: "Draft", tone: "neutral" } : { words: "Open", tone: "ok" };
  }
  if (p.state === "queued") {
    return { words: "In the merge queue", tone: "warn" };
  }
  return p.state === "merged" ? { words: "Merged", tone: "info" } : { words: "Closed", tone: "neutral" };
}

const kinds: Readonly<Record<string, string>> = { agent: "an agent", service: "a service", system: "the system" };

/** openedBy says who opened it as far as the server tells: the reader, or the kind of principal, never a name it does not give. */
export function openedBy(p: { readonly author: string; readonly author_kind: string }, me: string | null): string {
  return p.author === me ? "you" : (kinds[p.author_kind] ?? "another person");
}
