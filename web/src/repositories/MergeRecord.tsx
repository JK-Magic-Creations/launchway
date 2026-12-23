import { Card } from "../kit/Card.tsx";
import { Time } from "../kit/Time.tsx";

/** MergeRecord is how a pull request was merged: the way, the commit, by whom and when. */
export function MergeRecord({
  method,
  commit,
  by,
  at,
  me,
}: {
  readonly method: string | undefined;
  readonly commit: string | undefined;
  readonly by: string | undefined;
  readonly at: string | undefined;
  readonly me: string | null;
}) {
  return (
    <Card title="Merged">
      <p>
        {method === undefined ? "Merged" : `Merged by ${method}`}
        {commit === undefined ? null : (
          <>
            {" "}
            as <code>{commit.slice(0, 10)}</code>
          </>
        )}
        {by === undefined ? "" : `, by ${by === me ? "you" : "another person"}`}{" "}
        {at === undefined ? null : <Time at={at} relative={true} />}
      </p>
    </Card>
  );
}
