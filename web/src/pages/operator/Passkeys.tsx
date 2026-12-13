import { useEffect, useId, useRef, useState } from "react";
import { addOperatorPasskey } from "../../access/ceremony.ts";
import { Failure, type Wording } from "../../access/Failure.tsx";
import { csrf, operatorCall } from "../../access/operatorCall.ts";
import { CeremonyProgress } from "../../access/progress.tsx";
import type { Schemas } from "../../api/contract.gen.ts";
import { useRead } from "../../app/useRead.ts";
import { Button } from "../../kit/Button.tsx";
import { EmptyState } from "../../kit/EmptyState.tsx";
import { ErrorState } from "../../kit/ErrorState.tsx";
import { Icon } from "../../kit/Icon.tsx";
import { Loading } from "../../kit/Loading.tsx";
import { Notice } from "../../kit/Notice.tsx";
import { Pill } from "../../kit/Pill.tsx";
import { formatTime, Time } from "../../kit/Time.tsx";
import type { Step } from "../../webauthn/ceremony.ts";
import { passkeysAvailable } from "../../webauthn/passkeys.ts";

type Passkey = Schemas["PasskeyInfo"];

/** statesNoModel tells an authenticator that does not state its model: it sends an identifier of zeros. */
function statesNoModel(aaguid: string): boolean {
  return /^[0-]+$/.test(aaguid);
}

const removeWording: Wording = {
  conflict: {
    title: "This passkey cannot be removed",
    advice: "You always keep at least one passkey. Add another before you remove this one.",
  },
  not_found: { title: "This passkey is gone already", advice: "The server no longer has it." },
};

const addWording: Wording = {
  conflict: {
    title: "This passkey is registered already",
    advice: "The device or key you used holds a passkey of yours already. Use another one.",
  },
};

async function readPasskeys(signal: AbortSignal): Promise<readonly Passkey[]> {
  return (await operatorCall("listOperatorPasskeys", {}, signal)).data.passkeys;
}

function syncPill(p: Passkey) {
  if (p.backed_up) {
    return <Pill tone="ok">Synced</Pill>;
  }
  return <Pill>{p.backup_eligible ? "Not synced yet" : "This device only"}</Pill>;
}

function synced(p: Passkey): string {
  if (p.backed_up) {
    return "Yes: it is copied to your other devices";
  }
  return p.backup_eligible ? "Not yet, though it can be" : "No: it stays on this one device or key";
}

function Remove({ passkey, onRemoved }: { readonly passkey: Passkey; readonly onRemoved: () => void }) {
  const [asking, setAsking] = useState(false);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<unknown>(null);
  const choices = useRef<HTMLDivElement>(null);
  const opener = useRef<HTMLDivElement>(null);
  const asked = useRef(false);
  const stop = useRef<AbortController | null>(null);
  useEffect(() => () => stop.current?.abort(), []);
  useEffect(() => {
    // The focus goes to the first choice when the question opens, and back to Remove when it closes.
    if (asking) {
      asked.current = true;
      choices.current?.querySelector("button")?.focus();
    } else if (asked.current) {
      opener.current?.querySelector("button")?.focus();
    }
  }, [asking]);

  const remove = async () => {
    const controller = new AbortController();
    stop.current = controller;
    setBusy(true);
    setError(null);
    try {
      await operatorCall("removeOperatorPasskey", { path: { passkey: passkey.id }, headers: csrf }, controller.signal);
      onRemoved();
    } catch (err) {
      if (!controller.signal.aborted) {
        setError(err);
        setBusy(false);
      }
    }
  };

  if (!asking) {
    return (
      <div ref={opener}>
        <Button onClick={() => setAsking(true)} label={`Remove the passkey added ${formatTime(passkey.created_at)}`}>
          Remove
        </Button>
      </div>
    );
  }
  return (
    <fieldset className="confirm">
      <legend>{`Remove the passkey added ${formatTime(passkey.created_at)}?`}</legend>
      <p>It will no longer sign you in. You may be asked to use a passkey first.</p>
      <div className="actions" ref={choices}>
        <Button kind="danger" onClick={() => void remove()} busy={busy}>
          Remove this passkey
        </Button>
        <Button onClick={() => setAsking(false)}>Keep it</Button>
      </div>
      {error === null ? null : <Failure error={error} wording={removeWording} />}
    </fieldset>
  );
}

function Row({
  passkey,
  only,
  added,
  onRemoved,
}: {
  readonly passkey: Passkey;
  readonly only: boolean;
  readonly added: boolean;
  readonly onRemoved: () => void;
}) {
  return (
    <li className="row">
      <div className="row-line">
        <Icon name="key" />
        <div className="row-main">
          <h3 className="row-title">
            Passkey added <Time at={passkey.created_at} relative={true} />
          </h3>
          <p className="row-meta">
            {passkey.last_used_at === undefined ? (
              "Never used to sign in"
            ) : (
              <>
                Last signed in <Time at={passkey.last_used_at} relative={true} />
              </>
            )}
          </p>
        </div>
        <div className="row-pills">
          {added ? <Pill tone="info">Added just now</Pill> : null}
          {syncPill(passkey)}
        </div>
        <div className="row-actions">
          {only ? <p className="muted">Your only passkey</p> : <Remove passkey={passkey} onRemoved={onRemoved} />}
        </div>
      </div>
      <details className="row-details">
        <summary>Details</summary>
        <dl className="details">
          <dt>Added</dt>
          <dd>
            <Time at={passkey.created_at} />
          </dd>
          <dt>Last signed in</dt>
          <dd>{passkey.last_used_at === undefined ? "Never" : <Time at={passkey.last_used_at} />}</dd>
          <dt>Synced</dt>
          <dd>{synced(passkey)}</dd>
          <dt>Model of the device or key</dt>
          <dd>{statesNoModel(passkey.aaguid) ? "Not stated" : <code>{passkey.aaguid}</code>}</dd>
          <dt>Passkey id</dt>
          <dd>
            <code>{passkey.id}</code>
          </dd>
        </dl>
      </details>
    </li>
  );
}

function List({ added, onRemoved }: { readonly added: string | null; readonly onRemoved: () => void }) {
  const read = useRead(readPasskeys);
  if (read.state === "loading") {
    return <Loading what="your passkeys" />;
  }
  if (read.state === "failed") {
    return <ErrorState error={read.error} />;
  }
  const keys = read.value;
  if (keys.length === 0) {
    return (
      <EmptyState title="No passkey is listed">
        The server lists no passkey for you. Add one now, or you will need a code from the server's host to sign in
        again.
      </EmptyState>
    );
  }
  return (
    <>
      {keys.length === 1 ? (
        <div className="callout warn">
          <h3>Add a second passkey</h3>
          <p>
            With one passkey, losing it locks you out until someone with access to the server's host lets you back in.
            Add a second one on another device or a security key, and keep them apart.
          </p>
        </div>
      ) : null}
      <ul className="rows">
        {keys.map((k) => (
          <Row key={k.id} passkey={k} only={keys.length === 1} added={k.id === added} onRemoved={onRemoved} />
        ))}
      </ul>
    </>
  );
}

function Add({ onAdded }: { readonly onAdded: (id: string) => void }) {
  const [step, setStep] = useState<Step | null>(null);
  const [error, setError] = useState<unknown>(null);
  const stop = useRef<AbortController | null>(null);
  useEffect(() => () => stop.current?.abort(), []);

  const add = async () => {
    const controller = new AbortController();
    stop.current = controller;
    setError(null);
    try {
      onAdded(await addOperatorPasskey(setStep, controller.signal));
    } catch (err) {
      if (!controller.signal.aborted) {
        setError(err);
      }
    } finally {
      setStep(null);
    }
  };

  return (
    <div className="add">
      {passkeysAvailable() ? (
        <Button kind="primary" onClick={() => void add()} busy={step !== null}>
          Add a passkey
        </Button>
      ) : null}
      <CeremonyProgress step={step} done={null} />
      {error === null ? null : <Failure error={error} wording={addWording} />}
    </div>
  );
}

/** Passkeys lists the operator's passkeys, adds one, and removes one (never the last). Adding and removing need a passkey used
 * in the last five minutes; the step-up dialog asks for it when the server says so. */
export function Passkeys() {
  const [round, setRound] = useState(0);
  const [notice, setNotice] = useState<string | null>(null);
  const [added, setAdded] = useState<string | null>(null);
  const heading = useRef<HTMLHeadingElement>(null);
  const headingId = useId();

  const changed = (message: string) => {
    setNotice(message);
    setRound((r) => r + 1);
    heading.current?.focus();
  };

  return (
    <section className="section" aria-labelledby={headingId}>
      <div className="section-head">
        <h2 id={headingId} ref={heading} tabIndex={-1}>
          Passkeys
        </h2>
        <p className="muted">Sign in with this device's lock, a phone or a security key. They work only here.</p>
      </div>
      {notice === null ? null : (
        <Notice tone="ok" onDismiss={() => setNotice(null)}>
          {notice}
        </Notice>
      )}
      <List key={round} added={added} onRemoved={() => changed("The passkey is removed. It no longer signs in.")} />
      <Add
        onAdded={(id) => {
          setAdded(id);
          changed("The passkey is added. You can sign in with it now.");
        }}
      />
    </section>
  );
}
