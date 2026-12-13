import { type FormEvent, type ReactNode, useCallback, useEffect, useId, useMemo, useRef, useState } from "react";
import { Failure, type Wording } from "../../access/Failure.tsx";
import type { ApiError } from "../../api/http.ts";
import { useKeyset } from "../../app/useKeyset.ts";
import { Button } from "../../kit/Button.tsx";
import { EmptyState } from "../../kit/EmptyState.tsx";
import { Icon } from "../../kit/Icon.tsx";
import { Link, navigate } from "../../kit/Link.tsx";
import { Loading } from "../../kit/Loading.tsx";
import { Pill } from "../../kit/Pill.tsx";
import { type Choice, SelectField } from "../../kit/SelectField.tsx";
import { ShowMore } from "../../kit/ShowMore.tsx";
import { TextField } from "../../kit/TextField.tsx";
import { Time } from "../../kit/Time.tsx";
import {
  bounds,
  type FilterSpec,
  fromLocal,
  localMoment,
  parseSearch,
  type Search,
  searchAddress,
  valueError,
  type WindowName,
  windowError,
  windowWords,
} from "./search.ts";

/** The kinds of entry of a trail, from its catalog, each with the sentence that explains it. */
export type Kinds =
  | { readonly state: "loading" }
  | { readonly state: "failed" }
  | { readonly state: "done"; readonly items: readonly { readonly kind: string; readonly explain: string }[] };

/** A row of the details of an entry: its words and its value. */
export type Detail = { readonly label: string; readonly value: ReactNode };

/** An entry as the page shows it: what every trail's entry has, and the rows only its own trail has. */
export type Shown = {
  readonly id: string;
  readonly kind: string;
  readonly recordedAt: string;
  readonly time: string;
  readonly outcome: "succeeded" | "denied" | "failed" | null;
  /** Who did it, in a few words. */
  readonly who: string;
  readonly facts: readonly { readonly name: string; readonly value: string }[];
  /** Whether the entry keeps private fields sealed apart from it; null for a trail whose entries have none. */
  readonly sealed: boolean | null;
  readonly sum: string;
  /** The rows of the details that only this trail's entries have. */
  readonly details: readonly Detail[];
  /** The searches this entry narrows to: only what its actor did, only what is about its target, and so on. */
  readonly narrow: readonly { readonly filter: string; readonly value: string; readonly label: string }[];
};

/** A page of a trail as the page reads it. */
export type ShownPage = {
  readonly items: readonly Shown[];
  readonly next: string | undefined;
  readonly settledBefore: string;
  readonly searchableFrom: string;
};

/** The words every trail says for the refusals of a search. */
const searchWording: Wording = {
  trail_search_not_ready: {
    title: "This search is not ready yet",
    advice:
      "A search by kind or by request reads an index of its own, which the step after an upgrade builds a month at a time. The server looks again every 30 seconds. Meanwhile, search by time or by another filter.",
  },
  trail_index_unavailable: {
    title: "This search cannot be served now",
    advice:
      "An index this search reads is not valid on the server, and it refuses the search rather than read every month whole. The operator rebuilds it. Try again later; other searches may still work.",
  },
  trail_archived: {
    title: "The window starts before what can be searched",
    advice:
      "Thirteen months can be searched: this month and the twelve before it. Older months are archived. Choose a later start.",
  },
  timeout: {
    title: "The search took too long",
    advice: "Nothing was changed. Narrow the window, or search by a filter, then search again.",
  },
  invalid_cursor: {
    title: "The older entries could not be read from here",
    advice: "Search again from the newest entries.",
  },
};

const outcomeTone: Readonly<Record<"succeeded" | "denied" | "failed", "ok" | "warn" | "bad">> = {
  succeeded: "ok",
  denied: "warn",
  failed: "bad",
};

const outcomeWords: Readonly<Record<"succeeded" | "denied" | "failed", string>> = {
  succeeded: "Succeeded",
  denied: "Denied",
  failed: "Failed",
};

const windows: readonly Choice<WindowName>[] = (["all", "1h", "24h", "7d", "30d", "between"] as const).map((w) => ({
  value: w,
  label: windowWords[w],
}));

/** The most entries a page of a trail holds, as the pages ask for it. */
export const pageSize = 50;

/** The draft of a search, as the form holds it before it is sent. */
type Draft = {
  readonly values: Readonly<Record<string, string>>;
  readonly window: WindowName;
  readonly from: string;
  readonly until: string;
};

function draftOf<N extends string>(search: Search<N>): Draft {
  return {
    values: search.filter === null ? {} : { [search.filter.name]: search.filter.value },
    window: search.window,
    from: localMoment(search.from),
    until: localMoment(search.until),
  };
}

/** chosen is the one filter the draft has a value for, or null. */
function chosen<N extends string>(filters: readonly FilterSpec<N>[], values: Draft["values"]): FilterSpec<N> | null {
  return filters.find((f) => (values[f.name] ?? "").trim() !== "") ?? null;
}

function KindField<N extends string>({
  spec,
  kinds,
  value,
  onChange,
  blocked,
}: {
  readonly spec: FilterSpec<N>;
  readonly kinds: Kinds;
  readonly value: string;
  readonly onChange: (value: string) => void;
  readonly blocked: string | null;
}) {
  const known = kinds.state === "done" ? kinds.items : [];
  const choices: Choice<string>[] = [
    { value: "", label: "Any kind" },
    ...known.map((k) => ({ value: k.kind, label: k.kind })),
    // A kind the address names that the catalog does not (yet) list is still offered, so the search shown is the one sent.
    ...(value !== "" && !known.some((k) => k.kind === value) ? [{ value, label: value }] : []),
  ];
  const hint =
    blocked ??
    (kinds.state === "failed"
      ? "The catalog of kinds could not be read, so there is no list to choose from. Search by another filter, or load the page again."
      : spec.hint);
  return (
    <SelectField
      label={spec.label}
      value={value}
      choices={choices}
      onChange={onChange}
      hint={hint}
      disabled={blocked !== null || kinds.state !== "done"}
    />
  );
}

/** searchOf is the search a draft asks for: its one filter, an id in lower case as the server writes it, and its window. */
function searchOf<N extends string>(active: FilterSpec<N> | null, draft: Draft): Search<N> {
  const value = active === null ? "" : (draft.values[active.name] ?? "").trim();
  const between = draft.window === "between";
  return {
    filter: active === null ? null : { name: active.name, value: active.takes === "id" ? value.toLowerCase() : value },
    window: draft.window,
    from: between ? fromLocal(draft.from) : null,
    until: between ? fromLocal(draft.until) : null,
  };
}

/** SearchForm is the search of a trail: one filter at a time, and a window of time. It sends nothing itself: it puts the search
 * in the address, and the list reads what the address says. */
function SearchForm<N extends string>({
  base,
  filters,
  kinds,
  search,
}: {
  readonly base: string;
  readonly filters: readonly FilterSpec<N>[];
  readonly kinds: Kinds;
  readonly search: Search<N>;
}) {
  const [draft, setDraft] = useState<Draft>(() => draftOf(search));
  const [checked, setChecked] = useState(false);
  const legendId = useId();
  const active = chosen(filters, draft.values);
  const errorOf = (f: FilterSpec<N>) => {
    const v = (draft.values[f.name] ?? "").trim();
    return v === "" ? null : valueError(f.takes, v);
  };
  const between = draft.window === "between";
  const untilError = between ? windowError(fromLocal(draft.from), fromLocal(draft.until)) : null;
  const submit = (e: FormEvent) => {
    e.preventDefault();
    setChecked(true);
    if ((active !== null && errorOf(active) !== null) || untilError !== null) {
      return;
    }
    navigate(searchAddress(base, searchOf(active, draft)));
  };
  const set = (name: string, value: string) => setDraft((d) => ({ ...d, values: { ...d.values, [name]: value } }));
  return (
    <form className="trail-search" onSubmit={submit} noValidate={true} aria-label="Search the trail">
      <fieldset className="trail-filters" aria-describedby={legendId}>
        <legend>Filter</legend>
        <p id={legendId} className="hint">
          {active === null
            ? "One filter at a time: each reads an index of its own. Leave them all empty to see every entry."
            : `Searching by ${active.label.toLowerCase()}. The other filters are off until you clear it: one filter at a time.`}
        </p>
        {filters.map((f) => {
          const blocked =
            active !== null && active.name !== f.name
              ? `Off: clear ${active.label.toLowerCase()} first. The trail is searched by one filter at a time.`
              : null;
          const error = checked && active?.name === f.name ? errorOf(f) : null;
          return f.takes === "kind" ? (
            <KindField
              key={f.name}
              spec={f}
              kinds={kinds}
              value={draft.values[f.name] ?? ""}
              onChange={(v) => set(f.name, v)}
              blocked={blocked}
            />
          ) : (
            <TextField
              key={f.name}
              label={f.label}
              value={draft.values[f.name] ?? ""}
              onChange={(v) => set(f.name, v)}
              hint={blocked ?? f.hint}
              disabled={blocked !== null}
              maxLength={36}
              {...(error === null ? {} : { error })}
            />
          );
        })}
        {active === null ? null : (
          <div className="actions">
            <Button onClick={() => navigate(searchAddress(base, { ...search, filter: null }))}>Clear the filter</Button>
          </div>
        )}
      </fieldset>
      <SelectField
        label="Window"
        value={draft.window}
        choices={windows}
        onChange={(w) => setDraft((d) => ({ ...d, window: w }))}
        hint="On the time the database recorded each entry. A smaller window is a faster search."
      />
      {draft.window === "between" ? (
        <div className="trail-between">
          <TextField
            label="From"
            type="datetime-local"
            value={draft.from}
            onChange={(v) => setDraft((d) => ({ ...d, from: v }))}
            hint="Included, in your own time zone. Leave it empty to start at the first month that can be searched."
          />
          <TextField
            label="Until"
            type="datetime-local"
            value={draft.until}
            onChange={(v) => setDraft((d) => ({ ...d, until: v }))}
            hint="Left out, in your own time zone. Leave it empty to read up to now."
            {...(checked && untilError !== null ? { error: untilError } : {})}
          />
        </div>
      ) : null}
      <div className="actions">
        <Button kind="primary" submit={true}>
          Search
        </Button>
        <Link to={base}>Start again: every entry</Link>
      </div>
    </form>
  );
}

function Row({
  entry,
  explain,
  base,
}: {
  readonly entry: Shown;
  readonly explain: string | undefined;
  readonly base: string;
}) {
  return (
    <li className="row">
      <div className="row-line">
        <Icon name="trail" />
        <div className="row-main">
          <h3 className="row-title">
            <code>{entry.kind}</code>
          </h3>
          <p className="row-meta">
            <Time at={entry.recordedAt} exact="local" />, {entry.who}
          </p>
        </div>
        {entry.outcome === null ? null : (
          <div className="row-pills">
            <Pill tone={outcomeTone[entry.outcome]}>{outcomeWords[entry.outcome]}</Pill>
          </div>
        )}
      </div>
      <details className="row-details">
        <summary>Details</summary>
        <dl className="details">
          {explain === undefined ? null : (
            <>
              <dt>What it records</dt>
              <dd>{explain}</dd>
            </>
          )}
          <dt>Recorded</dt>
          <dd>
            <Time at={entry.recordedAt} exact="local" />
          </dd>
          <dt>Recorded, in UTC</dt>
          <dd>
            <Time at={entry.recordedAt} exact="utc" />
          </dd>
          <dt>Happened</dt>
          <dd>
            <Time at={entry.time} exact="local" />
          </dd>
          <dt>Happened, in UTC</dt>
          <dd>
            <Time at={entry.time} exact="utc" />
          </dd>
          {entry.details.map((d) => (
            <DetailRow key={d.label} detail={d} />
          ))}
          <dt>Facts</dt>
          <dd>
            {entry.facts.length === 0 ? (
              "None"
            ) : (
              <ul className="facts">
                {entry.facts.map((f) => (
                  <li key={f.name}>
                    <code>{f.name}</code>: {f.value}
                  </li>
                ))}
              </ul>
            )}
          </dd>
          {entry.sealed === null ? null : (
            <>
              <dt>Private fields</dt>
              <dd>
                {entry.sealed ? (
                  <>
                    <Pill tone="neutral">Sealed</Pill> Kept apart from the entry and never shown here. Opening them
                    needs a permission of its own, and is itself recorded.
                  </>
                ) : (
                  "None"
                )}
              </dd>
            </>
          )}
          <dt>Entry id</dt>
          <dd>
            <code>{entry.id}</code>
          </dd>
          <dt>Checksum (SHA-256)</dt>
          <dd>
            <code>{entry.sum}</code>
          </dd>
        </dl>
        {entry.narrow.length === 0 ? null : (
          <ul className="trail-narrow">
            {entry.narrow.map((n) => (
              <li key={n.filter}>
                <Link
                  to={searchAddress(base, {
                    filter: { name: n.filter, value: n.value },
                    window: "all",
                    from: null,
                    until: null,
                  })}
                >
                  {n.label}
                </Link>
              </li>
            ))}
          </ul>
        )}
      </details>
    </li>
  );
}

function DetailRow({ detail }: { readonly detail: Detail }) {
  return (
    <>
      <dt>{detail.label}</dt>
      <dd>{detail.value}</dd>
    </>
  );
}

/** settledWords say what a search found, for the live region that announces it. */
function settledWords(count: number, more: boolean, filtered: boolean): string {
  if (count === 0) {
    return filtered ? "No entry matches this search." : "No entry yet.";
  }
  return `${count} ${count === 1 ? "entry" : "entries"} found${more ? ", and older ones" : ""}.`;
}

/** List reads the trail for a search, a page at a time, newest first, and shows what has settled. query is the search as it is
 * sent, its window already fixed: every page of the search, the first and each older one, sends exactly it. onSettled hears
 * what the search found, or that it was refused. */
function List<N extends string>({
  base,
  search,
  query,
  load,
  kinds,
  wording,
  refused,
  onSettled,
}: {
  readonly base: string;
  readonly search: Search<N>;
  readonly query: Readonly<Record<string, string>>;
  readonly load: (
    query: Readonly<Record<string, string>>,
    cursor: string | undefined,
    signal: AbortSignal,
  ) => Promise<ShownPage>;
  readonly kinds: Kinds;
  readonly wording: Wording;
  readonly refused: (error: ApiError) => ReactNode;
  readonly onSettled: (words: string) => void;
}) {
  const [first, setFirst] = useState<ShownPage | null>(null);
  const read = useCallback(
    async (cursor: string | undefined, signal: AbortSignal) => {
      const page = await load(query, cursor, signal);
      if (cursor === undefined) {
        setFirst(page);
      }
      return { items: page.items, next: page.next };
    },
    [load, query],
  );
  const list = useKeyset(read);
  const explain = useMemo(
    () => new Map(kinds.state === "done" ? kinds.items.map((k) => [k.kind, k.explain] as const) : []),
    [kinds],
  );
  const filtered = search.filter !== null || search.window !== "all";
  const settled =
    list.state === "loading"
      ? null
      : list.state === "failed"
        ? "The search was not answered."
        : settledWords(list.items.length, list.more, filtered);
  useEffect(() => {
    if (settled !== null) {
      onSettled(settled);
    }
  }, [settled, onSettled]);
  if (list.state === "loading") {
    return <Loading what="the entries" />;
  }
  if (list.state === "failed") {
    return <Failure error={list.error} wording={wording} action={refused(list.error)} />;
  }
  return (
    <>
      {first === null ? null : (
        <p className="callout">
          Newest first. Entries newer than <Time at={first.settledBefore} exact="local" /> may still be arriving: work
          under way can add one recorded before them. What is older is final. Searchable from{" "}
          <Time at={first.searchableFrom} exact="utc" />.
        </p>
      )}
      {list.items.length === 0 ? (
        filtered ? (
          <EmptyState title="No entry matches this search">
            Widen the window, or clear the filter. <Link to={base}>Every entry</Link>
          </EmptyState>
        ) : (
          <EmptyState title="No entry yet">
            Each change, and each read of the trail, is recorded here as it happens.
          </EmptyState>
        )
      ) : (
        <>
          <ul className="rows" aria-label="Entries, newest first">
            {list.items.map((e) => (
              <Row key={e.id} entry={e} explain={explain.get(e.kind)} base={base} />
            ))}
          </ul>
          <ShowMore
            shown={list.items.length}
            more={list.more}
            reading={list.reading}
            failed={list.failed}
            onMore={list.readMore}
            label="Show older"
            after="older ones"
          />
        </>
      )}
    </>
  );
}

/** A search as it started: its address, and what it sends, with a window counted back from now fixed at that moment. */
type Started = { readonly key: string; readonly query: Readonly<Record<string, string>> };

function start<N extends string>(key: string, search: Search<N>): Started {
  return {
    key,
    query: {
      ...bounds(search, Date.now()),
      ...(search.filter === null ? {} : { [search.filter.name]: search.filter.value }),
    },
  };
}

/** TrailView is the search of a trail and its entries: the form, then the entries of the search the address names (query, the
 * address's query string). Both are drawn anew when the address changes, so Back shows the search it names. filters and load
 * are kept from one drawing to the next by the page. */
export function TrailView<N extends string>({
  base,
  filters,
  kinds,
  query,
  load,
  wording,
  refused = () => null,
}: {
  readonly base: string;
  readonly filters: readonly FilterSpec<N>[];
  readonly kinds: Kinds;
  readonly query: string;
  readonly load: (
    query: Readonly<Record<string, string>>,
    cursor: string | undefined,
    signal: AbortSignal,
  ) => Promise<ShownPage>;
  readonly wording: Wording;
  readonly refused?: (error: ApiError) => ReactNode;
}) {
  const search = useMemo(() => parseSearch(new URLSearchParams(query), filters), [query, filters]);
  const key = searchAddress(base, search);
  const formId = useId();
  const listId = useId();
  // The search the list reads, with its window fixed when it started: a new address starts another search, whose results then
  // take the focus and are announced.
  const [started, setStarted] = useState<Started>(() => start(key, search));
  const [status, setStatus] = useState("");
  const results = useRef<HTMLHeadingElement>(null);
  const moved = useRef(false);
  if (started.key !== key) {
    moved.current = true;
    setStarted(start(key, search));
  }
  const onSettled = useCallback((words: string) => {
    setStatus(words);
    if (moved.current) {
      moved.current = false;
      results.current?.focus();
    }
  }, []);
  const kindFilter =
    search.filter !== null && filters.some((f) => f.name === search.filter?.name && f.takes === "kind");
  // A kind is searched once the catalog says it is one; a catalog that could not be read leaves the server to say.
  const unknownKind =
    kindFilter && kinds.state === "done" && !kinds.items.some((k) => k.kind === search.filter?.value)
      ? search.filter?.value
      : undefined;
  return (
    <>
      <section className="section" aria-labelledby={formId}>
        <h2 id={formId}>Search</h2>
        <SearchForm key={key} base={base} filters={filters} kinds={kinds} search={search} />
      </section>
      <section className="section" aria-labelledby={listId}>
        <h2 id={listId} ref={results} tabIndex={-1}>
          Entries
        </h2>
        <p className="trail-results-status visually-hidden" role="status" aria-live="polite">
          {status}
        </p>
        {unknownKind !== undefined ? (
          <EmptyState title={`This trail has no kind named ${unknownKind}`}>
            Choose a kind from the list, or <Link to={base}>see every entry</Link>.
          </EmptyState>
        ) : kindFilter && kinds.state === "loading" ? (
          <Loading what="the kinds of entry" />
        ) : started.key === key ? (
          <List
            base={base}
            search={search}
            query={started.query}
            load={load}
            kinds={kinds}
            wording={{ ...searchWording, ...wording }}
            refused={refused}
            onSettled={onSettled}
          />
        ) : null}
      </section>
    </>
  );
}
