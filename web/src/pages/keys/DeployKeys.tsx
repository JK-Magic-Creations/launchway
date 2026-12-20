import { useCallback, useState } from "react";
import { Failure } from "../../access/Failure.tsx";
import { memberSession, useOrganizationSlug } from "../../access/memberSession.ts";
import { csrf, memberCall } from "../../access/operatorCall.ts";
import type { Schemas } from "../../api/contract.gen.ts";
import { useAction } from "../../app/useAction.ts";
import { useRead } from "../../app/useRead.ts";
import { Button } from "../../kit/Button.tsx";
import { ConfirmRemove } from "./ConfirmRemove.tsx";
import { Card } from "../../kit/Card.tsx";
import { EmptyState } from "../../kit/EmptyState.tsx";
import { ErrorState } from "../../kit/ErrorState.tsx";
import { FocusHere } from "../../kit/FocusHere.tsx";
import { Link } from "../../kit/Link.tsx";
import { Loading } from "../../kit/Loading.tsx";
import { Notice } from "../../kit/Notice.tsx";
import { Focal, Page } from "../../kit/layout.tsx";
import { Pill } from "../../kit/Pill.tsx";
import { SearchField } from "../../kit/SearchField.tsx";
import { SelectField } from "../../kit/SelectField.tsx";
import { TextAreaField } from "../../kit/TextAreaField.tsx";
import { TextField } from "../../kit/TextField.tsx";
import { Time } from "../../kit/Time.tsx";

type Key = Schemas["DeployKeyInfo"];

async function readKeys(slug: string, signal: AbortSignal): Promise<readonly Key[]> {
  return (await memberCall("listDeployKeys", { path: { organization: slug } }, signal)).data.keys;
}

/** readNames reads the first repositories for their names, to say which a key reaches. A repository beyond them is "a repository":
 * a read that fails costs the names, not the page. */
async function readNames(slug: string, signal: AbortSignal): Promise<ReadonlyMap<string, string>> {
  try {
    const { data } = await memberCall(
      "gitListRepositories",
      { path: { organization: slug }, query: { limit: 100 } },
      signal,
    );
    return new Map(data.items.map((r) => [r.id, r.name]));
  } catch {
    return new Map();
  }
}

const prefixPattern = /^[A-Za-z0-9._-]{1,100}$/;

/** RepoPicker finds the repositories a key may reach by the start of their names, a page at a time, so a repository past the first
 * hundred can be picked too. What is picked stays picked while the search changes. */
function RepoPicker({
  slug,
  picked,
  onToggle,
}: {
  readonly slug: string;
  readonly picked: ReadonlyMap<string, string>;
  readonly onToggle: (id: string, name: string) => void;
}) {
  const [prefix, setPrefix] = useState("");
  const load = useCallback(
    async (signal: AbortSignal) => {
      const { data } = await memberCall(
        "gitListRepositories",
        { path: { organization: slug }, query: { limit: 20, ...(prefixPattern.test(prefix) ? { prefix } : {}) } },
        signal,
      );
      return { items: data.items, more: data.next_cursor !== undefined };
    },
    [slug, prefix],
  );
  const read = useRead(load);
  const found = read.state === "done" ? read.value : null;
  return (
    <fieldset className="repo-pick">
      <legend>Repositories it may reach</legend>
      <SearchField label="Find a repository by the start of its name" value={prefix} onChange={setPrefix} />
      {read.state === "loading" ? <p className="hint">Reading the repositories…</p> : null}
      {read.state === "failed" ? (
        <p className="hint">The repositories could not be read. Change the search to try again.</p>
      ) : null}
      {found !== null && found.items.length === 0 ? <p className="hint">No repository starts with that.</p> : null}
      {(found?.items ?? []).map((r) => (
        <label key={r.id}>
          <input type="checkbox" checked={picked.has(r.id)} onChange={() => onToggle(r.id, r.name)} /> {r.name}
        </label>
      ))}
      {found?.more === true ? (
        <p className="hint">More repositories match: type more of the name to narrow them.</p>
      ) : null}
      {picked.size === 0 ? null : <p className="hint">{`Picked: ${[...picked.values()].join(", ")}`}</p>}
    </fieldset>
  );
}

function AddForm({ slug, onAdded }: { readonly slug: string; readonly onAdded: (name: string) => void }) {
  const [name, setName] = useState("");
  const [text, setText] = useState("");
  const [access, setAccess] = useState<"read" | "write">("read");
  const [picked, setPicked] = useState<ReadonlyMap<string, string>>(new Map());
  const action = useAction();
  const add = () =>
    void action.run(async (signal) => {
      const { data } = await memberCall(
        "addDeployKey",
        {
          path: { organization: slug },
          headers: csrf,
          body: { ...(name === "" ? {} : { name }), public_key: text.trim(), access, repositories: [...picked.keys()] },
        },
        signal,
      );
      setName("");
      setText("");
      setPicked(new Map());
      onAdded(data.name);
    });
  const toggle = (id: string, repoName: string) => {
    const next = new Map(picked);
    if (next.has(id)) {
      next.delete(id);
    } else {
      next.set(id, repoName);
    }
    setPicked(next);
  };
  return (
    <Card title="Add a deploy key">
      <TextField label="Name" hint="What uses it, such as the tool." value={name} onChange={setName} maxLength={60} />
      <TextAreaField
        label="Public key"
        hint="One line, as a .pub file holds it. The private half stays with the program that clones."
        value={text}
        onChange={setText}
        rows={3}
      />
      <SelectField
        label="Access"
        value={access}
        onChange={setAccess}
        choices={[
          { value: "read", label: "Read only: clone and fetch" },
          { value: "write", label: "Read and write: push as well" },
        ]}
        hint="Read only is the default. A write key still obeys every rule a push obeys."
      />
      <RepoPicker slug={slug} picked={picked} onToggle={toggle} />
      <p className="hint">You are asked for your passkey first.</p>
      <div className="actions">
        <Button kind="primary" onClick={add} busy={action.busy} disabled={text.trim() === "" || picked.size === 0}>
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

function Row({
  slug,
  k,
  names,
  owner,
  onRemoved,
}: {
  readonly slug: string;
  readonly k: Key;
  readonly names: ReadonlyMap<string, string>;
  /** Only an Owner removes a key: a Viewer sees the key and no control to remove it. */
  readonly owner: boolean;
  readonly onRemoved: (name: string) => void;
}) {
  const action = useAction();
  const remove = () =>
    void action.run(async (signal) => {
      await memberCall("removeDeployKey", { path: { organization: slug, key: k.id }, headers: csrf }, signal);
      onRemoved(k.name);
    });
  return (
    <li className="key-row">
      <div className="key-main">
        <strong>
          {k.name}{" "}
          <Pill tone={k.access === "write" ? "warn" : "neutral"}>
            {k.access === "write" ? "Read and write" : "Read only"}
          </Pill>
        </strong>
        <code>{k.fingerprint}</code>
        <span className="branch-line">
          {k.repositories.map((id) => names.get(id) ?? "a repository").join(", ")}
          {k.trashed_repositories.length === 0 ? "" : ` · ${k.trashed_repositories.length} in the trash`}
        </span>
        <span className="branch-line">
          {k.type} · added <Time at={k.created_at} relative={true} />
          {k.expires_at === undefined ? "" : " · expires "}
          {k.expires_at === undefined ? null : <Time at={k.expires_at} relative={true} />}
        </span>
      </div>
      {owner ? <ConfirmRemove name={k.name} busy={action.busy} onRemove={remove} /> : null}
      {action.error === null ? null : <Failure error={action.error} />}
    </li>
  );
}

function Loaded({ slug, owner }: { readonly slug: string; readonly owner: boolean }) {
  const [round, setRound] = useState(0);
  const [notice, setNotice] = useState<string | null>(null);
  const keys = useRead(
    useCallback((signal: AbortSignal) => readKeys(slug, signal).then((k) => ({ k, round })), [slug, round]),
  );
  const names = useRead(useCallback((signal: AbortSignal) => readNames(slug, signal), [slug]));
  const changed = (words: string) => {
    setNotice(words);
    setRound(round + 1);
  };
  return (
    <>
      {notice === null ? null : (
        <Notice tone="ok" onDismiss={() => setNotice(null)}>
          {notice}
        </Notice>
      )}
      {keys.state === "loading" ? <Loading what="the deploy keys" /> : null}
      {keys.state === "failed" ? (
        <ErrorState error={keys.error} action={<Button onClick={() => setRound(round + 1)}>Try again</Button>} />
      ) : null}
      {keys.state === "done" && keys.value.k.length === 0 ? (
        <EmptyState title="No deploy key yet">
          A deploy key lets a program clone named repositories over SSH, read only unless you say otherwise.
        </EmptyState>
      ) : null}
      {keys.state === "done" && keys.value.k.length > 0 ? (
        <Focal>
          <ul className="key-list" aria-label="Deploy keys">
            {keys.value.k.map((k) => (
              <Row
                key={k.id}
                slug={slug}
                k={k}
                names={names.state === "done" ? names.value : new Map()}
                owner={owner}
                onRemoved={(n) => changed(`${n} was removed.`)}
              />
            ))}
          </ul>
        </Focal>
      ) : null}
      {owner ? (
        <Focal on={keys.state === "done" && keys.value.k.length === 0}>
          <AddForm slug={slug} onAdded={(n) => changed(`${n} was added.`)} />
        </Focal>
      ) : (
        <EmptyState title="Only an Owner adds deploy keys">
          You can see the keys of your Organization. Ask an Owner to add or remove one.
        </EmptyState>
      )}
    </>
  );
}

/** DeployKeys lists the Organization's deploy keys, with the repositories each reaches and whether it may write, adds one and
 * removes one. The repositories to pick are the Organization's own list. */
export function DeployKeys() {
  const session = memberSession.useSession();
  const slug = useOrganizationSlug();
  if (session.state !== "signed-in") {
    return null;
  }
  return (
    <Page
      title="Deploy keys"
      lead="Keys for programs, not people: each clones only the repositories you name, read only unless you allow more."
    >
      {slug === null ? (
        <EmptyState title="Name your Organization first">
          <Link to="/organization">Open your Organization</Link> to manage its deploy keys.
        </EmptyState>
      ) : (
        <Loaded slug={slug} owner={session.me.role === "owner"} />
      )}
    </Page>
  );
}
