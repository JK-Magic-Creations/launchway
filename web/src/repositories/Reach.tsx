import { useCallback, useState } from "react";
import { csrf, memberCall } from "../access/operatorCall.ts";
import type { Schemas } from "../api/contract.gen.ts";
import { useAction } from "../app/useAction.ts";
import { useKeyset } from "../app/useKeyset.ts";
import { useRead } from "../app/useRead.ts";
import { Button } from "../kit/Button.tsx";
import { Card } from "../kit/Card.tsx";
import { Link } from "../kit/Link.tsx";
import { Loading } from "../kit/Loading.tsx";
import { Pill } from "../kit/Pill.tsx";
import { ShowMore } from "../kit/ShowMore.tsx";
import { Time } from "../kit/Time.tsx";
import { Name } from "./Name.tsx";
import { Confirm, Refused } from "./settingsShared.tsx";
import { Failed } from "./shared.tsx";

/** DeployKeys says which deploy keys reach this repository; they are added and removed on their own page. */
export function DeployKeys({ slug, id }: { readonly slug: string; readonly id: string }) {
  const read = useRead(
    useCallback(
      async (signal: AbortSignal) =>
        (await memberCall("listDeployKeys", { path: { organization: slug } }, signal)).data,
      [slug],
    ),
  );
  const keys = read.state === "done" ? read.value.keys.filter((k) => k.repositories.includes(id)) : [];
  return (
    <Card title="Deploy keys">
      {read.state === "loading" ? <Loading what="the deploy keys" /> : null}
      {read.state === "failed" ? <Failed error={read.error} what="The deploy keys" /> : null}
      {read.state === "done" && keys.length === 0 ? <p>No deploy key reaches this repository.</p> : null}
      {keys.length === 0 ? null : (
        <ul className="key-list" aria-label="Deploy keys of this repository">
          {keys.map((k) => (
            <li key={k.id} className="key-row">
              <div className="key-main">
                <strong>
                  <Name>{k.name}</Name>
                </strong>
                <code>{k.fingerprint}</code>
                <span className="branch-line">{k.access === "write" ? "Reads and pushes" : "Reads only"}</span>
              </div>
            </li>
          ))}
        </ul>
      )}
      <p>
        <Link to="/deploy-keys">Add or remove deploy keys</Link>
      </p>
    </Card>
  );
}

type Mirror = Schemas["GitMirror"];

const states: Readonly<Record<Mirror["state"], string>> = {
  idle: "Up to date",
  due: "Waiting to push",
  queued: "A Station is pushing",
  no_pool: "Its Station pool is gone",
  no_source: "The server cannot give the source",
};

function MirrorRow({
  slug,
  repository,
  mirror,
  onDone,
}: {
  readonly slug: string;
  readonly repository: string;
  readonly mirror: Mirror;
  readonly onDone: (words: string) => void;
}) {
  const [asking, setAsking] = useState(false);
  const action = useAction();
  const path = { organization: slug, repository, mirror: mirror.id };
  const push = () =>
    void action.run(async (signal) => {
      await memberCall("gitSyncMirror", { path, headers: csrf, body: {} }, signal);
      onDone(`A push to ${mirror.url} was asked for.`);
    });
  const remove = () =>
    void action.run(async (signal) => {
      await memberCall("gitDeleteMirror", { path, headers: csrf }, signal);
      onDone(`The mirror to ${mirror.url} was removed.`);
    });
  return (
    <li className="key-row">
      <div className="key-main">
        <strong>
          <code>
            <Name>{mirror.url}</Name>
          </code>{" "}
          <Pill tone={mirror.state === "no_pool" || mirror.state === "no_source" ? "bad" : "neutral"}>
            {mirror.enabled ? states[mirror.state] : "Off"}
          </Pill>
        </strong>
        <span className="branch-line">
          {mirror.last_success_at === undefined ? (
            "Never pushed"
          ) : (
            <>
              Last pushed <Time at={mirror.last_success_at} relative={true} />
            </>
          )}
          {mirror.attempts === 0 ? null : ` · ${mirror.attempts} failed in a row`}
          {mirror.last_result === undefined ? null : ` · ${mirror.last_result}`}
        </span>
      </div>
      {mirror.enabled ? (
        <Button label={`Push now: ${mirror.url}`} onClick={push} busy={action.busy}>
          Push now
        </Button>
      ) : null}
      <Button kind="danger" label={`Remove the mirror to ${mirror.url}`} onClick={() => setAsking(true)}>
        Remove
      </Button>
      {asking ? (
        <Confirm
          question={`Stop mirroring to ${mirror.url}?`}
          yes="Remove the mirror"
          busy={action.busy}
          onYes={remove}
          onNo={() => setAsking(false)}
        >
          <p>Nothing is pushed there any more. What is there already stays.</p>
        </Confirm>
      ) : null}
      <Refused error={action.error} />
    </li>
  );
}

function MirrorList({
  slug,
  repository,
  onDone,
}: {
  readonly slug: string;
  readonly repository: string;
  readonly onDone: (words: string) => void;
}) {
  const load = useCallback(
    async (cursor: string | undefined, signal: AbortSignal) => {
      const { data } = await memberCall(
        "gitListMirrors",
        { path: { organization: slug, repository }, query: { ...(cursor === undefined ? {} : { cursor }), limit: 50 } },
        signal,
      );
      return { items: data.items, next: data.next_cursor };
    },
    [slug, repository],
  );
  const read = useKeyset(load);
  if (read.state === "loading") {
    return <Loading what="the mirrors" />;
  }
  if (read.state === "failed") {
    return <Failed error={read.error} what="The mirrors" />;
  }
  return (
    <>
      {read.items.length === 0 ? (
        <p>This repository is not mirrored anywhere.</p>
      ) : (
        <ul className="key-list" aria-label="Mirrors of this repository">
          {read.items.map((m) => (
            <MirrorRow key={m.id} slug={slug} repository={repository} mirror={m} onDone={onDone} />
          ))}
        </ul>
      )}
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

/** Mirrors lists where the repository is copied to and how each copy stands. A mirror is added through the API, by a person who
 * is signed in and confirms with a passkey: it names a Station pool and a place in a secret store, which this page has no way to choose from yet. */
export function Mirrors({
  slug,
  repository,
  round,
  onDone,
}: {
  readonly slug: string;
  readonly repository: string;
  readonly round: number;
  readonly onDone: (words: string) => void;
}) {
  return (
    <Card title="Push mirrors">
      <MirrorList key={round} slug={slug} repository={repository} onDone={onDone} />
      <p className="hint">A mirror is added with the command line or the API.</p>
    </Card>
  );
}
