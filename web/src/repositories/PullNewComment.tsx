import { useState } from "react";
import { Failure } from "../access/Failure.tsx";
import { useAction } from "../app/useAction.ts";
import { Button } from "../kit/Button.tsx";
import { FocusHere } from "../kit/FocusHere.tsx";
import { Stack } from "../kit/layout.tsx";
import { TextAreaField } from "../kit/TextAreaField.tsx";
import type { ThreadContext } from "./PullThreadView.tsx";
import { suggestionOf } from "./suggestion.ts";
import { useKey } from "./useKey.ts";

export type Spot = {
  readonly path: string;
  readonly side: "old" | "new";
  readonly line: number;
  /** The line's text, which a suggestion starts from. */
  readonly text: string;
};

/** NewComment starts a thread: on the pull request as a whole, or on a line of the change. */
export function NewComment({
  context,
  spot,
  onClose,
}: {
  readonly context: ThreadContext;
  readonly spot?: Spot;
  readonly onClose?: () => void;
}) {
  const [text, setText] = useState("");
  const action = useAction();
  const body = {
    head: context.head,
    body: text,
    ...(spot === undefined ? {} : { path: spot.path, side: spot.side, line: spot.line }),
  };
  const key = useKey(body);
  const send = () =>
    action.run(async () => {
      await context.pulls.comment(context.number, body, key);
      setText("");
      context.onChanged("Your comment is in.");
    });
  return (
    <Stack gap="tight">
      <TextAreaField
        label={spot === undefined ? "Add to the conversation" : `Comment on line ${spot.line} of ${spot.path}`}
        value={text}
        onChange={setText}
        rows={3}
      />
      {action.error === null ? null : (
        <FocusHere>
          <Failure error={action.error} />
        </FocusHere>
      )}
      <div className="actions">
        <Button kind="primary" busy={action.busy} disabled={text.trim() === ""} onClick={() => void send()}>
          Add comment
        </Button>
        {spot === undefined || spot.side !== "new" ? null : (
          <Button onClick={() => setText(text + suggestionOf(spot.text))}>Suggest a change</Button>
        )}
        {onClose === undefined ? null : <Button onClick={onClose}>Cancel</Button>}
      </div>
    </Stack>
  );
}
