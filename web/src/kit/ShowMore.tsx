import type { ApiError } from "../api/http.ts";
import { Button } from "./Button.tsx";
import { ErrorState } from "./ErrorState.tsx";

/** ShowMore reads the next page of a list, when the server says there is one, and shows why it could not. It says how many are
 * shown so far, so a person knows where they are without counting. A list in an order of its own names its next page: the
 * label of the button ("Show older"), and the words of what comes after ("older ones"). */
export function ShowMore({
  shown,
  more,
  reading,
  failed,
  onMore,
  label = "Show more",
  after = "more",
}: {
  readonly shown: number;
  readonly more: boolean;
  readonly reading: boolean;
  readonly failed: ApiError | null;
  readonly onMore: () => void;
  readonly label?: string;
  readonly after?: string;
}) {
  return (
    <div className="actions">
      <p className="muted">{more ? `${shown} shown, and ${after} after them.` : `${shown} shown: the whole list.`}</p>
      {more ? (
        <Button onClick={onMore} busy={reading}>
          {label}
        </Button>
      ) : null}
      {failed === null ? null : <ErrorState error={failed} />}
    </div>
  );
}
