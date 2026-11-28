import { useCallback, useEffect, useRef, useState } from "react";
import { Empty, ErrorBox, Link } from "../components/ui";
import { clock } from "../format";
import { announce } from "../kit/announce";
import { BtnPrimary, DivPage, LabelField, SpanFaintSmall, SpanMono } from "../kit/bits";
import { Button, PageHead, Sheet } from "../kit/layout";
import { searchLogs, type LogHit, type LogSearchDone } from "../historyApi";
import { terms } from "../terms";
import { useUrlState } from "../urlState";

/** Searches the logs of recent Flights for a text. The search is bounded on purpose (the newest Flights in a window of
 * days, a most number of matches), and the page says when it stopped at a bound, so a quiet result is never read as
 * "nowhere". */
export function LogSearchPage() {
  const [q, setQ] = useUrlState("q", "");
  const [project, setProject] = useUrlState("project", "");
  const [branch, setBranch] = useUrlState("branch", "");
  const [days, setDays] = useUrlState("days", "7");
  const [draft, setDraft] = useState({ q, project, branch, days });
  const [hits, setHits] = useState<LogHit[]>([]);
  const [done, setDone] = useState<LogSearchDone | null>(null);
  const [running, setRunning] = useState(false);
  const [error, setError] = useState<unknown>(null);
  const abort = useRef<AbortController | null>(null);

  const run = useCallback(async (s: { q: string; project: string; branch: string; days: string }) => {
    abort.current?.abort();
    if (s.q.trim().length < 2) { setHits([]); setDone(null); return; }
    const ctl = new AbortController();
    abort.current = ctl;
    setHits([]); setDone(null); setError(null); setRunning(true);
    const got: LogHit[] = [];
    try {
      const d = await searchLogs({ q: s.q.trim(), project: s.project.trim(), branch: s.branch.trim(), days: Number(s.days) || 7 }, (h) => { got.push(h); if (got.length % 20 === 0) setHits(got.slice()); }, ctl.signal);
      setHits(got.slice()); setDone(d);
      announce(`${d.matches} ${d.matches === 1 ? "match" : "matches"} in ${d.runs_searched} ${terms().say("{runs}")}.`);
    } catch (e) { if (!ctl.signal.aborted) setError(e); } finally { if (abort.current === ctl) setRunning(false); }
  }, []);
  useEffect(() => {
    const t = setTimeout(() => void run({ q, project, branch, days }), 0);
    return () => { clearTimeout(t); abort.current?.abort(); };
  }, [run, q, project, branch, days]);

  const go = (e: React.FormEvent) => {
    e.preventDefault();
    setQ(draft.q.trim(), "push"); setProject(draft.project.trim()); setBranch(draft.branch.trim()); setDays(draft.days || "7");
  };
  return (
    <DivPage>
      <PageHead eyebrow="Activity" title="Search logs"
        sentence={terms().say("Find a line of output in the logs of the newest {runs}: an error message, a version, a host name.")} />
      <form className="card auditfilters" onSubmit={go}>
        <LabelField><span>Text to find (2 to 200 characters)</span><input required minLength={2} maxLength={200} value={draft.q} onChange={(e) => setDraft({ ...draft, q: e.target.value })} /></LabelField>
        <LabelField><span>{terms().say("{Project}")}</span><input value={draft.project} onChange={(e) => setDraft({ ...draft, project: e.target.value })} /></LabelField>
        <LabelField><span>Branch</span><input value={draft.branch} onChange={(e) => setDraft({ ...draft, branch: e.target.value })} /></LabelField>
        <LabelField><span>Days back (1 to 30)</span><input inputMode="numeric" value={draft.days} onChange={(e) => setDraft({ ...draft, days: e.target.value })} /></LabelField>
        <div className="auditfilters-actions">
          <BtnPrimary>Search</BtnPrimary>
          {running && <Button onClick={() => abort.current?.abort()}>Stop</Button>}
        </div>
      </form>
      <ErrorBox error={error} />
      {running && <p role="status" className="faint">Searching… {hits.length} so far.</p>}
      {done && (
        <p role="status" className="faint">
          {done.matches} {done.matches === 1 ? "match" : "matches"} in {done.runs_searched} {terms().say("{runs}")}.
          {done.truncated && <b> It stopped at a limit, so more may match: narrow it by {terms().say("{project}")}, branch or days.</b>}
        </p>
      )}
      {done && hits.length === 0 && <Empty title="Nothing matches">Only the newest {terms().say("{runs}")} in the window are searched; an older one may have been pruned (see <Link href="/activity?archived=1">archived {terms().say("{runs}")}</Link>).</Empty>}
      {hits.length > 0 && (
        <Sheet title="Matches" actions={<SpanFaintSmall>Newest {terms().say("{run}")} first</SpanFaintSmall>}>
          <div className="card card-flush tablewrap">
            <table className="table">
              <thead><tr><th scope="col">{terms().say("{Run}")}</th><th scope="col">Step</th><th scope="col">Time</th><th scope="col">Line</th></tr></thead>
              <tbody>
                {hits.map((h) => (
                  <tr key={`${h.run}/${h.step}/${h.attempt}/${h.seq}`}>
                    <td className="nowrap"><Link href={`/runs/${h.run}?step=${encodeURIComponent(h.step)}`}>{h.project} #{h.number}</Link></td>
                    <td><SpanMono>{h.step}</SpanMono></td>
                    <td className="nowrap">{clock(h.at)}</td>
                    <td><SpanMono>{h.text}</SpanMono></td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        </Sheet>
      )}
    </DivPage>
  );
}

export default LogSearchPage;
