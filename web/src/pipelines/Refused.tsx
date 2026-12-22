import type { ReactNode } from "react";
import type { ApiError } from "../api/http.ts";
import { ErrorState } from "../kit/ErrorState.tsx";

/** Refused says in plain words why a read did not come: a thing that is not there, a role that may not read it (named by the
 * permission it lacks), or the server's own words for anything else. what names the thing, as in "This pipeline". */
export function Refused({
  error,
  what,
  permission,
  action,
}: {
  readonly error: ApiError;
  readonly what: string;
  readonly permission: string;
  readonly action?: ReactNode;
}) {
  const wording =
    error.kind === "not_found"
      ? {
          title: `${what} was not found`,
          advice: "It is not there, or its name is wrong, or it is not one you may see.",
        }
      : error.kind === "forbidden"
        ? {
            title: "Your role does not let you read this",
            advice: `Reading this needs the ${permission} permission. Ask an Owner to give you a role that has it.`,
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
