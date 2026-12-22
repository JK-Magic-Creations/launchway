import { useCallback, useState } from "react";
import { memberSession, useOrganizationSlug } from "../access/memberSession.ts";
import { useRead } from "../app/useRead.ts";
import { useMayChange } from "../app/viewer.ts";
import { Button } from "../kit/Button.tsx";
import { EmptyState } from "../kit/EmptyState.tsx";
import { ErrorState } from "../kit/ErrorState.tsx";
import { FilterTabs } from "../kit/FilterTabs.tsx";
import { navigate } from "../kit/Link.tsx";
import { Loading } from "../kit/Loading.tsx";
import { Page, Toolbar } from "../kit/layout.tsx";
import { SearchField } from "../kit/SearchField.tsx";
import { SampleBadge } from "../projects/parts.tsx";
import { newPipelineAddress } from "./addresses.ts";
import type { PipelineRow, Result } from "./model.ts";
import { RealList } from "./RealList.tsx";
import { PipelineLine } from "./Row.tsx";
import { pipelinesSource } from "./source.ts";
import "./pipelines.css";

type Tab = "all" | "mine" | "failing" | "running" | "waiting";

/** What needs a person comes first: what failed, then what waits for one, then what runs. */
const order: readonly Result[] = ["failed", "waiting", "running", "queued", "canceled", "passed"];

function rank(r: PipelineRow): number {
  return r.latest === null ? order.length : order.indexOf(r.latest.status);
}

function inTab(r: PipelineRow, tab: Tab): boolean {
  switch (tab) {
    case "all":
      return true;
    case "mine":
      return r.mine;
    case "failing":
      return r.latest?.status === "failed";
    case "running":
      return r.latest?.status === "running";
    default:
      return r.latest?.status === "waiting";
  }
}

function List({ rows, linked }: { readonly rows: readonly PipelineRow[]; readonly linked: boolean }) {
  const [tab, setTab] = useState<Tab>("all");
  const [query, setQuery] = useState("");
  const count = (t: Tab) => rows.filter((r) => inTab(r, t)).length;
  const q = query.toLowerCase();
  const shown = rows
    .filter((r) => inTab(r, tab) && `${r.name} ${r.repository} ${r.project ?? ""}`.toLowerCase().includes(q))
    .sort((a, b) => rank(a) - rank(b));
  return (
    <>
      <Toolbar>
        <FilterTabs<Tab>
          label="Which pipelines"
          value={tab}
          onChange={setTab}
          options={[
            { id: "all", label: "All", count: rows.length },
            { id: "mine", label: "Mine" },
            { id: "failing", label: "Failing", count: count("failing"), light: "failed" },
            { id: "running", label: "Running", count: count("running"), light: "running" },
            ...(count("waiting") > 0
              ? [
                  {
                    id: "waiting" as const,
                    label: "Waiting for approval",
                    count: count("waiting"),
                    light: "hold" as const,
                  },
                ]
              : []),
          ]}
        />
        <div className="field grow">
          <SearchField label="Filter by name, repository or project" value={query} onChange={setQuery} />
        </div>
      </Toolbar>
      {shown.length === 0 ? (
        <EmptyState title={rows.length === 0 ? "No pipelines yet" : "No pipeline matches"}>
          {rows.length === 0
            ? "A pipeline is a file in a repository. Add one and it is listed here."
            : "Clear the filter, or choose another tab."}
        </EmptyState>
      ) : (
        <ul className="pl-list" aria-label="Pipelines" data-kit="focal" data-weight="focal" data-focal="">
          {shown.map((r) => (
            <PipelineLine key={r.name} row={r} linked={linked} />
          ))}
        </ul>
      )}
    </>
  );
}

function Reader({ slug }: { readonly slug: string }) {
  const source = pipelinesSource();
  const session = memberSession.useSession();
  const me = session.state === "signed-in" ? session.me.member : "";
  const load = useCallback(
    (signal: AbortSignal) => (source === null ? Promise.resolve([]) : source.list(signal)),
    [source],
  );
  const read = useRead(load);
  if (source === null) {
    return <RealList slug={slug} me={me} />;
  }
  if (read.state === "loading") {
    return <Loading what="the pipelines" />;
  }
  if (read.state === "failed") {
    return <ErrorState error={read.error} />;
  }
  return <List rows={read.value} linked={true} />;
}

/** PipelinesList is every pipeline of the Organization, with how each is doing and its last ten runs. The server's own list is what a
 * production build shows; with sample data on, the rows also name their project and what starts them, and open the pipeline's page. */
export function PipelinesList() {
  const slug = useOrganizationSlug();
  const may = useMayChange();
  if (slug === null) {
    return null;
  }
  return (
    <Page
      title="Pipelines"
      lead="Each pipeline is a file in one of your repositories."
      {...(may
        ? {
            actions: (
              <Button kind="primary" onClick={() => navigate(newPipelineAddress)}>
                + New pipeline
              </Button>
            ),
          }
        : {})}
      {...(pipelinesSource() === null ? {} : { badge: <SampleBadge /> })}
    >
      <Reader slug={slug} />
    </Page>
  );
}
