import { useEffect, useState } from "react";
import { ApiError } from "../../api";
import { ErrorBox } from "../../components/ui";
import { ago } from "../../format";
import { Button } from "../../kit/layout";
import { Dialog } from "../../kit/Dialog";
import { projectsApi, type Connection, type Difference, type SyncResult } from "../../projectsApi";

type Kind = "builtin" | "servicenow" | "rest" | "code";
const KINDS: { id: Kind; title: string; note: string }[] = [
  { id: "servicenow", title: "ServiceNow CMDB", note: "Business applications, application services and components of the common service data model, through the Table API." },
  { id: "rest", title: "A generic service", note: "Any service that answers the list_services, list_components and other operations in JSON." },
  { id: "code", title: "Your own code", note: "A step on a runner answers the same operations, for anything a field mapping cannot say." },
  { id: "builtin", title: "Launchway inventory", note: "Built in; exportable to a CMDB later." },
];

/** One provider is in charge of the inventory: a CMDB, or Launchway's own. Credentials are sent once, sealed by the
 * server and never shown again. */
export function ConnectDialog({ onClose }: { onClose: () => void }) {
  const [conn, setConn] = useState<Connection | null>(null);
  const [kind, setKind] = useState<Kind>("builtin");
  const [instance, setInstance] = useState("");
  const [url, setUrl] = useState("");
  const [username, setUsername] = useState("");
  const [password, setPassword] = useState("");
  const [token, setToken] = useState("");
  const [flight, setFlight] = useState("");
  const [step, setStep] = useState("");
  const [mapping, setMapping] = useState("");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<unknown>(null);
  const [result, setResult] = useState<SyncResult | null>(null);
  const [diffs, setDiffs] = useState<Difference[]>([]);

  useEffect(() => {
    let live = true;
    projectsApi.connection().then((c) => {
      if (!live) return;
      setConn(c);
      setKind((KINDS.some((k) => k.id === c.provider) ? c.provider : "builtin") as Kind);
      const cfg = (c.config ?? {}) as Record<string, unknown>;
      setInstance(String(cfg.instance ?? "")); setUrl(String(cfg.url ?? "")); setFlight(String(cfg.flight ?? "")); setStep(String(cfg.step ?? ""));
      const extra = { service_mapping: cfg.service_mapping, component_mapping: cfg.component_mapping, query: cfg.query, tables: cfg.tables, relation_type: cfg.relation_type };
      if (Object.values(extra).some((v) => v !== undefined)) setMapping(JSON.stringify(Object.fromEntries(Object.entries(extra).filter(([, v]) => v !== undefined)), null, 2));
    }).catch((e) => { if (live) setError(e); });
    projectsApi.differences().then((r) => { if (live) setDiffs(r.conflicts ?? []); }).catch(() => {});
    return () => { live = false; };
  }, []);

  function body() {
    if (kind === "builtin") return { provider: kind };
    let extra: Record<string, unknown> = {};
    if (mapping.trim()) { extra = JSON.parse(mapping); }
    if (kind === "servicenow") {
      const secret = token ? { token } : username || password ? { username, password } : undefined;
      return { provider: kind, config: { instance, ...extra }, secret };
    }
    if (kind === "rest") return { provider: kind, config: { url }, secret: token ? { token } : username ? { username, password } : undefined };
    return { provider: kind, config: { flight, step } };
  }

  async function save(syncAfter: boolean) {
    setBusy(true); setError(null); setResult(null);
    try {
      const c = await projectsApi.saveConnection(body());
      setConn(c);
      setPassword(""); setToken("");
      if (syncAfter && kind !== "builtin") {
        setResult(await projectsApi.sync());
        setConn(await projectsApi.connection());
        setDiffs((await projectsApi.differences()).conflicts ?? []);
      }
    } catch (e) {
      setError(e instanceof SyntaxError ? new Error("The mapping is not valid JSON: " + e.message) : e instanceof ApiError ? e : e);
    }
    setBusy(false);
  }
  async function resolve(id: string) {
    try { await projectsApi.resolveDifference(id); setDiffs(diffs.filter((d) => d.id !== id)); } catch (e) { setError(e); }
  }

  return (
    <Dialog label="Connect a CMDB" onClose={onClose} className="pj-modal">
      <div className="pj-head"><h2>Connect a CMDB</h2><Button sm onClick={onClose}>Close</Button></div>
      <div className="pj-form">
        <p className="sub">One provider is in charge of the inventory: your CMDB, or Launchway's own. With a CMDB, application services, owners, support groups and PCI scope sync from it; changes and incidents are filed there. A sync never overwrites what a person set or what the CMDB holds: it reports the difference.</p>
        <fieldset className="sq-choices">
          <legend>Provider</legend>
          {KINDS.map((k) => (
            <label key={k.id} className="sq-choice"><input type="radio" name="provider" checked={kind === k.id} onChange={() => setKind(k.id)} /><b>{k.title}</b> <span className="faint">{k.note}</span></label>
          ))}
        </fieldset>
        {kind === "servicenow" && <>
          <label className="field">Instance address<input value={instance} onChange={(e) => setInstance(e.target.value)} placeholder="https://yourcompany.service-now.com" autoComplete="off" /></label>
          <label className="field">User name<input value={username} onChange={(e) => setUsername(e.target.value)} autoComplete="off" /></label>
          <label className="field">Password<input type="password" value={password} onChange={(e) => setPassword(e.target.value)} autoComplete="new-password" /></label>
          <label className="field">or a token<input type="password" value={token} onChange={(e) => setToken(e.target.value)} autoComplete="new-password" /></label>
          <label className="field">Field mapping, transforms and tables (JSON, optional)
            <textarea rows={6} value={mapping} onChange={(e) => setMapping(e.target.value)} spellCheck={false} placeholder={'{ "service_mapping": { "fields": { "support_group": "u_team" } } }'} />
          </label>
        </>}
        {kind === "rest" && <>
          <label className="field">Service address<input value={url} onChange={(e) => setUrl(e.target.value)} placeholder="https://cmdb-bridge.example.internal/launchway" autoComplete="off" /></label>
          <label className="field">Token<input type="password" value={token} onChange={(e) => setToken(e.target.value)} autoComplete="new-password" /></label>
        </>}
        {kind === "code" && <>
          <label className="field">Repository whose pipeline holds the step<input value={flight} onChange={(e) => setFlight(e.target.value)} autoComplete="off" /></label>
          <label className="field">Step<input value={step} onChange={(e) => setStep(e.target.value)} autoComplete="off" /></label>
        </>}
        {conn?.has_secret && kind !== "builtin" && <p className="faint small">Credentials are saved and not shown. Leave them empty to keep them.</p>}
        {conn && conn.provider !== "builtin" && <p className="sub">Last synced {conn.last_synced_at ? ago(conn.last_synced_at) : "never"}{conn.last_status ? `, ${conn.last_status}` : ""}{conn.last_error ? `: ${conn.last_error}` : ""}.</p>}
        {result && <p role="status">Synced: {result.services} application services in step, {result.available} not yet a Project, {result.components} components ({result.created} new here, {result.pushed} made in the CMDB), {result.conflicts} differences left alone.{(result.notes ?? []).map((n) => <><br />{n}</>)}</p>}
        {error != null && <ErrorBox error={error} />}
        {diffs.length > 0 && (
          <div>
            <h3>Differences left alone</h3>
            <ul className="pj-list">
              {diffs.map((d) => <li key={d.id}><span><b>{d.key}</b> {d.field}: here “{d.ours}”, there “{d.theirs}”</span><Button sm onClick={() => resolve(d.id)}>Dealt with</Button></li>)}
            </ul>
          </div>
        )}
        <div className="dialog-actions">
          <Button onClick={onClose}>Close</Button>
          <Button disabled={busy} onClick={() => save(false)}>Save</Button>
          {kind !== "builtin" && <Button kind="pri" disabled={busy} onClick={() => save(true)}>Save and sync now</Button>}
        </div>
      </div>
    </Dialog>
  );
}
