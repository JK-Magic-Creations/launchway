import type { ReactNode } from "react";
import { Failure, type Wording } from "../access/Failure.tsx";
import { Button } from "../kit/Button.tsx";
import { FocusHere } from "../kit/FocusHere.tsx";

/** What a change of a repository says for the refusals whose kind would mislead. */
const changeWording: Wording = {
  precondition_failed: {
    title: "The repository was changed meanwhile",
    advice:
      "Someone else changed it since this page read it. Nothing was changed. Load the page again, then try once more.",
  },
  already_exists: {
    title: "A repository already has this name",
    advice: "Choose another name. A name that a renamed repository had stays taken until it is released.",
  },
  organization_suspended: {
    title: "The Organization is suspended",
    advice: "Nothing can be changed until the operator of the installation lifts the suspension.",
  },
};

/** Why a change did not happen, with the focus on it. */
export function Refused({ error }: { readonly error: unknown }) {
  return error === null ? null : (
    <FocusHere>
      <Failure error={error} wording={changeWording} />
    </FocusHere>
  );
}

/** Confirm asks before something that is not easily taken back, in the place where it was asked for. */
export function Confirm({
  question,
  children,
  yes,
  busy,
  disabled = false,
  onYes,
  onNo,
}: {
  readonly question: string;
  readonly children: ReactNode;
  readonly yes: string;
  readonly busy: boolean;
  readonly disabled?: boolean;
  readonly onYes: () => void;
  readonly onNo: () => void;
}) {
  return (
    <fieldset className="confirm quiet">
      <legend>{question}</legend>
      {children}
      <div className="actions">
        <Button kind="danger" onClick={onYes} busy={busy} disabled={disabled}>
          {yes}
        </Button>
        <Button onClick={onNo}>Cancel</Button>
      </div>
    </fieldset>
  );
}
