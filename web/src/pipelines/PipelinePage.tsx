import { useCallback, useState } from "react";
import { useParam, useQuery } from "../app/router.ts";
import { useRead } from "../app/useRead.ts";
import { Button } from "../kit/Button.tsx";
import { Card } from "../kit/Card.tsx";
import { EmptyState } from "../kit/EmptyState.tsx";
import { ErrorState } from "../kit/ErrorState.tsx";
import { Link } from "../kit/Link.tsx";
import { Loading } from "../kit/Loading.tsx";
import { Page } from "../kit/layout.tsx";
import { Notice } from "../kit/Notice.tsx";
import { RowList } from "../kit/RowList.tsx";
import { Tabs } from "../kit/Tabs.tsx";
import { Time } from "../kit/Time.tsx";
import { SampleBadge } from "../projects/parts.tsx";
import { pipelineAddress, pipelinesAddress, runAddress } from "./addresses.ts";
import { parseDefinition, sentenceOf } from "./definition.ts";
import { Editor } from "./Editor.tsx";
import type { PipelineDetail } from "./model.ts";
import { lights, ResultPill, resultWords } from "./parts.tsx";
import { pipelinesSource } from "./source.ts";

function Runs({ detail }: { readonly detail: PipelineDetail }) {
  const { latest, strip } = detail.row;
  const newestFirst = strip.map((r) => r.result).reverse();
  return (
    <Card title="Runs">
      {latest === null ? (
        <EmptyState title="No run yet">Start one, or push to the repository.</EmptyState>
      ) : (
        <RowList
          label={`Runs of ${detail.row.name}`}
          rows={newestFirst.map((status, i) => ({
            id: `run-${latest.number - i}`,
            light: lights[status],
            title: `Run ${latest.number - i}`,
            detail: resultWords[status].words,
            end: i === 0 ? <Time at={latest.at} relative={true} /> : undefined,
            to: runAddress(detail.row.name, latest.number - i),
          }))}
        />
      )}
    </Card>
  );
}

function Content({ detail }: { readonly detail: PipelineDetail }) {
  const query = useQuery();
  const tab = query.get("tab") === "runs" ? "runs" : "definition";
  const [notice, setNotice] = useState<string | null>(null);
  const parsed = parseDefinition(detail.text);
  const base = pipelineAddress(detail.row.name);
  return (
    <Page
      crumbs={[{ label: "Pipelines", to: pipelinesAddress }]}
      here={detail.row.name}
      title={detail.row.name}
      lead={parsed.ok ? sentenceOf(parsed.definition) : "The file cannot be read as a pipeline."}
      badge={
        <>
          {detail.row.latest === null ? null : <ResultPill status={detail.row.latest.status} />}
          <SampleBadge />
        </>
      }
      actions={
        <Button
          kind="primary"
          onClick={() =>
            setNotice("Sample data: no run was started. The server cannot start a run from this page yet.")
          }
        >
          Run
        </Button>
      }
    >
      {notice === null ? null : (
        <Notice tone="ok" onDismiss={() => setNotice(null)}>
          {notice}
        </Notice>
      )}
      <Tabs
        label={`${detail.row.name} sections`}
        current={tab}
        tabs={[
          {
            id: "runs",
            label: "Runs",
            to: `${base}?tab=runs`,
            ...(detail.row.latest === null ? {} : { count: detail.row.latest.number }),
          },
          { id: "definition", label: "Definition", to: base },
        ]}
      />
      {tab === "runs" ? (
        <Runs detail={detail} />
      ) : (
        <Editor
          key={detail.row.name}
          name={detail.row.name}
          saved={detail.text}
          onSave={(text) => pipelinesSource()?.save(detail.row.name, text)}
        />
      )}
    </Page>
  );
}

/** PipelinePage is one pipeline: one plain sentence about it, its runs, and its definition as a picture, the file, or both. The file is
 * in Git and wins; the page reads it and changes it in place. Reading a definition needs an operation the server does not have yet,
 * so the page is part of a build only with sample data on. */
export function PipelinePage() {
  const name = useParam("pipeline");
  const source = pipelinesSource();
  const load = useCallback(
    (signal: AbortSignal) => (source === null ? Promise.resolve(null) : source.get(name, signal)),
    [source, name],
  );
  const read = useRead(load);
  if (read.state === "loading") {
    return <Loading what="the pipeline" />;
  }
  if (read.state === "failed") {
    return <ErrorState error={read.error} />;
  }
  return read.value === null ? (
    <Page title="Pipeline not found">
      <EmptyState title="No pipeline has this name">
        <Link to={pipelinesAddress}>Back to all pipelines</Link>.
      </EmptyState>
    </Page>
  ) : (
    <Content detail={read.value} />
  );
}
