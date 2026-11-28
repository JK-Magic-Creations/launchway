import { useEffect, useMemo, useState } from "react";
import type { RunSummary } from "../../api";
import { browseApi, codeHref, commitHref, commitsHref, type CommitEntry } from "../../browseApi";
import { SignatureBadge, useSignatures } from "../../components/Signature";
import { EmptyState } from "../../kit/layout";
import { Status, stateOf } from "../../kit/Status";
import { navigate } from "../../router";
import { Link } from "../../components/ui";
import { Breadcrumb, CopyButton, IconAction, MsgLink, RefSwitcher, RepoFrame, useQuery, useRepo } from "./common";
import { useLinked, useProjectRuns } from "./linked";
import { BtnSm, DivLoading, SpanMono } from "../../kit/bits";

/** The day a commit belongs to, in the reader's own time: "Today", "Yesterday" or the date. */
export function dayOf(iso: string, now = Date.now()): string {
  const d = new Date(iso);
  const key = (t: Date) => `${t.getFullYear()}-${String(t.getMonth() + 1).padStart(2, "0")}-${String(t.getDate()).padStart(2, "0")}`;
  const today = new Date(now);
  const yest = new Date(now - 86400000);
  const k = key(d);
  return k === key(today) ? "Today" : k === key(yest) ? "Yesterday" : k;
}

/** Group commits (newest first) by day, keeping their order. */
export function groupByDay(items: CommitEntry[], now = Date.now()): { day: string; items: CommitEntry[] }[] {
  const out: { day: string; items: CommitEntry[] }[] = [];
  for (const c of items) {
    const day = dayOf(c.authored_at, now);
    const last = out[out.length - 1];
    if (last && last.day === day) last.items.push(c); else out.push({ day, items: [c] });
  }
  return out;
}

const WINDOWS: [string, string, number][] = [["", "Any time", 0], ["1", "Last day", 1], ["7", "Last week", 7], ["30", "Last 30 days", 30]];

/** The commits of one branch or tag, like a code host's history: the default branch first, grouped by day, with who made
 * each, whether it is signed, how the Flight for it went, and the ways on: copy its name, open it, browse the files at it. */
export function CommitsPage({ path }: { path: string }) {
  const q = useQuery();
  const { repo } = useRepo(path);
  const linked = useLinked(path);
  const runs = useProjectRuns(linked.project, 20000);
  const ref = q.get("ref") ?? undefined;
  const p = q.get("path") ?? "";
  const [limit, setLimit] = useState(50);
  const [items, setItems] = useState<CommitEntry[] | null>(null);
  const [shownRef, setShownRef] = useState(ref ?? "");
  const [error, setError] = useState<unknown>(null);
  const [author, setAuthor] = useState("");
  const [window_, setWindow] = useState("");
  const [opened] = useState(Date.now);
  useEffect(() => {
    let alive = true;
    browseApi.commits(path, ref, p || undefined, limit).then((r) => { if (alive) { setItems(r.items); setShownRef(r.ref); setError(null); } }).catch((e) => alive && setError(e));
    return () => { alive = false; };
  }, [path, ref, p, limit]);
  const current = shownRef || repo?.default_branch || "main";
  const authors = useMemo(() => [...new Set((items ?? []).map((c) => c.author))].sort((a, b) => a.localeCompare(b)), [items]);
  const shown = useMemo(() => {
    const days = Number(window_) || 0;
    const since = days ? opened - days * 86400000 : 0;
    return (items ?? []).filter((c) => (!author || c.author === author) && (!since || Date.parse(c.authored_at) >= since));
  }, [items, author, window_, opened]);
  const sigs = useSignatures(path, shown.map((c) => c.sha));
  const flightOf = useMemo(() => {
    const m = new Map<string, RunSummary>();
    for (const r of runs.data ?? []) if (r.sha && !m.has(r.sha)) m.set(r.sha, r);
    return m;
  }, [runs.data]);
  const groups = useMemo(() => groupByDay(shown), [shown]);
  const setPath = (v: string) => navigate(commitsHref(path, ref, v.trim() || undefined));
  return (
    <RepoFrame path={path} tab="commits" title={p ? `History of ${p.split("/").pop()}` : "Commits"} error={error}
      sentence={p ? <>The commits that changed <SpanMono>{p}</SpanMono>{" "}on <SpanMono>{current}</SpanMono>.</> : <>The newest commits on <SpanMono>{current}</SpanMono>.</>}
      actions={<RefSwitcher repo={path} current={current} onPick={(r) => navigate(commitsHref(path, r, p || undefined))} />}>
      <div className="rl-toolbar" role="group" aria-label="Filter the commits">
        <label className="visually-hidden" htmlFor="cm-author">Author</label>
        <select id="cm-author" value={author} onChange={(e) => setAuthor(e.target.value)}>
          <option value="">Author: anyone</option>
          {authors.map((a) => <option key={a} value={a}>{a}</option>)}
        </select>
        <label className="visually-hidden" htmlFor="cm-when">Time</label>
        <select id="cm-when" value={window_} onChange={(e) => setWindow(e.target.value)}>
          {WINDOWS.map(([v, l]) => <option key={v} value={v}>{l}</option>)}
        </select>
        <label className="visually-hidden" htmlFor="cm-path">Path</label>
        <input id="cm-path" className="rl-find" type="search" placeholder="Only commits that changed a path" defaultValue={p} key={p}
          onKeyDown={(e) => { if (e.key === "Enter") setPath(e.currentTarget.value); }} onBlur={(e) => { if (e.currentTarget.value !== p) setPath(e.currentTarget.value); }} />
      </div>
      {p && <div className="code-bar"><Breadcrumb repo={path} refName={current} path={p} /></div>}
      {items && shown.length === 0 && <EmptyState title="No commits here">{items.length === 0 ? (p ? `Nothing named ${p} has been changed on ${current}.` : "This branch has no commits yet.") : "No loaded commit matches the author and time chosen."}</EmptyState>}
      {groups.map((g) => (
        <section key={g.day} className="card" aria-label={`Commits of ${g.day}`}>
          <h3 className="h-sm commit-day">{g.day} <span className="faint small">{g.items.length} {g.items.length === 1 ? "commit" : "commits"}</span></h3>
          <ul className="commit-list">
            {g.items.map((c) => {
              const fl = flightOf.get(c.sha);
              return (
                <li key={c.sha}>
                  <span><MsgLink href={commitHref(path, c.sha)} text={c.subject || "(no message)"} /><SignatureBadge result={sigs[c.sha]} quiet /></span>
                  <span className="commit-who faint small">{c.author}{c.committer !== c.author ? ` (committed by ${c.committer})` : ""}</span>
                  <span className="commit-flight">{fl ? <Link href={`/runs/${fl.id}`}><Status state={stateOf(fl.status)} /> <span className="faint small">#{fl.number}</span></Link> : null}</span>
                  <time className="commit-when faint small" dateTime={c.authored_at}>{new Date(c.authored_at).toLocaleTimeString([], { hour: "2-digit", minute: "2-digit" })}{c.parents > 1 ? ", a merge" : ""}</time>
                  <span className="commit-side">
                    <Link href={commitHref(path, c.sha)} className="mono">{c.sha.slice(0, 8)}</Link>
                    <CopyButton text={c.sha} what={`the commit name ${c.sha.slice(0, 8)}`} label="Copy the commit name" icon="copy" />
                    <IconAction icon="raw" label={`Browse files at ${c.sha.slice(0, 8)}`} href={codeHref(path, c.sha, p || undefined)} />
                  </span>
                </li>
              );
            })}
          </ul>
        </section>
      ))}
      {items && items.length >= limit && limit < 200 && <p className="code-more"><BtnSm onClick={() => setLimit(Math.min(limit * 2, 200))}>Show older commits</BtnSm></p>}
      {items && items.length >= 200 && <p className="faint small code-note">The newest 200 commits are shown. To go further back, clone the repository or open an older commit and look there.</p>}
      {!items && !error && <DivLoading>Loading…</DivLoading>}
    </RepoFrame>
  );
}
