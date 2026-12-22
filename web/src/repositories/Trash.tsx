import { useCallback, useState } from "react";
import { useOrganizationSlug } from "../access/memberSession.ts";
import { csrf, memberCall } from "../access/operatorCall.ts";
import type { Schemas } from "../api/contract.gen.ts";
import { useAction } from "../app/useAction.ts";
import { useKeyset } from "../app/useKeyset.ts";
import { Button } from "../kit/Button.tsx";
import { EmptyState } from "../kit/EmptyState.tsx";
import { ErrorState } from "../kit/ErrorState.tsx";
import { Link } from "../kit/Link.tsx";
import { Loading } from "../kit/Loading.tsx";
import { Focal, Page } from "../kit/layout.tsx";
import { Notice } from "../kit/Notice.tsx";
import { ShowMore } from "../kit/ShowMore.tsx";
import { TextField } from "../kit/TextField.tsx";
import { Time } from "../kit/Time.tsx";
import { repositoriesAddress, viewAddress } from "./addresses.ts";
import { Name } from "./Name.tsx";
import { Confirm, Refused } from "./settingsShared.tsx";

type Trashed = Schemas["GitTrashedRepository"];
type Done = (words: string, restored?: string) => void;

function Row({ slug, item, onDone }: { readonly slug: string; readonly item: Trashed; readonly onDone: Done }) {
  const [open, setOpen] = useState<"restore" | "purge" | null>(null);
  const [typed, setTyped] = useState("");
  const [name, setName] = useState(item.name);
  const action = useAction();
  const path = { organization: slug, repository_id: item.id };
  const headers = { ...csrf, "If-Match": item.etag };
  const restore = () =>
    void action.run(async (signal) => {
      const { data } = await memberCall(
        "gitRestoreRepository",
        { path, headers, body: name === item.name ? {} : { name } },
        signal,
      );
      onDone(`${data.name} was restored, and is private.`, data.name);
    });
  const purge = () =>
    void action.run(async (signal) => {
      await memberCall("gitPurgeRepository", { path, headers, body: { confirm: typed } }, signal);
      onDone(`${item.name} was removed for good.`);
    });
  return (
    <li className="key-row">
      <div className="key-main">
        <strong>
          <Name>{item.name}</Name>
        </strong>
        <span className="branch-line">
          Moved here <Time at={item.trashed_at} relative={true} />
        </span>
      </div>
      <Button label={`Restore ${item.name}`} onClick={() => setOpen("restore")}>
        Restore
      </Button>
      <Button kind="danger" label={`Remove for good: ${item.name}`} onClick={() => setOpen("purge")}>
        Remove for good
      </Button>
      {open === "restore" ? (
        <fieldset className="confirm quiet">
          <legend>{`Restore ${item.name}?`}</legend>
          <TextField
            label="Name to restore it under"
            hint="Change it if another repository has taken the name."
            value={name}
            onChange={setName}
            maxLength={100}
          />
          <div className="actions">
            <Button onClick={restore} busy={action.busy} disabled={name === ""}>
              Restore it
            </Button>
            <Button onClick={() => setOpen(null)}>Cancel</Button>
          </div>
        </fieldset>
      ) : null}
      {open === "purge" ? (
        <Confirm
          question={`Remove ${item.name} for good?`}
          yes="Remove for good"
          busy={action.busy}
          disabled={typed !== item.name}
          onYes={purge}
          onNo={() => setOpen(null)}
        >
          <p>Its code and history are deleted and cannot be brought back.</p>
          <TextField label={`Type ${item.name} to confirm`} value={typed} onChange={setTyped} maxLength={100} />
        </Confirm>
      ) : null}
      <Refused error={action.error} />
    </li>
  );
}

function List({ slug, onDone }: { readonly slug: string; readonly onDone: Done }) {
  const load = useCallback(
    async (cursor: string | undefined, signal: AbortSignal) => {
      const { data } = await memberCall(
        "gitListTrash",
        { path: { organization: slug }, query: { ...(cursor === undefined ? {} : { cursor }), limit: 50 } },
        signal,
      );
      return { items: data.items, next: data.next_cursor };
    },
    [slug],
  );
  const read = useKeyset(load);
  if (read.state === "loading") {
    return <Loading what="the trash" />;
  }
  if (read.state === "failed") {
    return <ErrorState error={read.error} />;
  }
  if (read.items.length === 0) {
    return <EmptyState title="The trash is empty">A repository moved to the trash waits here.</EmptyState>;
  }
  return (
    <>
      <ul className="key-list" aria-label="Repositories in the trash">
        {read.items.map((t) => (
          <Row key={t.id} slug={slug} item={t} onDone={onDone} />
        ))}
      </ul>
      <ShowMore
        shown={read.items.length}
        more={read.more}
        reading={read.reading}
        failed={read.failed}
        onMore={read.readMore}
      />
    </>
  );
}

/** Trash lists the repositories moved to the trash, restores them and removes them for good. */
export function Trash() {
  const slug = useOrganizationSlug();
  const [round, setRound] = useState(0);
  const [done, setDone] = useState<{ readonly words: string; readonly restored?: string } | null>(null);
  if (slug === null) {
    return null;
  }
  return (
    <Page
      title="Trash"
      crumbs={[{ label: "Repositories", to: repositoriesAddress }]}
      here="Trash"
      lead="Repositories that were moved here: restore one, or remove it for good."
    >
      {done === null ? null : (
        <>
          <Notice tone="ok" onDismiss={() => setDone(null)}>
            {done.words}
          </Notice>
          {done.restored === undefined ? null : (
            <p>
              <Link to={viewAddress(done.restored)}>Open {done.restored}</Link>
            </p>
          )}
        </>
      )}
      <Focal>
        <List
          key={round}
          slug={slug}
          onDone={(words, restored) => {
            setDone({ words, ...(restored === undefined ? {} : { restored }) });
            setRound(round + 1);
          }}
        />
      </Focal>
    </Page>
  );
}
