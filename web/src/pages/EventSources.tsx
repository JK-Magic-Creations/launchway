import { useCallback, useState } from "react";
import { api, type Project } from "../api";
import { useMe } from "../auth";
import { Empty, ErrorBox, Link } from "../components/ui";
import { ago, clock } from "../format";
import { useLoad } from "../guided/useLoad";
import { announce } from "../kit/announce";
import { BtnPrimary, DivLoading, DivPage, LabelField, SpanMono } from "../kit/bits";
import { Button, PageHead, Sheet } from "../kit/layout";
import { Chip, type Tone } from "../kit/Status";
import { sourcesApi, type EventSource, type SourceForm, type SourceKind, type SourceTest } from "../eventsApi";
import { terms } from "../terms";

/** Mapping lines are written one to a line as input=expression. */
function parseMapping(text: string): Record<string, string> {
  const out: Record<string, string> = {};
  for (const line of text.split("\n")) {
    const at = line.indexOf("=");
    if (at > 0 && line.slice(at + 1).trim()) out[line.slice(0, at).trim()] = line.slice(at + 1).trim();
  }
  return out;
}
const mappingText = (m: Record<string, string>) => Object.entries(m).map(([k, v]) => `${k}=${v}`).join("\n");

const HEALTH: Record<string, Tone> = { running: "ok", connecting: "run", retrying: "warn", stopped: "warn" };

interface Draft { name: string; kind: string; mapping: string; filter: string; dedupe: string; debounce: string; settings: Record<string, string>; secrets: Record<string, string> }
const BLANK: Draft = { name: "", kind: "webhook", mapping: "", filter: "", dedupe: "", debounce: "", settings: {}, secrets: {} };

/** The event sources of a repository's project: what feeds each (a signed webhook, a queue, a stream, a bucket, a
 * calendar), whether it is healthy, and when it last heard something. Only an administrator may make or change a
 * source that the server itself connects out for; the form says so and the server enforces it. */
export function EventSourcesPage() {
  const me = useMe();
  const projects = useLoad<Project[]>(useCallback(() => api.projects(), []));
  const [project, setProject] = useState("");
  const chosen = project || projects.data?.[0]?.name || "";
  const list = useLoad<EventSource[]>(useCallback(() => (chosen ? sourcesApi.list(chosen) : Promise.resolve([])), [chosen]), 15000);
  const kinds = useLoad<SourceKind[]>(useCallback(() => sourcesApi.kinds(), []));
  const [err, setErr] = useState<unknown>(null);
  const [secret, setSecret] = useState<{ name: string; value: string } | null>(null);
  const [editing, setEditing] = useState<EventSource | "new" | null>(null);
  const [body, setBody] = useState<Record<string, string>>({});
  const [tested, setTested] = useState<Record<string, SourceTest>>({});
  const run = (p: Promise<unknown>, said = "") => p.then(() => { setErr(null); list.reload(); if (said) announce(said); }).catch(setErr);
  const test = (s: EventSource) => {
    let parsed: unknown;
    try { parsed = JSON.parse(body[s.name] ?? ""); } catch { setErr(new Error("The body to try must be JSON.")); return; }
    sourcesApi.test(chosen, s.name, parsed).then((r) => { setErr(null); setTested({ ...tested, [s.name]: r }); }).catch(setErr);
  };
  const rows = list.data ?? [];
  const bad = rows.filter((s) => s.health && s.health.state !== "running").length;

  return (
    <DivPage>
      <PageHead eyebrow="Activity" title="Event sources"
        sentence={rows.length === 0 ? terms().say("Addresses and connections that start a {run} when something happens elsewhere.")
          : <>{rows.length} {rows.length === 1 ? "source" : "sources"}{bad > 0 ? <>, <b>{bad} not healthy</b></> : ""}. To see why an event did or did not start a {terms().say("{run}")}, open the <Link href="/activity/events">event log</Link>.</>}
        actions={<Button kind="pri" onClick={() => { setEditing("new"); setSecret(null); }} disabled={!chosen}>New source</Button>} />
      <div className="toolbar2">
        <label className="select"><span className="visually-hidden">{terms().say("{Project}")}</span>
          <select value={chosen} onChange={(e) => { setProject(e.target.value); setEditing(null); }}>{(projects.data ?? []).map((p) => <option key={p.name} value={p.name}>{p.name}</option>)}</select>
        </label>
      </div>
      <ErrorBox error={err ?? list.error} />
      {secret && (
        <div role="status" className="card">
          <p><b>Signing secret for {secret.name}</b>, shown only now. Keep it in your secret store.</p>
          <p className="mono">{secret.value}</p>
          <p className="faint small">Sign each call with HMAC-SHA256 over &quot;timestamp.body&quot;; send X-Launchway-Timestamp and X-Launchway-Signature: sha256=hex.</p>
          <Button sm onClick={() => setSecret(null)}>I have saved it</Button>
        </div>
      )}
      {editing && kinds.data && (
        <SourceForm key={editing === "new" ? "new" : editing.name} project={chosen} source={editing === "new" ? null : editing} kinds={kinds.data} admin={!!me?.admin}
          onCancel={() => setEditing(null)} onSaved={(made) => { setEditing(null); if (made) setSecret(made); list.reload(); announce("Saved."); }} />
      )}
      {list.loading && !list.data && <DivLoading>Loading…</DivLoading>}
      {list.data && rows.length === 0 && !editing && (
        <Sheet><Empty title={terms().say("This {project} has no event sources")}>Make one to start a {terms().say("{run}")} from a webhook, a queue, a stream, a bucket or a calendar.</Empty></Sheet>
      )}
      {rows.length > 0 && (
        <div className="card card-flush tablewrap">
          <table className="table">
            <thead><tr><th scope="col">Name</th><th scope="col">Kind</th><th scope="col">Health</th><th scope="col">Last event</th><th scope="col">Heard / started / failed</th><th scope="col"><span className="visually-hidden">Actions</span></th></tr></thead>
            <tbody>
              {rows.map((s) => (
                <tr key={s.id} data-kind={s.kind}>
                  <th scope="row"><b>{s.name}</b>{!s.enabled && <> <Chip>off</Chip></>}
                    {s.legacy_expressions && <div className="faint small">Its expressions are in the old syntax: it judges nothing until it is saved again.</div>}</th>
                  <td><SpanMono>{s.kind}</SpanMono></td>
                  <td>
                    {s.health ? <Chip tone={HEALTH[s.health.state] ?? "warn"}>{s.health.state}</Chip> : s.enabled ? <Chip tone="ok">listening</Chip> : <Chip>off</Chip>}
                    {s.health?.last_error && <div className="faint small" title={s.health.last_error}>{s.health.last_error}</div>}
                  </td>
                  <td className="nowrap" title={s.last_received_at ? clock(s.last_received_at) : undefined}>{s.last_received_at ? ago(s.last_received_at) : <span className="faint">nothing yet</span>}</td>
                  <td className="nowrap">{s.health ? `${s.health.received} / ${s.health.delivered} / ${s.health.failed}` : <span className="faint">not counted</span>}</td>
                  <td className="nowrap">
                    <Button sm onClick={() => { setEditing(s); setSecret(null); }} aria-label={`Change ${s.name}`}>Change</Button>{" "}
                    <Button sm onClick={() => run(sourcesApi.setEnabled(chosen, s.name, !s.enabled))} aria-label={`${s.enabled ? "Turn off" : "Turn on"} ${s.name}`}>{s.enabled ? "Turn off" : "Turn on"}</Button>{" "}
                    {s.kind === "webhook" && <><Button sm onClick={() => sourcesApi.rotate(chosen, s.name).then((r) => { setSecret({ name: s.name, value: r.secret }); setErr(null); }).catch(setErr)} aria-label={`New secret for ${s.name}`}>New secret</Button>{" "}</>}
                    <Button sm kind="bad" onClick={() => { if (window.confirm(`Delete ${s.name}? Callers of its address get a 404.`)) run(sourcesApi.remove(chosen, s.name), "Deleted."); }} aria-label={`Delete ${s.name}`}>Delete</Button>
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}
      {rows.filter((s) => s.kind === "webhook").map((s) => (
        <Sheet key={s.id} title={<>Try a body on {s.name}</>} actions={<span className="faint small mono">{s.url}</span>}>
          <div className="sh-b">
            {Object.keys(s.mapping).length > 0 && <div className="small">{Object.entries(s.mapping).map(([k, v]) => <div key={k} className="mono">{k} = {v}</div>)}{s.filter && <div className="mono">filter: {s.filter}</div>}</div>}
            <LabelField><span>A JSON body to try on {s.name}</span>
              <textarea rows={3} value={body[s.name] ?? ""} onChange={(e) => setBody({ ...body, [s.name]: e.target.value })} />
            </LabelField>
            <Button sm onClick={() => test(s)} aria-label={`Try the body on ${s.name}`}>Try it</Button>
            {tested[s.name] && (
              <div role="status" className="small">
                <b>{tested[s.name].status}</b>: {tested[s.name].reason}
                {(tested[s.name].problems ?? []).map((p) => <div key={p}>{p}</div>)}
                {Object.entries(tested[s.name].inputs ?? {}).map(([k, v]) => <div key={k} className="mono">{k} = {v}</div>)}
              </div>
            )}
          </div>
        </Sheet>
      ))}
    </DivPage>
  );
}

function SourceForm({ project, source, kinds, admin, onCancel, onSaved }: {
  project: string; source: EventSource | null; kinds: SourceKind[]; admin: boolean; onCancel: () => void; onSaved: (made?: { name: string; value: string }) => void;
}) {
  const [d, setD] = useState<Draft>(() => source
    ? { name: source.name, kind: source.kind, mapping: mappingText(source.mapping), filter: source.filter ?? "", dedupe: source.dedupe_key ?? "", debounce: source.debounce_seconds ? String(source.debounce_seconds) : "", settings: { ...source.settings }, secrets: {} }
    : BLANK);
  const [err, setErr] = useState<unknown>(null);
  const [busy, setBusy] = useState(false);
  const kind = kinds.find((k) => k.kind === d.kind);
  const adapter = d.kind !== "webhook";
  const blocked = adapter && !admin;
  const set = (k: keyof Draft, v: string) => setD({ ...d, [k]: v });

  const submit = async (e: React.FormEvent) => {
    e.preventDefault();
    setBusy(true); setErr(null);
    const common = { mapping: parseMapping(d.mapping), filter: d.filter, dedupe_key: d.dedupe, debounce_seconds: Number(d.debounce) || 0 };
    const adapterPart = adapter ? { kind: d.kind, settings: Object.fromEntries(Object.entries(d.settings).filter(([, v]) => v !== "")),
      ...(Object.values(d.secrets).some((v) => v !== "") || !source ? { secrets: Object.fromEntries(Object.entries(d.secrets).filter(([, v]) => v !== "")) } : {}) } : {};
    try {
      if (source) {
        // Changing an adapter's connection sends the settings again with the credentials; changing only the rest does not touch it.
        const touched = adapter && (Object.values(d.secrets).some((v) => v !== "") || JSON.stringify(d.settings) !== JSON.stringify(source.settings ?? {}));
        await sourcesApi.change(project, source.name, { ...common, ...(touched ? adapterPart : {}) } as Partial<SourceForm>);
        onSaved();
      } else {
        const r = await sourcesApi.create(project, { name: d.name, ...common, ...adapterPart });
        onSaved(adapter ? undefined : { name: r.source.name, value: r.secret });
      }
    } catch (x) { setErr(x); } finally { setBusy(false); }
  };

  return (
    <Sheet title={source ? `Change ${source.name}` : "New source"}>
      <form className="sh-b" onSubmit={submit}>
        <ErrorBox error={err} />
        <LabelField><span>Name</span><input required disabled={!!source} value={d.name} onChange={(e) => set("name", e.target.value)} /></LabelField>
        <LabelField><span>Kind</span>
          <select value={d.kind} disabled={!!source} onChange={(e) => { setErr(null); setD({ ...d, kind: e.target.value, settings: {}, secrets: {} }); }}>
            <option value="webhook">webhook: a signed call to an address</option>
            {kinds.filter((k) => k.kind !== "webhook").map((k) => <option key={k.kind} value={k.kind} disabled={!admin}>{k.kind}: {k.summary}{admin ? "" : " (administrators only)"}</option>)}
          </select>
        </LabelField>
        {!admin && <p className="faint small">Only an administrator may feed a source from a queue, a stream, a bucket or a calendar: the server opens that connection, and where it goes is a decision about the network.</p>}
        {adapter && kind && kind.fields.map((f) => (
          <LabelField key={f.name}><span>{f.name}{f.required ? " (required)" : ""}</span>
            {f.secret
              ? <input type="password" autoComplete="off" value={d.secrets[f.name] ?? ""} placeholder={source ? "Leave empty to keep it" : f.default}
                  onChange={(e) => setD({ ...d, secrets: { ...d.secrets, [f.name]: e.target.value } })} aria-describedby={`h-${f.name}`} />
              : <input value={d.settings[f.name] ?? ""} placeholder={f.default} onChange={(e) => setD({ ...d, settings: { ...d.settings, [f.name]: e.target.value } })} aria-describedby={`h-${f.name}`} />}
            <span id={`h-${f.name}`} className="faint small">{f.help}{f.secret ? ". Kept sealed; never shown again." : ""}</span>
          </LabelField>
        ))}
        {source && adapter && <p className="faint small">To change the connection, enter its credentials again: the settings are checked together.</p>}
        <LabelField><span>Inputs, one per line as input=expression</span><textarea rows={3} value={d.mapping} onChange={(e) => set("mapping", e.target.value)} /></LabelField>
        <LabelField><span>Filter (must be true)</span><input value={d.filter} onChange={(e) => set("filter", e.target.value)} /></LabelField>
        <LabelField><span>Dedupe key</span><input value={d.dedupe} onChange={(e) => set("dedupe", e.target.value)} /></LabelField>
        <LabelField><span>Debounce seconds</span><input inputMode="numeric" value={d.debounce} onChange={(e) => set("debounce", e.target.value)} /></LabelField>
        <BtnPrimary disabled={busy || blocked}>{source ? "Save" : "Make the source"}</BtnPrimary>{" "}
        <Button onClick={onCancel}>Cancel</Button>
      </form>
    </Sheet>
  );
}

export default EventSourcesPage;
