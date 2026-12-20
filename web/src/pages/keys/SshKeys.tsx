import { useCallback, useState } from "react";
import { Failure } from "../../access/Failure.tsx";
import { memberSession } from "../../access/memberSession.ts";
import { csrf, memberCall } from "../../access/operatorCall.ts";
import type { Schemas } from "../../api/contract.gen.ts";
import { ConfirmRemove } from "./ConfirmRemove.tsx";
import { useAction } from "../../app/useAction.ts";
import { useRead } from "../../app/useRead.ts";
import { Button } from "../../kit/Button.tsx";
import { Card } from "../../kit/Card.tsx";
import { EmptyState } from "../../kit/EmptyState.tsx";
import { ErrorState } from "../../kit/ErrorState.tsx";
import { FocusHere } from "../../kit/FocusHere.tsx";
import { Loading } from "../../kit/Loading.tsx";
import { Notice } from "../../kit/Notice.tsx";
import { Focal, Page } from "../../kit/layout.tsx";
import { TextAreaField } from "../../kit/TextAreaField.tsx";
import { TextField } from "../../kit/TextField.tsx";
import { Time } from "../../kit/Time.tsx";

type Key = Schemas["SSHKeyInfo"];

async function readKeys(signal: AbortSignal): Promise<readonly Key[]> {
  return (await memberCall("listMemberSSHKeys", {}, signal)).data.keys;
}

function AddForm({ onAdded }: { readonly onAdded: (name: string) => void }) {
  const [name, setName] = useState("");
  const [text, setText] = useState("");
  const action = useAction();
  const add = () =>
    void action.run(async (signal) => {
      const { data } = await memberCall(
        "addMemberSSHKey",
        { headers: csrf, body: { ...(name === "" ? {} : { name }), public_key: text.trim() } },
        signal,
      );
      setName("");
      setText("");
      onAdded(data.name);
    });
  return (
    <Card title="Add an SSH key">
      <TextField
        label="Name"
        hint="What to call it, such as the computer it is on."
        value={name}
        onChange={setName}
        maxLength={60}
      />
      <TextAreaField
        label="Public key"
        hint="One line, as a .pub file holds it. Never paste the private half."
        value={text}
        onChange={setText}
        rows={3}
      />
      <p className="hint">You are asked for your passkey first: a key gives access to every repository you may read.</p>
      <div className="actions">
        <Button kind="primary" onClick={add} busy={action.busy} disabled={text.trim() === ""}>
          Add the key
        </Button>
      </div>
      {action.error === null ? null : (
        <FocusHere>
          <Failure error={action.error} />
        </FocusHere>
      )}
    </Card>
  );
}

function Row({ k, onRemoved }: { readonly k: Key; readonly onRemoved: (name: string) => void }) {
  const action = useAction();
  const remove = () =>
    void action.run(async (signal) => {
      await memberCall("removeMemberSSHKey", { path: { key: k.id }, headers: csrf }, signal);
      onRemoved(k.name);
    });
  return (
    <li className="key-row">
      <div className="key-main">
        <strong>{k.name}</strong>
        <code>{k.fingerprint}</code>
        <span className="branch-line">
          {k.type} · added <Time at={k.created_at} relative={true} /> ·{" "}
          {k.last_used_at === undefined ? (
            "never used"
          ) : (
            <>
              last used <Time at={k.last_used_at} relative={true} />
            </>
          )}
        </span>
      </div>
      <ConfirmRemove name={k.name} busy={action.busy} onRemove={remove} />
      {action.error === null ? null : <Failure error={action.error} />}
    </li>
  );
}

/** SshKeys lists the person's SSH keys, adds one and removes one. Adding asks for the passkey again: the server requires it, and the
 * call asks for it and sends the change once more. */
export function SshKeys() {
  const session = memberSession.useSession();
  const [round, setRound] = useState(0);
  const [notice, setNotice] = useState<string | null>(null);
  const load = useCallback((signal: AbortSignal) => readKeys(signal).then((k) => ({ k, round })), [round]);
  const read = useRead(load);
  if (session.state !== "signed-in") {
    return null;
  }
  const changed = (words: string) => {
    setNotice(words);
    setRound(round + 1);
  };
  return (
    <Page title="SSH keys" lead="The keys you push and pull with over SSH. The server keeps the public half only.">
      {notice === null ? null : (
        <Notice tone="ok" onDismiss={() => setNotice(null)}>
          {notice}
        </Notice>
      )}
      {read.state === "loading" ? <Loading what="your SSH keys" /> : null}
      {read.state === "failed" ? <ErrorState error={read.error} /> : null}
      {read.state === "done" && read.value.k.length > 0 ? (
        <Focal>
          <ul className="key-list" aria-label="Your SSH keys">
            {read.value.k.map((k) => (
              <Row key={k.id} k={k} onRemoved={(n) => changed(`${n} was removed.`)} />
            ))}
          </ul>
        </Focal>
      ) : null}
      {read.state === "done" && read.value.k.length === 0 ? (
        <EmptyState title="No SSH key yet">Add one below, then clone and push over SSH.</EmptyState>
      ) : null}
      <Focal on={read.state === "done" && read.value.k.length === 0}>
        <AddForm onAdded={(n) => changed(`${n} was added.`)} />
      </Focal>
    </Page>
  );
}
