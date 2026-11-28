import { useCallback, useState } from "react";
import { type RunDetail } from "../api";
import { Empty, ErrorBox, Link } from "../components/ui";
import { clock, refLabel, shortSha } from "../format";
import { useLoad } from "../guided/useLoad";
import { DivLoading, DivPage, SpanFaintSmall, SpanMono } from "../kit/bits";
import { Button, PageHead, Sheet } from "../kit/layout";
import { Chip, StateChip, stateOf } from "../kit/Status";
import { historyAdminApi, type ArchivedView } from "../historyApi";
import { terms } from "../terms";

const size = (n: number) => (n < 1024 ? `${n} B` : n < 1 << 20 ? `${(n / 1024).toFixed(1)} KiB` : `${(n / (1 << 20)).toFixed(1)} MiB`);

/** A Flight that was pruned and kept as a bundle, opened read-only from the bundle's head: what ran, in what order,
 * what was decided, and the log of each step on request. Nothing here can be changed. */
export function ArchivedRunPage({ id }: { id: string }) {
  const view = useLoad<ArchivedView>(useCallback(() => historyAdminApi.archived(id), [id]));
  const v = view.data;
  const x = v?.index;
  const run = (v?.run ?? null) as Partial<RunDetail> | null;
  return (
    <DivPage>
      <PageHead eyebrow={<>{terms().say("{Runs}")} · archive</>}
        title={x ? terms().say(`{Run} #${x.number} of ${x.project}`) : terms().say("Archived {run}")}
        badge={x && <> <Chip tone="warn">Archived</Chip></>}
        sentence={terms().say("This {run} was pruned and kept as a bundle. It is read-only: it cannot be re-run, resumed or changed.")}
        actions={x && <>
          <a className="btn btn-sm" href={`/api/v1/archive/${encodeURIComponent(id)}/bundle?raw=1`} download>Download the bundle</a>
        </>} />
      <ErrorBox error={view.error} />
      {view.loading && !v && <DivLoading>Opening the bundle…</DivLoading>}
      {v && x && (
        <>
          <Sheet title="From the index" actions={<StateChip state={stateOf(x.status as never)}>{x.status}</StateChip>}>
            <dl className="sh-b kv">
              <dt>{terms().say("{Project}")}</dt><dd><Link href={`/projects/${encodeURIComponent(x.project)}/pipeline`}>{x.project}</Link></dd>
              <dt>Started by</dt><dd>{x.actor || "unknown"}{x.event ? ` (${x.event})` : ""}</dd>
              <dt>Where</dt><dd>{refLabel(x) || "no branch or tag"}{x.sha ? ` · ${shortSha(x.sha)}` : ""}{x.pipeline_file ? ` · ${x.pipeline_file}` : ""}</dd>
              <dt>Created</dt><dd>{clock(x.created_at)}</dd>
              <dt>Archived</dt><dd>{x.archived_at ? clock(x.archived_at) : "unknown"}</dd>
              <dt>Bundle</dt><dd><SpanMono>sha256:{x.bundle_digest.slice(0, 16)}…</SpanMono> · {size(x.bundle_bytes)}</dd>
            </dl>
          </Sheet>
          <Steps id={id} view={v} run={run} />
          <Sheet title="Events and decisions" actions={<SpanFaintSmall>{v.events.length} events · {v.decisions.length} decisions · {v.tests.length} test reports</SpanFaintSmall>}>
            <ul className="sh-b">
              {v.decisions.map((d, i) => <li key={i}><SpanMono>{String(d.trigger ?? "")}</SpanMono> {String(d.decision ?? "")}: {String(d.reason ?? "")}</li>)}
              {v.decisions.length === 0 && <li className="faint">No trigger decision was kept with this bundle.</li>}
            </ul>
            {v.audit.length > 0 && (
              <details><summary>{v.audit.length} logbook entries about this {terms().say("{run}")}</summary>
                <pre className="mono small">{v.audit.map((a) => JSON.stringify(a)).join("\n")}</pre>
              </details>
            )}
          </Sheet>
        </>
      )}
      {!view.loading && !v && !view.error && <Empty title="No such archived Flight" />}
    </DivPage>
  );
}

function Steps({ id, view, run }: { id: string; view: ArchivedView; run: Partial<RunDetail> | null }) {
  const steps = run?.step_list ?? [];
  const names = steps.length ? steps.map((s) => ({ id: s.id, status: s.status })) : Object.keys(view.log_lines).map((s) => ({ id: s, status: "" }));
  const [open, setOpen] = useState("");
  return (
    <Sheet title="Steps" actions={<SpanFaintSmall>Logs are read from the bundle when asked for.</SpanFaintSmall>}>
      <div className="card card-flush tablewrap">
        <table className="table">
          <thead><tr><th scope="col">Step</th><th scope="col">Result</th><th scope="col">Log lines</th><th scope="col"><span className="visually-hidden">Open</span></th></tr></thead>
          <tbody>
            {names.map((s) => {
              const lines = Object.values(view.log_lines[s.id] ?? {}).reduce((a, b) => a + b, 0);
              return (
                <tr key={s.id}>
                  <td><SpanMono>{s.id}</SpanMono></td>
                  <td>{s.status ? <StateChip state={stateOf(s.status as never)}>{s.status}</StateChip> : <span className="faint">not kept</span>}</td>
                  <td>{lines.toLocaleString()}</td>
                  <td>{lines > 0 && <Button sm onClick={() => setOpen(open === s.id ? "" : s.id)} aria-label={`${open === s.id ? "Hide" : "Show"} the log of ${s.id}`}>{open === s.id ? "Hide log" : "Show log"}</Button>}</td>
                </tr>
              );
            })}
            {names.length === 0 && <tr><td colSpan={4} className="faint">The bundle holds no step.</td></tr>}
          </tbody>
        </table>
      </div>
      {open && <StepLog id={id} step={open} />}
    </Sheet>
  );
}

function StepLog({ id, step }: { id: string; step: string }) {
  const log = useLoad(useCallback(() => historyAdminApi.archivedLogs(id, step), [id, step]));
  return (
    <div className="sh-b">
      <ErrorBox error={log.error} />
      {log.loading && !log.data && <DivLoading>Reading the log…</DivLoading>}
      {/* eslint-disable-next-line jsx-a11y/no-noninteractive-tabindex -- a scrolling region must be reachable with the keyboard */}
      {log.data && <pre className="mono small" role="region" aria-label={`Log of ${step}`} tabIndex={0} style={{ maxHeight: 360, overflow: "auto" }}>{log.data.lines.map((l) => l.text).join("\n") || "(empty)"}</pre>}
      {log.data && log.data.lines.length >= 500 && <SpanFaintSmall>The first 500 lines. Download the bundle for the rest.</SpanFaintSmall>}
    </div>
  );
}

export default ArchivedRunPage;
