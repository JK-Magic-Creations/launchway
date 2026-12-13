import { useEffect, useId, useRef, useState } from "react";
import { addOperatorPasskey, type Step } from "../../access/ceremony.ts";
import { Failure, type Wording } from "../../access/Failure.tsx";
import { csrf, operatorCall } from "../../access/operatorCall.ts";
import { CeremonyProgress } from "../../access/progress.tsx";
import type { Schemas } from "../../api/contract.gen.ts";
import { useRead } from "../../app/useRead.ts";
import { Button } from "../../kit/Button.tsx";
import { EmptyState } from "../../kit/EmptyState.tsx";
import { ErrorState } from "../../kit/ErrorState.tsx";
import { Loading } from "../../kit/Loading.tsx";
import { Notice } from "../../kit/Notice.tsx";
import { formatTime, Time } from "../../kit/Time.tsx";
import { passkeysAvailable } from "../../webauthn/passkeys.ts";

type Passkey = Schemas["PasskeyInfo"];

const algorithms: Readonly<Record<Passkey["algorithm"], string>> = { [-7]: "ES256", [-8]: "EdDSA", [-257]: "RS256" };

/** statesNoModel tells an authenticator that does not state its model: it sends an identifier of zeros. */
function statesNoModel(aaguid: string): boolean {
  return /^[0-]+$/.test(aaguid);
}

const removeWording: Wording = {
  conflict: {
    title: "This passkey cannot be removed",
    advice: "An operator always keeps at least one passkey. Add another before you remove this one.",
  },
  not_found: { title: "This passkey is gone already", advice: "It was removed meanwhile. The list is read again." },
};

const addWording: Wording = {
  conflict: {
    title: "This passkey is registered already",
    advice: "The authenticator you used holds a passkey of yours already. Use another device or security key.",
  },
};

async function readPasskeys(signal: AbortSignal): Promise<readonly Passkey[]> {
  return (await operatorCall("listOperatorPasskeys", {}, signal)).data.passkeys;
}

function synced(p: Passkey): string {
  if (p.backed_up) {
    return "Yes, it is copied to your other devices";
  }
  return p.backup_eligible ? "Not yet, though it may be" : "No, it stays on one device";
}

function Remove({ passkey, onRemoved }: { readonly passkey: Passkey; readonly onRemoved: () => void }) {
  const [asking, setAsking] = useState(false);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<unknown>(null);
  const firstChoice = useRef<HTMLDivElement>(null);
  useEffect(() => {
    if (asking) {
      firstChoice.current?.querySelector("button")?.focus();
    }
  }, [asking]);

  const remove = async () => {
    setBusy(true);
    setError(null);
    try {
      await operatorCall("removeOperatorPasskey", { path: { passkey: passkey.id }, headers: csrf });
      onRemoved();
    } catch (err) {
      setError(err);
      setBusy(false);
    }
  };

  if (!asking) {
    return (
      <Button onClick={() => setAsking(true)} label={`Remove the passkey added ${formatTime(passkey.created_at)}`}>
        Remove
      </Button>
    );
  }
  return (
    <fieldset className="confirm">
      <legend>{`Remove the passkey added ${formatTime(passkey.created_at)}?`}</legend>
      <p>It will no longer sign in. You may be asked to use a passkey first.</p>
      <div className="actions" ref={firstChoice}>
        <Button kind="danger" onClick={() => void remove()} busy={busy}>
          Remove this passkey
        </Button>
        <Button onClick={() => setAsking(false)}>Keep it</Button>
      </div>
      {error === null ? null : <Failure error={error} wording={removeWording} />}
    </fieldset>
  );
}

function Card({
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
    <li className="card">
      <h3>
        Passkey added <Time at={passkey.created_at} />
        {added ? <span className="tag">Added just now, in this browser</span> : null}
      </h3>
      <dl className="details">
        <dt>Last used to sign in</dt>
        <dd>{passkey.last_used_at === undefined ? "Not yet" : <Time at={passkey.last_used_at} />}</dd>
        <dt>Synced</dt>
        <dd>{synced(passkey)}</dd>
        <dt>Authenticator model, as it states (not checked)</dt>
        <dd>{statesNoModel(passkey.aaguid) ? "Not stated" : <code>{passkey.aaguid}</code>}</dd>
        <dt>Algorithm</dt>
        <dd>{algorithms[passkey.algorithm]}</dd>
      </dl>
      {only ? (
        <p className="muted">Your only passkey cannot be removed. Add another first.</p>
      ) : (
        <Remove passkey={passkey} onRemoved={onRemoved} />
      )}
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
        The server lists no passkey for you. Add one now, or you will need a code from the host to sign in again.
      </EmptyState>
    );
  }
  return (
    <>
      {keys.length === 1 ? (
        <div className="callout warn">
          <h3>Add a second passkey</h3>
          <p>
            You have one passkey. If you lose it, only the recovery command on the server's host gets you back in. Add a
            second one on another device or a security key, and keep them apart.
          </p>
        </div>
      ) : null}
      <ul className="cards">
        {keys.map((k) => (
          <Card key={k.id} passkey={k} only={keys.length === 1} added={k.id === added} onRemoved={onRemoved} />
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
    <section className="section panel" aria-labelledby={headingId}>
      <h2 id={headingId} ref={heading} tabIndex={-1}>
        Passkeys
      </h2>
      <p>
        A passkey signs you in with this device's lock, a phone or a security key. Nothing secret leaves it, and it
        works only at this installation's address.
      </p>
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
