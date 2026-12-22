import { Failure } from "../access/Failure.tsx";
import { ApiError } from "../api/http.ts";
import { ErrorState } from "../kit/ErrorState.tsx";

/** StartFailed says why a run did not start: for a role that may not, the permission it lacks; for a refusal of the pipeline's state, the
 * server's own words; for anything else, what the kind of failure says. */
export function StartFailed({ error }: { readonly error: unknown }) {
  return error instanceof ApiError && error.kind === "forbidden" ? (
    <ErrorState
      error={error}
      wording={{
        title: "Your role does not let you start a run",
        advice: "Starting a run needs the pipelines.run permission. Ask an Owner to give you a role that has it.",
      }}
    />
  ) : (
    <Failure error={error} />
  );
}
