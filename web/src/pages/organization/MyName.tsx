import { type FormEvent, useId, useState } from "react";
import { Failure } from "../../access/Failure.tsx";
import { memberSession } from "../../access/memberSession.ts";
import { csrf, memberCall } from "../../access/operatorCall.ts";
import { useAction } from "../../app/useAction.ts";
import { Button } from "../../kit/Button.tsx";
import { Notice } from "../../kit/Notice.tsx";
import { TextField } from "../../kit/TextField.tsx";
import { longestMemberName } from "./words.ts";

/** MyName is the name the signed-in person goes by in this Organization, which only they change. */
export function MyName({ name, slug }: { readonly name: string; readonly slug: string }) {
  const heading = useId();
  const [typed, setTyped] = useState(name);
  const [saved, setSaved] = useState(false);
  const action = useAction();
  const next = typed.trim();
  const save = (e: FormEvent) => {
    e.preventDefault();
    void action.run(async (signal) => {
      setSaved(false);
      await memberCall("renameMember", { headers: csrf, body: { name: next } }, signal);
      setSaved(true);
      await memberSession.recheck();
    });
  };
  return (
    <section className="section" aria-labelledby={heading}>
      <h2 id={heading}>Your name</h2>
      {saved ? (
        <Notice tone="ok" onDismiss={() => setSaved(false)} focus={true}>
          Your name is changed.
        </Notice>
      ) : null}
      <form onSubmit={save} noValidate={true}>
        <TextField
          label="Name"
          hint={`What the members of ${slug} call you. Other Organizations do not see it.`}
          value={typed}
          onChange={setTyped}
          maxLength={longestMemberName}
        />
        <div className="actions">
          <Button submit={true} busy={action.busy} disabled={next === "" || next === name}>
            Change your name
          </Button>
        </div>
      </form>
      {action.error === null ? null : <Failure error={action.error} />}
    </section>
  );
}
