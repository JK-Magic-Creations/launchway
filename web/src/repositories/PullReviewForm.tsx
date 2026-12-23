import { useState } from "react";
import { Failure } from "../access/Failure.tsx";
import { useAction } from "../app/useAction.ts";
import { Button } from "../kit/Button.tsx";
import { Card } from "../kit/Card.tsx";
import { FilterTabs } from "../kit/FilterTabs.tsx";
import { FocusHere } from "../kit/FocusHere.tsx";
import { Stack } from "../kit/layout.tsx";
import { TextAreaField } from "../kit/TextAreaField.tsx";
import type { Pulls, Verdict, VersionedPull } from "./pulls.ts";
import { useKey } from "./useKey.ts";

const said: Readonly<Record<Verdict, string>> = {
  comment: "Your comment is in.",
  approve: "Your approval is in.",
  request_changes: "Your request for changes is in.",
};

/** ReviewForm sends a review of the commit on the screen: the server refuses one of a commit that is no longer the head. */
export function ReviewForm({
  pulls,
  held,
  me,
  onChanged,
}: {
  readonly pulls: Pulls;
  readonly held: VersionedPull;
  readonly me: string | null;
  readonly onChanged: (done: string) => void;
}) {
  const { pull } = held;
  const open = pull.state === "open" || pull.state === "queued";
  const [verdict, setVerdict] = useState<Verdict>("comment");
  const [body, setBody] = useState("");
  const action = useAction();
  const wanted = { head: pull.head, verdict: open ? verdict : ("comment" as const), body };
  const key = useKey(wanted);
  // A comment and a request for changes say something; an approval may say nothing.
  const empty = wanted.verdict !== "approve" && body.trim() === "";
  const send = () =>
    action.run(async () => {
      await pulls.review(String(pull.number), wanted, key);
      onChanged(said[wanted.verdict]);
    });
  return (
    <Card title="Your review">
      <Stack gap="tight">
        {open ? (
          <FilterTabs<Verdict>
            label="What your review says"
            value={verdict}
            onChange={setVerdict}
            options={[
              { id: "comment", label: "Comment" },
              { id: "approve", label: "Approve" },
              { id: "request_changes", label: "Ask for changes" },
            ]}
          />
        ) : (
          <p className="muted">It is no longer decided on; a comment is still welcome.</p>
        )}
        {verdict === "approve" && pull.author === me ? (
          <p role="note" className="muted">
            This is your own pull request: your approval may not count.
          </p>
        ) : null}
        <TextAreaField label="What you say" hint="Markdown." value={body} onChange={setBody} rows={4} />
        {action.error === null ? null : (
          <FocusHere>
            <Failure error={action.error} />
          </FocusHere>
        )}
        <div className="actions">
          <Button kind="primary" busy={action.busy} disabled={empty} onClick={() => void send()}>
            Send review
          </Button>
        </div>
      </Stack>
    </Card>
  );
}
