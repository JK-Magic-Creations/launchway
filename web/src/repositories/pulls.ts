// The pull requests of one repository through the server's own operations.
import { asSession, csrf, memberCall } from "../access/operatorCall.ts";
import type { Schemas } from "../api/contract.gen.ts";
import { exchange } from "../api/http.ts";

type Pull = Schemas["GitPull"];
export type PullSummary = Schemas["GitPullSummary"];
export type PullChanges = Schemas["GitPullChanges"];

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
};

export function serverPulls(organization: string, repository: string): Pulls {
  const path = { organization, repository };
  const at = (number: number | string) => ({ ...path, number: String(number) });
  const versioned = (etag: string) => ({ ...csrf, "If-Match": etag });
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
