// A change of a repository is made against the version read: the server refuses one without that version's ETag, and one made
// against a version that someone else has since changed.

import { asSession } from "../access/operatorCall.ts";
import type { Schemas } from "../api/contract.gen.ts";
import { exchange } from "../api/http.ts";

/** A repository as read, with the ETag that names that version of it. */
type Versioned = { readonly repository: Schemas["GitRepository"]; readonly etag: string };

export function readVersion(organization: string, repository: string, signal: AbortSignal): Promise<Versioned> {
  return asSession(
    "member",
    true,
    async () => {
      const answer = await exchange("gitGetRepository", { path: { organization, repository } }, signal);
      if (answer.problem !== null) {
        throw answer.problem;
      }
      return {
        // The server answers the operation with its contract's document.
        repository: JSON.parse(answer.text) as Schemas["GitRepository"],
        etag: answer.headers.find(([name]) => name === "etag")?.[1] ?? "",
      };
    },
    signal,
  );
}
