import { useCallback, useState } from "react";
import { useMe } from "../auth";
import { Empty, ErrorBox } from "../components/ui";
import { clock } from "../format";
import { useLoad } from "../guided/useLoad";
import { announce } from "../kit/announce";
import { BtnPrimary, DivLoading, DivPage, LabelField, SpanFaintSmall } from "../kit/bits";
import { Button, PageHead, Sheet } from "../kit/layout";
import { Chip } from "../kit/Status";
import { historyAdminApi, type HistoryPolicy, type HistoryPreview } from "../historyApi";
import { terms } from "../terms";

const ARCHIVE_WORDS: Record<string, string> = {
  auto: "Automatic: on when a blob store is set up",
  on: "On: keep a bundle of each pruned Flight",
  off: "Off: pruned Flights are removed for good",
};

/** How long finished Flights and audit entries are kept, whether a pruned Flight is kept as an archive bundle, and
 * the switch that lets pruning remove anything at all. Pruning is turned on only after the dry run has been read. */
export function HistorySettingsPage() {
  const me = useMe();
  const policy = useLoad<HistoryPolicy>(useCallback(() => (me?.admin ? historyAdminApi.policy() : Promise.reject(new Error("admin only"))), [me?.admin]));
  const [preview, setPreview] = useState<HistoryPreview | null>(null);
  const [previewing, setPreviewing] = useState(false);
  const [error, setError] = useState<unknown>(null);
  const [saved, setSaved] = useState("");
  const p = policy.data;
  if (!me?.admin) return <DivPage><Empty title="Only admins can change how long history is kept" /></DivPage>;

  const say = (m: string) => { setSaved(m); announce(m); };
  const save = async (c: { run_days: number; audit_days: number; archive: string }) => {
    setError(null); setSaved("");
    try {
      await historyAdminApi.setPolicy(c);
      setPreview(null); policy.reload(); say("Saved. The next pruning pass uses these days.");
    } catch (err) { setError(err); }
  };
  const look = async () => {
    setError(null); setPreviewing(true);
    try { setPreview(await historyAdminApi.preview()); } catch (err) { setError(err); } finally { setPreviewing(false); }
  };
  const setPruning = async (on: boolean) => {
    setError(null); setSaved("");
    try { await historyAdminApi.setPolicy({ pruning: on }); policy.reload(); say(on ? "Pruning is on." : "Pruning is off. Nothing is removed."); } catch (err) { setError(err); }
  };

  return (
    <DivPage>
      <PageHead eyebrow="Settings" title="History and archive"
        sentence={terms().say("How long finished {runs} and {logbook} entries are kept, and what is kept of a {run} when it is pruned.")} />
      <ErrorBox error={error ?? policy.error} />
      {policy.loading && !p && <DivLoading>Loading…</DivLoading>}
      {p && (
        <>
          <Sheet title="Retention" actions={<SpanFaintSmall>{p.updated_by ? `Last changed by ${p.updated_by}, ${clock(p.updated_at ?? 0)}` : "Never changed: these are the defaults"}</SpanFaintSmall>}>
            <RetentionForm key={`${p.run_days}/${p.audit_days}/${p.archive}`} p={p} onSave={save} saved={saved} />
          </Sheet>

          <Sheet title="Pruning" actions={<Chip tone={p.pruning ? "ok" : "warn"}>{p.pruning ? "On" : "Off"}</Chip>}>
            <div className="sh-b">
              <p>{p.pruning ? "Pruning is on: each pass removes what is past its days." : "Pruning is off: nothing is removed, however old. An installation that had Flights before history came starts like this."}</p>
              <p><Button onClick={look} disabled={previewing}>{previewing ? "Counting…" : "Show what pruning would remove"}</Button></p>
              {preview && <Dry v={preview} />}
              {p.pruning
                ? <Button kind="bad" onClick={() => setPruning(false)}>Turn pruning off</Button>
                : <Button kind="pri" disabled={!preview} title={preview ? undefined : "Look at what it would remove first"} onClick={() => setPruning(true)}>Turn pruning on</Button>}
              {!p.pruning && !preview && <p className="faint small">Look at what it would remove first: the button is on after that.</p>}
            </div>
          </Sheet>

          <Sheet title={terms().say("{Projects} that keep longer")}>
            <div className="sh-b">
              {p.overrides.length === 0 ? <p className="faint">{terms().say("No {project} keeps its {runs} longer than the installation does.")}</p> : (
                <ul>{p.overrides.map((o) => <li key={o.project}><b>{o.project}</b>: {o.run_days} days</li>)}</ul>
              )}
              <Override onDone={() => { policy.reload(); say("Saved."); }} onError={setError} />
            </div>
          </Sheet>
        </>
      )}
    </DivPage>
  );
}

function RetentionForm({ p, onSave, saved }: { p: HistoryPolicy; onSave: (c: { run_days: number; audit_days: number; archive: string }) => void; saved: string }) {
  const [runDays, setRunDays] = useState(String(p.run_days));
  const [auditDays, setAuditDays] = useState(String(p.audit_days));
  const [archive, setArchive] = useState<string>(p.archive);
  const dirty = String(p.run_days) !== runDays || String(p.audit_days) !== auditDays || p.archive !== archive;
  const save = (e: React.FormEvent) => { e.preventDefault(); onSave({ run_days: Number(runDays), audit_days: Number(auditDays), archive }); };
  return (
            <form className="sh-b" onSubmit={save}>
              <LabelField><span>{terms().say("Keep a finished {run} for (days)")}</span>
                <input inputMode="numeric" value={runDays} onChange={(e) => setRunDays(e.target.value)} aria-describedby="run-days-help" /></LabelField>
              <p id="run-days-help" className="faint small">From 7 to 3650. {terms().say("A {run} that something refers to (a {launch}, a release, a kept {run}) is never removed.")}</p>
              <LabelField><span>Archive a pruned {terms().say("{run}")} first</span>
                <select value={archive} onChange={(e) => setArchive(e.target.value)}>
                  {Object.entries(ARCHIVE_WORDS).map(([k, v]) => <option key={k} value={k}>{v}</option>)}
                </select>
              </LabelField>
              <p className="faint small">{p.archive_active ? "The archive is working now: a pruned Flight can still be opened, read-only, from its bundle." : "The archive is not working now: with no blob store set up, a pruned Flight is removed with nothing left."}</p>
              <LabelField><span>{terms().say("Keep {logbook} entries for (days)")}</span>
                <input inputMode="numeric" value={auditDays} onChange={(e) => setAuditDays(e.target.value)} aria-describedby="audit-days-help" /></LabelField>
              <p id="audit-days-help" className="faint small">From 30 to 3650. The chain still verifies after the oldest entries are removed.</p>
              <BtnPrimary disabled={!dirty}>Save retention</BtnPrimary>
              {saved && <p role="status" className="faint">{saved}</p>}
            </form>
  );
}

function Dry({ v }: { v: HistoryPreview }) {
  const r = v.sorties;
  return (
    <div className="card" role="status" aria-label="What pruning would remove">
      {v.blocked && <p><b>Nothing would be removed now:</b> {v.blocked}</p>}
      <p>{terms().say("{Runs}")}: <b>{r.at_least ? "at least " : ""}{r.count.toLocaleString()}</b> past {r.run_days} days{r.oldest_created_at ? `, the oldest from ${clock(r.oldest_created_at)}` : ""}. {r.would_archive ? "Each is kept as an archive bundle first." : "None is archived: each is removed with nothing left."}</p>
      <p>{terms().say("{Logbook}")} entries: <b>{v.audit.count.toLocaleString()}</b> past {v.audit.audit_days} days{v.audit.oldest_at ? `, the oldest from ${clock(v.audit.oldest_at)}` : ""}.</p>
      <SpanFaintSmall>Nothing was removed by looking.</SpanFaintSmall>
    </div>
  );
}

function Override({ onDone, onError }: { onDone: () => void; onError: (e: unknown) => void }) {
  const [project, setProject] = useState("");
  const [days, setDays] = useState("");
  const go = (e: React.FormEvent) => {
    e.preventDefault();
    historyAdminApi.setPolicy({ project: project.trim(), run_days: Number(days) }).then(() => { setProject(""); setDays(""); onError(null); onDone(); }).catch(onError);
  };
  return (
    <form onSubmit={go}>
      <h3>Keep one {terms().say("{project}")}'s {terms().say("{runs}")} longer</h3>
      <LabelField><span>{terms().say("{Project}")}</span><input required value={project} onChange={(e) => setProject(e.target.value)} /></LabelField>
      <LabelField><span>Days (0 removes the override)</span><input required inputMode="numeric" value={days} onChange={(e) => setDays(e.target.value)} /></LabelField>
      <BtnPrimary>Save</BtnPrimary>
    </form>
  );
}

export default HistorySettingsPage;
