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
}: {
  readonly shown: number;
  readonly more: boolean;
  readonly reading: boolean;
  readonly failed: ApiError | null;
  readonly onMore: () => void;
}) {
  return (
    <div className="actions">
      <p className="muted">{more ? `${shown} shown, and more after them.` : `${shown} shown: the whole list.`}</p>
      {more ? (
        <Button onClick={onMore} busy={reading}>
          Show more
        </Button>
      ) : null}
      {failed === null ? null : <ErrorState error={failed} />}
    </div>
  );
}
