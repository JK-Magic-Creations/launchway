import { useState } from "react";
import { ErrorBox } from "../../components/ui";
import { Button } from "../../kit/layout";
import { Dialog } from "../../kit/Dialog";
import { projectsApi, type Component, type Service } from "../../projectsApi";
import { terms } from "../../terms";

/** The application-service facts of a Project. What is set here is the person's: a sync reports a difference and keeps it. */
export function FactsDialog({ project, service, mayManage, onClose, onDone }: { project: string; service: Service; mayManage: boolean; onClose: () => void; onDone: () => void }) {
  const t = terms();
  const [f, setF] = useState({ owner: service.owner ?? "", support_group: service.support_group ?? "", business_application: service.business_application ?? "", cmdb_id: service.cmdb_id ?? "", organization: service.organization ?? "", pci: !!service.pci_scope });
  const [error, setError] = useState<unknown>(null);
  const [busy, setBusy] = useState(false);
  const set = (k: keyof typeof f) => (e: React.ChangeEvent<HTMLInputElement>) => setF({ ...f, [k]: k === "pci" ? e.target.checked : e.target.value });
  async function save(e: React.FormEvent) {
    e.preventDefault(); setBusy(true); setError(null);
    try { await projectsApi.setFacts(project, { owner: f.owner, support_group: f.support_group, business_application: f.business_application, cmdb_id: f.cmdb_id, organization: f.organization, ...(mayManage ? { pci_scope: f.pci } : {}) }); onDone(); }
    catch (err) { setError(err); setBusy(false); }
  }
  return (
    <Dialog label={t.say("Facts of the {unit}")} onClose={onClose} className="pj-modal">
      <form onSubmit={save}>
        <div className="pj-head"><h2>{t.say("Facts of the {unit}")}</h2><Button type="button" sm onClick={onClose}>Close</Button></div>
        <div className="pj-form">
          <label className="field">Owner (ATC), the person accountable<input value={f.owner} onChange={set("owner")} /></label>
          <label className="field">Support group<input value={f.support_group} onChange={set("support_group")} /></label>
          <label className="field">Business application<input value={f.business_application} onChange={set("business_application")} /></label>
          <label className="field">CMDB application service id<input value={f.cmdb_id} onChange={set("cmdb_id")} /></label>
          <label className="field">Business unit<input value={f.organization} onChange={set("organization")} /></label>
          <label className="sq-check"><input type="checkbox" checked={f.pci} onChange={set("pci")} disabled={!mayManage} /> In PCI scope{!mayManage && <span className="faint"> (an administrator sets this)</span>}</label>
          {error != null && <ErrorBox error={error} />}
          <div className="dialog-actions"><Button type="button" onClick={onClose}>Cancel</Button><Button kind="pri" type="submit" disabled={busy}>Save</Button></div>
        </div>
      </form>
    </Dialog>
  );
}

/** Where a component may launch: the places it is allowed to go to (names, or patterns such as prod-*). None removes the limit. */
export function AllowDialog({ component, environments, onClose, onDone }: { component: Component; environments: string[]; onClose: () => void; onDone: () => void }) {
  const [list, setList] = useState<string[]>(component.allowed_environments ?? []);
  const [extra, setExtra] = useState("");
  const [error, setError] = useState<unknown>(null);
  const toggle = (e: string) => setList((cur) => (cur.includes(e) ? cur.filter((x) => x !== e) : [...cur, e]));
  async function save(e: React.FormEvent) {
    e.preventDefault(); setError(null);
    const all = [...new Set([...list, ...extra.split(",").map((x) => x.trim()).filter(Boolean)])];
    try { await projectsApi.setComponent(component.id, { allowed_environments: all }); onDone(); } catch (err) { setError(err); }
  }
  return (
    <Dialog label={`Where ${component.name} may launch`} onClose={onClose} className="pj-modal">
      <form onSubmit={save}>
        <div className="pj-head"><h2>Where {component.name} may launch</h2><Button type="button" sm onClick={onClose}>Close</Button></div>
        <div className="pj-form">
          <p className="sub">With none chosen, it may launch anywhere. Once any is chosen, a Launch to another place is refused, with a message that names these.</p>
          <fieldset className="sq-choices"><legend>Allowed places</legend>
            {environments.map((e) => <label key={e} className="sq-check"><input type="checkbox" checked={list.includes(e)} onChange={() => toggle(e)} /> {e}</label>)}
          </fieldset>
          <label className="field">Other names or patterns, comma separated (prod-* matches several)<input value={extra} onChange={(e) => setExtra(e.target.value)} /></label>
          {error != null && <ErrorBox error={error} />}
          <div className="dialog-actions"><Button type="button" onClick={onClose}>Cancel</Button><Button kind="pri" type="submit">Save</Button></div>
        </div>
      </form>
    </Dialog>
  );
}

/** Record a change or an incident against the Project, tied to the CMDB's number or opened in the CMDB. */
export function RecordDialog({ kind, project, cmdb, changes, onClose, onDone }: { kind: "change" | "incident"; project: string; cmdb: boolean; changes: { id: string; external_id?: string }[]; onClose: () => void; onDone: () => void }) {
  const [text, setText] = useState("");
  const [number, setNumber] = useState("");
  const [severity, setSeverity] = useState("");
  const [cause, setCause] = useState("");
  const [file, setFile] = useState(false);
  const [error, setError] = useState<unknown>(null);
  async function save(e: React.FormEvent) {
    e.preventDefault(); setError(null);
    try {
      if (kind === "change") await projectsApi.addChange(project, { external_id: number, summary: text, file });
      else await projectsApi.addIncident(project, { title: text, external_id: number, severity, caused_by: cause, file });
      onDone();
    } catch (err) { setError(err); }
  }
  const label = kind === "change" ? "Record a change" : "Record an incident";
  return (
    <Dialog label={label} onClose={onClose} className="pj-modal">
      <form onSubmit={save}>
        <div className="pj-head"><h2>{label}</h2><Button type="button" sm onClick={onClose}>Close</Button></div>
        <div className="pj-form">
          <label className="field">{kind === "change" ? "What is changing" : "What happened"}<input value={text} onChange={(e) => setText(e.target.value)} required={kind === "incident"} /></label>
          <label className="field">{kind === "change" ? "Change number" : "Incident number"} (if one was opened elsewhere)<input value={number} onChange={(e) => setNumber(e.target.value)} disabled={file} /></label>
          {kind === "incident" && <>
            <label className="field">Severity<input value={severity} onChange={(e) => setSeverity(e.target.value)} /></label>
            <label className="field">Likely caused by
              <select value={cause} onChange={(e) => setCause(e.target.value)}><option value="">no change in particular</option>{changes.map((c) => <option key={c.id} value={c.id}>{c.external_id || c.id}</option>)}</select>
            </label>
          </>}
          {cmdb && <label className="sq-check"><input type="checkbox" checked={file} onChange={(e) => setFile(e.target.checked)} /> Open it in the CMDB and keep its number</label>}
          {error != null && <ErrorBox error={error} />}
          <div className="dialog-actions"><Button type="button" onClick={onClose}>Cancel</Button><Button kind="pri" type="submit">Save</Button></div>
        </div>
      </form>
    </Dialog>
  );
}
