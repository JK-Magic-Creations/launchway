import { useEffect, useState } from "react";
import { ApiError } from "../../api";
import { ErrorBox } from "../../components/ui";
import { Button } from "../../kit/layout";
import { Dialog } from "../../kit/Dialog";
import { navigate } from "../../router";
import { projectsApi, type CMDBService } from "../../projectsApi";
import { squadronsApi } from "../../squadronsApi";
import { terms } from "../../terms";
import { unitNameProblem } from "../squadrons/shared";
import { projectHref } from "./shared";

/** A new Project is an application service. Pick it from the CMDB, or make one in Launchway's own inventory. */
export function NewProjectDialog({ cmdb, onClose, onDone }: { cmdb: boolean; onClose: () => void; onDone: () => void }) {
  const t = terms();
  const [from, setFrom] = useState<"cmdb" | "builtin">(cmdb ? "cmdb" : "builtin");
  const [services, setServices] = useState<CMDBService[] | null>(null);
  const [pick, setPick] = useState("");
  const [name, setName] = useState("");
  const [owner, setOwner] = useState("");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<unknown>(null);

  useEffect(() => {
    if (from !== "cmdb") return;
    let live = true;
    projectsApi.services().then((r) => { if (live) setServices(r.services ?? []); }).catch((e) => { if (live) { setError(e); setServices([]); } });
    return () => { live = false; };
  }, [from]);

  const problem = from === "builtin" && name !== "" ? unitNameProblem(name) : "";
  const ready = from === "cmdb" ? pick !== "" : name !== "" && problem === "";

  async function make(e: React.FormEvent) {
    e.preventDefault();
    setBusy(true); setError(null);
    try {
      let made = name;
      if (from === "cmdb") made = (await projectsApi.importService(pick)).project;
      else {
        await squadronsApi.create(name);
        if (owner.trim()) await projectsApi.setFacts(name, { owner: owner.trim() });
      }
      onDone();
      navigate(projectHref(made));
    } catch (err) {
      setError(err instanceof ApiError ? err : new Error(String(err)));
      setBusy(false);
    }
  }

  return (
    <Dialog label={t.say("New {unit}")} onClose={onClose} className="pj-modal">
      <form onSubmit={make}>
        <div className="pj-head"><h2>{t.say("New {unit}")}</h2><Button type="button" sm onClick={onClose}>Close</Button></div>
        <div className="pj-form">
          <p className="sub">{t.say("A {unit} is an application service. Pick it from your CMDB, or make one in Launchway's own inventory.")}</p>
          <fieldset className="sq-choices">
            <legend>Make it from</legend>
            <label className="sq-choice"><input type="radio" name="from" checked={from === "cmdb"} onChange={() => setFrom("cmdb")} disabled={!cmdb} /><span>The CMDB{!cmdb && <span className="faint"> (connect one first)</span>}</span></label>
            <label className="sq-choice"><input type="radio" name="from" checked={from === "builtin"} onChange={() => setFrom("builtin")} /><span>Launchway's own inventory</span></label>
          </fieldset>
          {from === "cmdb" ? (
            services === null ? <div className="loading">Reading the CMDB…</div> : services.length === 0 ? <p className="sub">The CMDB lists no application services.</p> : (
              <ul className="pj-pick" aria-label="Application services in the CMDB">
                {services.map((s) => (
                  <li key={s.id}>
                    <input type="radio" name="svc" id={`svc-${s.id}`} checked={pick === s.id} disabled={!!s.project} onChange={() => setPick(s.id)} />
                    <label htmlFor={`svc-${s.id}`}><b>{s.name}</b> <span className="pj-mono">{s.id}</span><br /><span className="faint">{s.project ? `already ${s.project}` : [s.owner && `owner ${s.owner}`, s.business_application && `business app ${s.business_application}`].filter(Boolean).join(" · ")}</span></label>
                  </li>
                ))}
              </ul>
            )
          ) : (
            <>
              <label className="field">Name<input value={name} onChange={(e) => setName(e.target.value)} aria-invalid={problem !== ""} autoComplete="off" /></label>
              {problem && <p role="alert" className="errorbox">{problem}</p>}
              <label className="field">Owner (the person accountable)<input value={owner} onChange={(e) => setOwner(e.target.value)} autoComplete="off" /></label>
            </>
          )}
          {from === "cmdb" && <p className="faint small">Owner, support group, business application and PCI scope come from the CMDB and stay in step with it. Repositories whose files name this application service are assigned automatically.</p>}
          {error != null && <ErrorBox error={error} />}
          <div className="dialog-actions">
            <Button type="button" onClick={onClose}>Cancel</Button>
            <Button kind="pri" type="submit" disabled={!ready || busy}>{t.say("Create {unit}")}</Button>
          </div>
        </div>
      </form>
    </Dialog>
  );
}
