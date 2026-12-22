import { useCallback, useEffect, useState } from "react";
import { memberCall } from "../access/operatorCall.ts";
import type { Schemas } from "../api/contract.gen.ts";
import { useKeyset } from "../app/useKeyset.ts";
import { Button } from "../kit/Button.tsx";
import { EmptyState } from "../kit/EmptyState.tsx";
import { ErrorState } from "../kit/ErrorState.tsx";
import { FilterTabs } from "../kit/FilterTabs.tsx";
import { Loading } from "../kit/Loading.tsx";
import { Toolbar } from "../kit/layout.tsx";
import { SearchField } from "../kit/SearchField.tsx";
import { ShowMore } from "../kit/ShowMore.tsx";
import type { PipelineRow, Result } from "./model.ts";
import { keepShown, listEvery, usePoller } from "./poll.ts";
import { PipelineLine } from "./Row.tsx";
import { repositoryNameOf } from "./reads.ts";
import { useInView } from "./useInView.ts";
import { secondsOf } from "./words.ts";
import "./pipelines.css";

type Pipeline = Schemas["Pipeline"];
type Tab = "all" | "mine" | "failing" | "running";

const pageSize = 25;

const known: Readonly<Record<string, Result>> = {
  succeeded: "passed",
  failed: "failed",
  running: "running",
  queued: "queued",
};

function resultOf(status: string): Result {
  return known[status] ?? "canceled";
}

/** The rows that read their runs when the page opens, whatever the screen: the page makes a bounded number of requests when it opens
 * (WD-71), and the rows after these read theirs once the person scrolls. */
const firstReads = 2;

/** useScrolled says whether the person has scrolled, moved through the page with the keyboard or wheeled, once. */
function useScrolled(): boolean {
  const [scrolled, setScrolled] = useState(false);
  useEffect(() => {
    const on = () => setScrolled(true);
    const events = ["scroll", "wheel", "keydown", "touchmove"] as const;
    for (const e of events) {
      window.addEventListener(e, on, { once: true, passive: true });
    }
    return () => {
      for (const e of events) {
        window.removeEventListener(e, on);
      }
    };
  }, []);
  return scrolled;
}

/** Line reads the newest runs of one pipeline once its row is in view, and hands the row it makes to the list, which counts and
 * filters by the rows it has read. */
function baseOf(pipeline: Pipeline): PipelineRow {
  return {
    name: pipeline.name,
    repository: repositoryNameOf(pipeline.repository_url),
    file: pipeline.definition_path,
    project: null,
    starts: null,
    mine: false,
    latest: null,
    strip: [],
  };
}

function rowOf(pipeline: Pipeline, flights: readonly Schemas["Flight"][], me: string): PipelineRow {
  const newest = flights[0];
  return {
    ...baseOf(pipeline),
    mine: flights.some((f) => f.started_by.kind === "person" && f.started_by.id === me),
    latest:
      newest === undefined
        ? null
        : { status: resultOf(newest.status), number: newest.number, at: newest.created_at, id: newest.id },
    strip: flights.map((f) => ({ result: resultOf(f.status), seconds: secondsOf(f) })).reverse(),
  };
}

/** Line reads the newest runs of one pipeline once its row is in view, and hands the row it makes to the list, which counts and
 * filters by the rows it has read. */
function Line({
  slug,
  me,
  pipeline,
  onRow,
  onFailed,
  may,
}: {
  readonly slug: string;
  readonly me: string;
  readonly pipeline: Pipeline;
  readonly onRow: (row: PipelineRow) => void;
  readonly onFailed: (name: string, failed: boolean) => void;
  /** Whether this row may read its runs now: the first rows may at once, the others once the person has scrolled. */
  readonly may: boolean;
}) {
  const [ref, seen, visible] = useInView();
  const [row, setRow] = useState<PipelineRow | null>(null);
  const [failed, setFailed] = useState(false);
  const [round, setRound] = useState(0);
  const read = useCallback(
    async (signal: AbortSignal) => {
      const { data } = await memberCall(
        "pipelinesListFlights",
        { path: { organization: slug, pipeline: pipeline.name }, query: { limit: 10 } },
        signal,
      );
      const made = rowOf(pipeline, data.items, me);
      setRow(made);
      setFailed(false);
      onFailed(pipeline.name, false);
      onRow(made);
    },
    [slug, pipeline, me, onRow, onFailed],
  );
  useEffect(() => {
    // A row is read once it is seen, and read again when the person asks (round counts the asks).
    if ((!seen || !may) && round === 0) {
      return undefined;
    }
    const stop = new AbortController();
    read(stop.signal).catch(() => {
      if (!stop.signal.aborted) {
        setFailed(true);
        onFailed(pipeline.name, true);
      }
    });
    return () => stop.abort();
  }, [seen, may, read, pipeline, onFailed, round]);
  // A row on the screen is read again now and then, so that it says how its pipeline stands: the rows off it wait.
  usePoller(
    async (signal) => {
      await read(signal);
      return listEvery;
    },
    row !== null && visible,
    listEvery,
    keepShown,
  );
  return (
    <PipelineLine
      row={row ?? baseOf(pipeline)}
      linked={row !== null || !failed}
      reading={row === null && !failed}
      failed={failed && row === null}
      onRetry={() => setRound(round + 1)}
      innerRef={ref}
    />
  );
}

function inTab(r: PipelineRow | undefined, tab: Tab): boolean {
  switch (tab) {
    case "all":
      return true;
    case "mine":
      return r?.mine === true;
    case "failing":
      return r?.latest?.status === "failed";
    default:
      return r?.latest?.status === "running";
  }
}

function Loaded({ slug, me, onRetry }: { readonly slug: string; readonly me: string; readonly onRetry: () => void }) {
  const load = useCallback(
    async (cursor: string | undefined, signal: AbortSignal) => {
      const { data } = await memberCall(
        "pipelinesListPipelines",
        { path: { organization: slug }, query: { ...(cursor === undefined ? {} : { cursor }), limit: pageSize } },
        signal,
      );
      return { items: data.items.filter((p) => !p.archived), next: data.next_cursor };
    },
    [slug],
  );
  const list = useKeyset(load);
  const [rows, setRows] = useState<Readonly<Record<string, PipelineRow>>>({});
  const [tab, setTab] = useState<Tab>("all");
  const [query, setQuery] = useState("");
  const scrolled = useScrolled();
  const [broken, setBroken] = useState<ReadonlySet<string>>(new Set());
  const onFailed = useCallback(
    (name: string, failed: boolean) =>
      setBroken((all) => {
        const next = new Set(all);
        if (failed) {
          next.add(name);
        } else {
          next.delete(name);
        }
        return next;
      }),
    [],
  );
  const onRow = useCallback((r: PipelineRow) => setRows((all) => ({ ...all, [r.name]: r })), []);
  if (list.state === "loading") {
    return <Loading what="the pipelines" />;
  }
  if (list.state === "failed") {
    return <ErrorState error={list.error} action={<Button onClick={onRetry}>Try again</Button>} />;
  }
  const q = query.toLowerCase();
  const shown = list.items.filter(
    (p) => `${p.name} ${repositoryNameOf(p.repository_url)}`.toLowerCase().includes(q) && inTab(rows[p.name], tab),
  );
  const read = Object.keys(rows).length;
  const count = (t: Tab) => list.items.filter((p) => inTab(rows[p.name], t)).length;
  return (
    <>
      <Toolbar>
        <FilterTabs<Tab>
          label="Which pipelines"
          value={tab}
          onChange={setTab}
          options={[
            { id: "all", label: "All", count: list.items.length },
            { id: "mine", label: "Mine" },
            { id: "failing", label: "Failing", count: count("failing"), light: "failed" },
            { id: "running", label: "Running", count: count("running"), light: "running" },
          ]}
        />
        <div className="field grow">
          <SearchField label="Filter by name or repository" value={query} onChange={setQuery} />
        </div>
      </Toolbar>
      {list.more && (query !== "" || tab !== "all") ? (
        <p className="muted" role="status">
          {`The search and the tabs cover the ${list.items.length} pipelines loaded so far. Show more to search the rest.`}
        </p>
      ) : null}
      {tab === "all" && broken.size === 0 ? null : (
        <p className="muted">
          {`Counts and these tabs use the ${read} of ${list.items.length} pipelines whose runs have been read: a row's runs are read when it comes into view.`}
          {broken.size === 0 ? "" : ` ${broken.size} could not be read and are not counted.`}
        </p>
      )}
      {list.items.length === 0 ? (
        <EmptyState title="No pipelines yet">
          A pipeline is a file in a repository. Add one and it is listed here.
        </EmptyState>
      ) : shown.length === 0 ? (
        <EmptyState title="No pipeline matches">Clear the filter, or choose another tab.</EmptyState>
      ) : (
        <ul className="pl-list" aria-label="Pipelines" data-kit="focal" data-weight="focal" data-focal="">
          {shown.map((p, n) => (
            <Line
              key={p.id}
              slug={slug}
              me={me}
              pipeline={p}
              onRow={onRow}
              onFailed={onFailed}
              may={scrolled || n < firstReads}
            />
          ))}
        </ul>
      )}
      {list.items.length === 0 ? null : (
        <p className="muted">Each bar is one run, newest last. A taller bar took longer.</p>
      )}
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

/** RealList is the pipelines the server lists, a page at a time. Each row reads its own newest runs when it is seen, so the list
 * neither stops at the first page nor starts a read for every pipeline at once. */
export function RealList({ slug, me }: { readonly slug: string; readonly me: string }) {
  const [round, setRound] = useState(0);
  return <Loaded key={round} slug={slug} me={me} onRetry={() => setRound(round + 1)} />;
}
