import { useCallback, useState } from "react";
import { Failure, type Wording } from "../../access/Failure.tsx";
import { memberSession, useOrganizationSlug } from "../../access/memberSession.ts";
import { csrf, memberCall } from "../../access/operatorCall.ts";
import type { Schemas } from "../../api/contract.gen.ts";
import { useAction } from "../../app/useAction.ts";
import { useKeyset } from "../../app/useKeyset.ts";
import { Button } from "../../kit/Button.tsx";
import { Card } from "../../kit/Card.tsx";
import { EmptyState } from "../../kit/EmptyState.tsx";
import { FocusHere } from "../../kit/FocusHere.tsx";
import { Icon } from "../../kit/Icon.tsx";
import { Link } from "../../kit/Link.tsx";
import { Loading } from "../../kit/Loading.tsx";
import { Notice } from "../../kit/Notice.tsx";
import { Focal, Page } from "../../kit/layout.tsx";
import { Pill } from "../../kit/Pill.tsx";
import { ShowMore } from "../../kit/ShowMore.tsx";
import { TextField } from "../../kit/TextField.tsx";
import { Time } from "../../kit/Time.tsx";
import { Connect } from "./Connect.tsx";

type Pool = Schemas["StationPool"];
type Station = Schemas["StationInfo"];

const pageSize = 50;
const namePattern = /^[a-z][a-z0-9-]{0,39}$/;

const noRead: Wording = {
  forbidden: {
    title: "Your role does not let you see Stations",
    advice:
      "Seeing pools and Stations needs the stations.read permission, which developers, maintainers, Owners and auditors hold. Ask an Owner to give you a role that has it.",
  },
};

/** poolNameError says what is wrong with a pool's name, or null when it can be sent. */
function poolNameError(name: string): string | null {
  return namePattern.test(name)
    ? null
    : "Lower-case words joined by dashes, beginning with a letter, at most 40 characters.";
}

const createWording: Wording = {
  already_exists: {
    title: "A pool has this name",
    advice: "Pick another name: each pool of the Organization has its own.",
  },
};

function NewPool({ slug, onMade }: { readonly slug: string; readonly onMade: (name: string) => void }) {
  const [name, setName] = useState("");
  const [checked, setChecked] = useState(false);
  const action = useAction();
  const make = () => {
    setChecked(true);
    if (poolNameError(name) !== null) {
      return;
    }
    void action.run(async (signal) => {
      await memberCall("createStationPool", { path: { organization: slug }, headers: csrf, body: { name } }, signal);
      setName("");
      setChecked(false);
      onMade(name);
    });
  };
  return (
    <Card title="Make a pool">
      <TextField
        label="Name"
        hint="Lower-case words joined by dashes, such as builders or linux-x64."
        value={name}
        onChange={setName}
        maxLength={40}
        {...(checked && poolNameError(name) !== null ? { error: poolNameError(name) ?? "" } : {})}
      />
      <div className="actions">
        <Button kind="primary" onClick={make} busy={action.busy}>
          Make the pool
        </Button>
      </div>
      {action.error === null ? null : (
        <FocusHere>
          <Failure error={action.error} wording={createWording} />
        </FocusHere>
      )}
    </Card>
  );
}

function ConfirmRevoke({
  station,
  busy,
  onRevoke,
}: {
  readonly station: string;
  readonly busy: boolean;
  readonly onRevoke: () => void;
}) {
  const [asking, setAsking] = useState(false);
  if (!asking) {
    return (
      <Button kind="danger" label={`Revoke Station ${station}`} onClick={() => setAsking(true)}>
        Revoke
      </Button>
    );
  }
  return (
    <fieldset className="confirm quiet">
      <legend>{`Revoke Station ${station}?`}</legend>
      <p>
        Every request it signs is refused at once, and the work it holds goes to another Station. It cannot be brought
        back: to use the machine again, join a new Station with a new join code.
      </p>
      <div className="actions">
        <Button
          kind="danger"
          onClick={() => {
            setAsking(false);
            onRevoke();
          }}
          busy={busy}
        >
          {`Revoke Station ${station}`}
        </Button>
        <Button onClick={() => setAsking(false)}>Keep it</Button>
      </div>
    </fieldset>
  );
}

function StationRow({
  slug,
  station,
  manage,
  onRevoked,
}: {
  readonly slug: string;
  readonly station: Station;
  readonly manage: boolean;
  readonly onRevoked: (id: string) => void;
}) {
  const action = useAction();
  const revoked = station.revoked_at !== undefined;
  const revoke = () =>
    void action.run(async (signal) => {
      await memberCall("revokeStation", { path: { organization: slug, station: station.id }, headers: csrf }, signal);
      onRevoked(station.id);
    });
  return (
    <li className="row">
      <div className="row-line">
        <Icon name="device" />
        <div className="row-main">
          <h3 className="row-title">
            <code>{station.id}</code>
          </h3>
          <p className="row-meta">
            {station.labels.length === 0 ? "No labels" : station.labels.join(", ")} · joined{" "}
            <Time at={station.joined_at} relative={true} /> ·{" "}
            {station.seen_at === undefined ? (
              "not seen yet"
            ) : (
              <>
                last seen <Time at={station.seen_at} relative={true} />
              </>
            )}
          </p>
        </div>
        <div className="row-pills">
          <Pill tone={revoked ? "warn" : "ok"}>{revoked ? "Revoked" : "Active"}</Pill>
        </div>
        {manage && !revoked ? (
          <div className="row-actions">
            <ConfirmRevoke station={station.id} busy={action.busy} onRevoke={revoke} />
          </div>
        ) : null}
      </div>
      {action.error === null ? null : <Failure error={action.error} />}
    </li>
  );
}

function StationsOf({
  slug,
  pool,
  manage,
  onRevoked,
}: {
  readonly slug: string;
  readonly pool: Pool;
  readonly manage: boolean;
  readonly onRevoked: (id: string) => void;
}) {
  const load = useCallback(
    async (cursor: string | undefined, signal: AbortSignal) => {
      const { data } = await memberCall(
        "listStations",
        {
          path: { organization: slug, pool: pool.id },
          query: { ...(cursor === undefined ? {} : { cursor }), limit: pageSize },
        },
        signal,
      );
      return { items: data.items, next: data.next_cursor };
    },
    [slug, pool.id],
  );
  const list = useKeyset(load);
  if (list.state === "loading") {
    return <Loading what="the Stations" />;
  }
  if (list.state === "failed") {
    return <Failure error={list.error} wording={noRead} />;
  }
  if (list.items.length === 0) {
    return (
      <EmptyState title={`No Station in ${pool.name} yet`}>
        A Station is the program you run on your own machine to take pipeline work from this server.
        {manage ? " Connect one below: you get a join code, then the commands to run." : " An Owner connects one."}
      </EmptyState>
    );
  }
  return (
    <>
      <ul className="rows" aria-label={`Stations in ${pool.name}`}>
        {list.items.map((s) => (
          <StationRow key={s.id} slug={slug} station={s} manage={manage} onRevoked={onRevoked} />
        ))}
      </ul>
      <ShowMore
        shown={list.items.length}
        more={list.more}
        reading={list.reading}
        failed={list.failed}
        onMore={list.readMore}
      />
    </>
  );
}

function Loaded({ slug, manage }: { readonly slug: string; readonly manage: boolean }) {
  const [round, setRound] = useState(0);
  const [notice, setNotice] = useState<string | null>(null);
  const [picked, setPicked] = useState<string | null>(null);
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
      <Pools
        key={round}
        slug={slug}
        manage={manage}
        picked={picked}
        onPick={setPicked}
        onChanged={changed}
        onRetry={() => setRound(round + 1)}
      />
    </>
  );
}

function Pools({
  slug,
  manage,
  picked,
  onPick,
  onChanged,
  onRetry,
}: {
  readonly slug: string;
  readonly manage: boolean;
  readonly picked: string | null;
  readonly onPick: (id: string) => void;
  readonly onChanged: (words: string) => void;
  readonly onRetry: () => void;
}) {
  const loadPools = useCallback(
    async (cursor: string | undefined, signal: AbortSignal) => {
      const { data } = await memberCall(
        "listStationPools",
        { path: { organization: slug }, query: { ...(cursor === undefined ? {} : { cursor }), limit: pageSize } },
        signal,
      );
      return { items: data.items, next: data.next_cursor };
    },
    [slug],
  );
  const pools = useKeyset(loadPools);
  if (pools.state === "loading") {
    return <Loading what="the pools" />;
  }
  if (pools.state === "failed") {
    return <Failure error={pools.error} wording={noRead} action={<Button onClick={onRetry}>Try again</Button>} />;
  }
  const current = pools.items.find((p) => p.id === picked) ?? pools.items[0];
  const server = window.location.origin;
  return (
    <>
      {pools.items.length === 0 ? (
        <EmptyState title="No pool yet">
          A pool is a named set of Stations that work is queued for.{" "}
          {manage ? "Make the first one below." : "An Owner makes one."}
        </EmptyState>
      ) : (
        <Focal>
          <section className="section" aria-labelledby="pools-heading">
            <h2 id="pools-heading" className="visually-hidden">
              Pools
            </h2>
            <ul className="rows" aria-label="Pools">
              {pools.items.map((p) => (
                <li key={p.id} className="row">
                  <div className="row-line">
                    <Icon name="layers" />
                    <div className="row-main">
                      <h3 className="row-title">{p.name}</h3>
                      <p className="row-meta">
                        Made <Time at={p.created_at} relative={true} />
                      </p>
                    </div>
                    <div className="row-actions">
                      {current?.id === p.id ? (
                        <Pill tone="info">Shown below</Pill>
                      ) : (
                        <Button label={`Show the Stations of ${p.name}`} onClick={() => onPick(p.id)}>
                          Show Stations
                        </Button>
                      )}
                    </div>
                  </div>
                </li>
              ))}
            </ul>
            <ShowMore
              shown={pools.items.length}
              more={pools.more}
              reading={pools.reading}
              failed={pools.failed}
              onMore={pools.readMore}
            />
          </section>
        </Focal>
      )}
      {current === undefined ? null : (
        <Card title={`Stations in ${current.name}`}>
          <StationsOf
            key={current.id}
            slug={slug}
            pool={current}
            manage={manage}
            onRevoked={(id) => onChanged(`Station ${id} was revoked.`)}
          />
        </Card>
      )}
      {manage && current !== undefined ? (
        <Connect key={current.id} slug={slug} pool={current.id} poolName={current.name} server={server} />
      ) : null}
      {manage ? (
        <Focal on={pools.items.length === 0}>
          <NewPool slug={slug} onMade={(name) => onChanged(`The pool ${name} was made.`)} />
        </Focal>
      ) : null}
    </>
  );
}

/** Stations lists the Organization's pools of Stations and the Stations in each, makes a pool, issues a join code for one (shown
 * once, with the commands that use it) and revokes a Station. Only an Owner makes, issues and revokes; the server decides. */
export function Stations() {
  const session = memberSession.useSession();
  const slug = useOrganizationSlug();
  if (session.state !== "signed-in") {
    return null;
  }
  return (
    <Page
      title="Stations"
      lead="The programs on your own machines that run pipeline work, and the codes that connect them."
      help="A Station runs on a machine you control and takes work from this server; it opens every connection, so nothing reaches into your network. Stations belong to pools. To connect one, issue a join code for a pool and use it on the machine: the code works for the number of Stations and the time you choose, and is shown once."
    >
      {slug === null ? (
        <EmptyState title="Name your Organization first">
          <Link to="/organization">Open your Organization</Link> to manage its Stations.
        </EmptyState>
      ) : (
        <Loaded slug={slug} manage={session.me.role === "owner"} />
      )}
    </Page>
  );
}
