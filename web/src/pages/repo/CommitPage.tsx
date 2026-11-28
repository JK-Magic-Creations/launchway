import { useEffect, useState } from "react";
import { SignatureBadge, useSignatures } from "../../components/Signature";
import { browseApi, codeHref, commitHref, commitsHref, type CommitEntry, type RunBrief } from "../../browseApi";
import { Link } from "../../components/ui";
import { Status, stateOf } from "../../kit/Status";
import type { FileChange } from "../../pullsApi";
import { ChangedFiles } from "./ChangedFiles";
import { CopyButton, RepoFrame, when } from "./common";
import { useLinked, useProjectRuns } from "./linked";
import type { RunStatus, RunSummary } from "../../api";
import { terms } from "../../terms";
import { DivLoading, SpanFaint, SpanFaintSmall, SpanMono } from "../../kit/bits";

/** One commit: its message, who made it, its parents, the runs started for it and the files it changed. */
export function CommitPage({ path, sha }: { path: string; sha: string }) {
  const [c, setC] = useState<CommitEntry | null>(null);
  const sigs = useSignatures(path, c ? [c.sha] : []);
  const [runs, setRuns] = useState<RunBrief[]>([]);
  const [diff, setDiff] = useState<{ files: FileChange[]; total: number; additions: number; deletions: number; truncated: boolean } | null>(null);
  const [error, setError] = useState<unknown>(null);
  useEffect(() => {
    let alive = true;
    browseApi.commit(path, sha).then((r) => {
      if (!alive) return;
      setC(r.commit); setRuns(r.runs);
      return browseApi.diff(path, r.commit.parent_shas[0] ?? "root", r.commit.sha).then((d) => alive && setDiff(d));
    }).catch((e) => alive && setError(e));
    return () => { alive = false; };
  }, [path, sha]);
  const linked = useLinked(path);
  const summaries = useProjectRuns(linked.project, 30000).data;
  const [subject, ...rest] = (c?.message ?? "").split("\n");
  const body = rest.join("\n").trim();
  return (
    <RepoFrame path={path} tab="commits" title={c ? subject || "(no message)" : `Commit ${sha.slice(0, 8)}`} error={error}
      sentence={c ? <>{c.author} committed <time dateTime={c.authored_at}>{when(c.authored_at)}</time>.</> : undefined}
      actions={c && <><Link href={codeHref(path, c.sha)} className="btn">Browse files</Link><Link href={commitsHref(path, c.sha)} className="btn">History</Link></>}>
      {c && (
        <section className="card commit-head" aria-label="Commit">
          {body && <pre className="commit-body">{body}</pre>}
          <dl className="kvlist">
            <dt>Commit</dt><dd><SpanMono>{c.sha}</SpanMono> <CopyButton text={c.sha} what="the commit name" /></dd>
            <dt>Signature</dt><dd>{sigs[c.sha] ? <SignatureBadge result={sigs[c.sha]} /> : <SpanFaint>not known</SpanFaint>}</dd>
            <dt>Author</dt><dd>{c.author}, <time dateTime={c.authored_at}>{new Date(c.authored_at).toUTCString()}</time></dd>
            {c.committer !== c.author && <><dt>Committed by</dt><dd>{c.committer}, <time dateTime={c.committed_at}>{new Date(c.committed_at).toUTCString()}</time></dd></>}
            <dt>{c.parent_shas.length > 1 ? "Parents" : "Parent"}</dt>
            <dd>{c.parent_shas.length === 0 ? "None: the first commit" : c.parent_shas.map((p, i) => <span key={p}>{i > 0 && ", "}<Link href={commitHref(path, p)} className="mono">{p.slice(0, 8)}</Link></span>)}</dd>
          </dl>
        </section>
      )}
      {c && (
        <section className="card" aria-label={terms().say("{Runs} for this commit")}>
          <h2 className="h-sm">{terms().say("{Runs} for this commit")}</h2>
          {runs.length === 0 ? <p className="faint small">{terms().say("No {run} was started for this commit.")}</p> : (
            <ul className="rowlist">
              {runs.map((r) => <li key={r.id}><Status state={stateOf(r.status as RunStatus)} /> <Link href={`/runs/${r.id}`}>{r.project} #{r.number}</Link> <SpanFaintSmall>{r.pipeline}, {r.status}</SpanFaintSmall><Findings run={summaries?.find((x) => x.id === r.id)} /></li>)}
            </ul>
          )}
        </section>
      )}
      {c && diff && (
        <>
          <h2 className="h-sm">{diff.total} {diff.total === 1 ? "file" : "files"} changed <span className="pr-add">+{diff.additions}</span> <span className="pr-del">-{diff.deletions}</span></h2>
          <ChangedFiles repo={path} from={c.parent_shas[0] ?? "root"} to={c.sha} files={diff.files} total={diff.total} truncated={diff.truncated} />
        </>
      )}
      {!c && !error && <DivLoading>Loading…</DivLoading>}
    </RepoFrame>
  );
}

/** What the security checks of a Flight found, as a line with the way to the details. */
function Findings({ run }: { run?: RunSummary }) {
  const c = run?.findings;
  if (!run || !c) return null;
  return <> <Link href={`/runs/${run.id}?tab=security`}>{c.total === 0 ? "no findings" : `${c.total} ${c.total === 1 ? "finding" : "findings"}${c.critical + c.high ? `, ${c.critical + c.high} serious` : ""}`}</Link></>;
}
