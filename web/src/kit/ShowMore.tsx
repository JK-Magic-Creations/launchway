import type { ApiError } from "../api/http.ts";
import { Button } from "./Button.tsx";
import { ErrorState } from "./ErrorState.tsx";

/** ShowMore reads the next page of a list, when the server says there is one, and shows why it could not. It says how many are
 * shown so far, so a person knows where they are without counting. */
export function ShowMore({
  shown,
  more,
  reading,
  failed,
  onMore,
  what,
}: {
  readonly shown: number;
  readonly more: boolean;
  readonly reading: boolean;
  readonly failed: ApiError | null;
  readonly onMore: () => void;
  /** What the list holds, in the plural: "Organizations". */
  readonly what: string;
}) {
  return (
    <div className="actions">
      <p className="muted">
        {more ? `${shown} ${what} shown, and more after them.` : `All ${shown} ${what} are shown.`}
      </p>
      {more ? (
        <Button onClick={onMore} busy={reading}>
          Show more
        </Button>
      ) : null}
      {failed === null ? null : <ErrorState error={failed} />}
    </div>
  );
}
