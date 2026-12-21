import type { ReactNode } from "react";
import type { ApiError } from "../api/http.ts";
import { ErrorState } from "../kit/ErrorState.tsx";

/** Failed says in plain words why a read of a repository did not come: a thing that is not there, a role that may not read, or the
 * server's own words for anything else. what names the thing, as in "This file". */
export function Failed({
  error,
  what,
  action,
}: {
  readonly error: ApiError;
  readonly what: string;
  readonly action?: ReactNode;
}) {
  const wording =
    error.kind === "not_found"
      ? {
          title: `${what} was not found`,
          advice: "It is not there, or the name or the ref is wrong, or it is not one you may read.",
        }
      : error.kind === "forbidden"
        ? {
            title: "Your role does not let you read this",
            advice: "Reading code needs the git.read permission. Ask an Owner to give you a role that has it.",
          }
        : undefined;
  return (
    <ErrorState
      error={error}
      {...(action === undefined ? {} : { action })}
      {...(wording === undefined ? {} : { wording })}
    />
  );
}
