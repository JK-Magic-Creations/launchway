import { useEffect, useState } from "react";
import { oneOf, useUrlState } from "../../urlState";
import { ErrorBox } from "../../components/ui";
import { Button } from "../../kit/layout";
import { Dialog } from "../../kit/Dialog";
import { Tabs } from "../../kit/Tabs";
import { terms } from "../../terms";
import { projectsApi, type Component, type PendingLink, type Rule, type Suggestion } from "../../projectsApi";

type Tab = "repository" | "pipeline" | "rules";
const RULE_KINDS = [{ id: "cmdb", label: "Repositories whose CMDB application service is" }, { id: "topic", label: "Repositories with the topic" }, { id: "name", label: "Repositories named like" }];

/** Put components under a Project: the ones no Project holds, with the likely ones first and the reason; and the rules
 * that keep assigning new ones. */
export function AssignDialog({ project, title, cmdbId, onClose, onDone }: { project: string; title: string; cmdbId?: string; onClose: () => void; onDone: () => void }) {
  const [tab, setTab] = useUrlState("assign", "repository" as Tab, oneOf<Tab>("repository", "pipeline", "rules"));
  const [items, setItems] = useState<Component[] | null>(null);
  const [why, setWhy] = useState<Record<string, Suggestion | undefined>>({});
  const [chosen, setChosen] = useState<string[]>([]);
  const [rules, setRules] = useState<Rule[]>([]);
  const [waiting, setWaiting] = useState<PendingLink[]>([]);
  const [kind, setKind] = useState("cmdb");
  const [pattern, setPattern] = useState(cmdbId ?? "");
  const [error, setError] = useState<unknown>(null);
  const [busy, setBusy] = useState(false);

  useEffect(() => {
    let live = true;
    (async () => {
      try {
        const [c, r, w] = await Promise.all([projectsApi.components({ unassigned: true }), projectsApi.rules(), projectsApi.pending(project)]);
        if (!live) return;
        setWaiting(w.pending ?? []);
        const list = c.components ?? [];
        setItems(list); setRules((r.rules ?? []).filter((x) => x.project === project));
        const found: Record<string, Suggestion | undefined> = {};
        await Promise.all(list.slice(0, 40).map(async (x) => {
          try { found[x.id] = ((await projectsApi.suggestions(x.id)).suggestions ?? []).find((s) => s.project === project); } catch { /* no suggestion for this one */ }
        }));
        if (live) setWhy(found);
      } catch (e) { if (live) { setError(e); setItems([]); } }
    })();
    return () => { live = false; };
  }, [project]);

  const shown = (items ?? []).filter((c) => c.kind === tab).sort((a, b) => (why[b.id]?.score ?? 0) - (why[a.id]?.score ?? 0) || a.name.localeCompare(b.name));
  const toggle = (id: string) => setChosen((cur) => (cur.includes(id) ? cur.filter((x) => x !== id) : [...cur, id]));

  async function assign() {
    setBusy(true); setError(null);
    try {
      for (const id of chosen) await projectsApi.assign(id, project, false);
      onDone();
    } catch (e) { setError(e); setBusy(false); }
  }
  async function decide(l: PendingLink, accept: boolean) {
    setError(null);
    try {
      if (accept) await projectsApi.confirm(l.component.id, project);
      else await projectsApi.unassign(l.component.id, project);
      setWaiting(waiting.filter((x) => x !== l));
    } catch (e) { setError(e); }
  }
  async function addRule() {
    setError(null);
    try {
      const r = await projectsApi.addRule({ kind, pattern: pattern.trim(), project });
      setRules([...rules, r.rule]); setPattern("");
      const c = await projectsApi.components({ unassigned: true });
      setItems(c.components ?? []);
    } catch (e) { setError(e); }
  }
  async function dropRule(id: string) {
    try { await projectsApi.deleteRule(id); setRules(rules.filter((r) => r.id !== id)); } catch (e) { setError(e); }
  }

  return (
    <Dialog label={`Assign to ${title}`} onClose={onClose} className="pj-modal">
      <div className="pj-head"><h2>Assign to {title}</h2><Button sm onClick={onClose}>Close</Button></div>
      <div className="pj-form">
        <Tabs label="What to assign" on={tab} onChange={(id) => setTab(id as Tab)}
          tabs={[{ id: "repository", label: "Repositories" }, { id: "pipeline", label: "Pipelines" }, { id: "rules", label: `Rules ${rules.length}` }]} />
        {waiting.length > 0 && (
          <div>
            <h3>Waiting for confirmation</h3>
            <p className="faint small">A repository's own file or a rule proposed these. They count for nothing until you confirm them, because anyone who can push to a repository can write its file.</p>
            <ul className="pj-list" aria-label="Waiting for confirmation">
              {waiting.map((l) => (
                <li key={l.component.id}>
                  <span><b>{l.component.name}</b> <span className="faint">proposed by {l.why === "file" ? "its file" : "a rule"}{l.component.cmdb_id ? ` · CMDB ${l.component.cmdb_id}` : ""}</span></span>
                  <span><Button sm kind="pri" onClick={() => decide(l, true)}>Confirm</Button> <Button sm onClick={() => decide(l, false)}>Refuse</Button></span>
                </li>
              ))}
            </ul>
          </div>
        )}
        {tab !== "rules" && (items === null ? <div className="loading">Loading…</div> : shown.length === 0 ? <p className="sub">Nothing is waiting: every {tab} is under a Project.</p> : (
          <>
            <p className="faint small">Suggested first: a repository's service file or CMDB component names this application service, a rule fits, or the names are alike.</p>
            <ul className="pj-pick" aria-label={terms().say(tab === "repository" ? "Repositories under no {unit}" : "Pipelines under no {unit}")}>
              {shown.map((c) => (
                <li key={c.id}>
                  <input type="checkbox" id={`as-${c.id}`} checked={chosen.includes(c.id)} onChange={() => toggle(c.id)} />
                  <label htmlFor={`as-${c.id}`}><b>{c.name}</b> {c.cmdb_id ? <span className="pj-mono">CMDB {c.cmdb_id}</span> : <span className="faint">no CMDB id</span>}
                    {why[c.id] && <><br /><span className="faint">Suggested: {why[c.id]!.why}</span></>}</label>
                </li>
              ))}
            </ul>
          </>
        ))}
        {tab === "rules" && (
          <>
            <p className="sub">A rule keeps assigning: it is evaluated now and whenever the inventory is refreshed.</p>
            <ul className="pj-list" aria-label={terms().say("Rules of this {unit}")}>
              {rules.length === 0 && <li className="faint">No rules yet.</li>}
              {rules.map((r) => <li key={r.id}><span>{RULE_KINDS.find((k) => k.id === r.kind)?.label} <b className="pj-mono">{r.pattern}</b></span><Button sm onClick={() => dropRule(r.id)}>Stop the rule</Button></li>)}
            </ul>
            <div className="pj-tools">
              <label>When<select value={kind} onChange={(e) => setKind(e.target.value)}>{RULE_KINDS.map((k) => <option key={k.id} value={k.id}>{k.label}</option>)}</select></label>
              <label>Pattern<input value={pattern} onChange={(e) => setPattern(e.target.value)} placeholder="* and ? match" /></label>
              <Button disabled={pattern.trim() === ""} onClick={addRule}>Add the rule</Button>
            </div>
          </>
        )}
        {error != null && <ErrorBox error={error} />}
        <div className="dialog-actions">
          <Button onClick={onClose}>Cancel</Button>
          {tab !== "rules" && <Button kind="pri" disabled={chosen.length === 0 || busy} onClick={assign}>{chosen.length === 0 ? "Assign" : `Assign ${chosen.length} ${chosen.length === 1 ? "component" : "components"}`}</Button>}
        </div>
      </div>
    </Dialog>
  );
}
