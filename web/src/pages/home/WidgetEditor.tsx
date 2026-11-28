import { useEffect, useState } from "react";
import type { Project } from "../../api";
import { dashboardApi, type Audience, type CustomList, type CustomWidget, type WidgetSize, type WidgetView } from "../../api/dashboard";
import { ErrorBox } from "../../components/ui";
import { announce } from "../../kit/announce";
import { Dialog } from "../../kit/Dialog";

type Draft = Omit<CustomWidget, "id" | "owner" | "updated_at" | "may_edit">;
const BLANK: Draft = { title: "", description: "", view: "list", sizes: ["m"], audience: "person", settings: {}, source: { kind: "query", query: { entity: "runs", filters: {}, limit: 10 } } };
const VIEW_WORD: Record<string, string> = { list: "List", number: "Number", chart: "Chart", table: "Table", "line-of-changes": "Line of changes" };
const SIZE_WORD: Record<WidgetSize, string> = { s: "Small", m: "Wide", l: "Full width" };

/** Makes and changes custom widgets: a title, a view, sizes, who sees it and where the data comes from. Nothing is run
 * here: a query is read by the server with the viewer's rights, and code is a lookup step that runs on a runner. */
export function WidgetEditor({ projects, canOrg, leads, onSaved, onClose }: {
  projects: Project[]; canOrg: boolean; leads: string[]; onSaved: (w: CustomWidget) => void; onClose: () => void;
}) {
  const [info, setInfo] = useState<CustomList | null>(null);
  const [draft, setDraft] = useState<Draft>(BLANK);
  const [editing, setEditing] = useState<string | null>(null);
  const [error, setError] = useState<unknown>(null);
  const [busy, setBusy] = useState(false);
  const load = () => dashboardApi.custom().then(setInfo, setError);
  useEffect(() => { load(); }, []);
  const set = <K extends keyof Draft>(k: K, v: Draft[K]) => setDraft((d) => ({ ...d, [k]: v }));
  const src = draft.source;
  const q = src.query ?? { entity: "runs", filters: {}, limit: 10 };
  const setSource = (s: Draft["source"]) => set("source", s);
  const entities = info?.entities ?? {};
  const filterKeys = Object.keys(entities[q.entity] ?? {});

  const save = async () => {
    setBusy(true); setError(null);
    try {
      const body = { ...draft, project: draft.audience === "project" ? draft.project : undefined };
      const w = editing ? await dashboardApi.updateCustom(editing, body) : await dashboardApi.createCustom(body);
      announce(`${w.title} saved.`);
      setEditing(null); setDraft(BLANK); await load(); onSaved(w);
    } catch (e) { setError(e); } finally { setBusy(false); }
  };
  const del = async (w: CustomWidget) => {
    setError(null);
    try { await dashboardApi.deleteCustom(w.id); announce(`${w.title} deleted.`); await load(); } catch (e) { setError(e); }
  };
  const edit = (w: CustomWidget) => { setEditing(w.id); setDraft({ title: w.title, description: w.description ?? "", view: w.view, sizes: w.sizes, audience: w.audience, project: w.project, settings: w.settings ?? {}, source: w.source }); };
  const toggleSize = (z: WidgetSize) => set("sizes", draft.sizes.includes(z) ? draft.sizes.filter((x) => x !== z) : [...draft.sizes, z]);

  return (
    <Dialog label="Custom widgets" onClose={onClose} className="hcat hedit">
      <div className="sh-h"><h2>{editing ? "Change a widget" : "Make a widget"}</h2></div>
      <form onSubmit={(e) => { e.preventDefault(); save(); }}>
        <div className="hset-f"><label htmlFor="cw-title">Title</label><input id="cw-title" type="text" maxLength={80} value={draft.title} onChange={(e) => set("title", e.target.value)} required /></div>
        <div className="hset-f"><label htmlFor="cw-desc">What it shows (optional)</label><input id="cw-desc" type="text" maxLength={300} value={draft.description ?? ""} onChange={(e) => set("description", e.target.value)} /></div>
        <fieldset>
          <legend>How it looks</legend>
          <div className="hset-f"><label htmlFor="cw-view">View</label>
            <select id="cw-view" value={draft.view} onChange={(e) => set("view", e.target.value as WidgetView)}>{(info?.views ?? ["list", "number", "chart", "table", "line-of-changes"]).map((v) => <option key={v} value={v}>{VIEW_WORD[v] ?? v}</option>)}</select></div>
          <div role="group" aria-label="Sizes it may take">
            {(["s", "m", "l"] as WidgetSize[]).map((z) => <label key={z}><input type="checkbox" checked={draft.sizes.includes(z)} onChange={() => toggleSize(z)} /> {SIZE_WORD[z]}</label>)}
          </div>
        </fieldset>
        <fieldset>
          <legend>Who sees it</legend>
          <div className="hset-f"><label htmlFor="cw-aud">Audience</label>
            <select id="cw-aud" value={draft.audience} disabled={!!editing} onChange={(e) => set("audience", e.target.value as Audience)}>
              <option value="person">Only me</option>
              {leads.length > 0 && <option value="project">Everyone in a project</option>}
              {canOrg && <option value="organization">Everyone</option>}
            </select></div>
          {draft.audience === "project" && <div className="hset-f"><label htmlFor="cw-proj">Project</label>
            <select id="cw-proj" value={draft.project ?? ""} disabled={!!editing} onChange={(e) => set("project", e.target.value)}><option value="">Choose one</option>{leads.map((p) => <option key={p} value={p}>{p}</option>)}</select></div>}
        </fieldset>
        <fieldset>
          <legend>Where the data comes from</legend>
          <div className="hset-f"><label htmlFor="cw-kind">Source</label>
            <select id="cw-kind" value={src.kind} onChange={(e) => setSource(e.target.value === "query" ? { kind: "query", query: { entity: "runs", filters: {}, limit: 10 } } : e.target.value === "insights" ? { kind: "insights", insights: { metric: "runs", days: 28 } } : { kind: "code", code: { project: "", step: "" } })}>
              <option value="query">A list from Launchway</option><option value="insights">An Insights measure</option><option value="code">A step that runs code</option></select></div>
          {src.kind === "query" && <>
            <div className="hset-f"><label htmlFor="cw-ent">List of</label>
              <select id="cw-ent" value={q.entity} onChange={(e) => setSource({ kind: "query", query: { ...q, entity: e.target.value, filters: {} } })}>{Object.keys(entities).map((x) => <option key={x} value={x}>{x}</option>)}</select></div>
            {filterKeys.map((k) => {
              const vals = entities[q.entity][k];
              const id = `cw-f-${k}`;
              return (
                <div key={k} className="hset-f"><label htmlFor={id}>{k.replace(/_/g, " ")}</label>
                  {vals ? <select id={id} value={q.filters?.[k] ?? ""} onChange={(e) => setSource({ kind: "query", query: { ...q, filters: { ...q.filters, [k]: e.target.value } } })}><option value="">Any</option>{vals.map((v) => <option key={v} value={v}>{v}</option>)}</select>
                    : <input id={id} type="text" maxLength={100} value={q.filters?.[k] ?? ""} onChange={(e) => setSource({ kind: "query", query: { ...q, filters: { ...q.filters, [k]: e.target.value } } })} />}
                </div>
              );
            })}
            <div className="hset-f"><label htmlFor="cw-lim">Rows (at most 50)</label><input id="cw-lim" type="number" min={1} max={50} value={q.limit ?? 10} onChange={(e) => setSource({ kind: "query", query: { ...q, limit: Number(e.target.value) } })} /></div>
            <div className="hset-f"><label htmlFor="cw-sort">Order</label><select id="cw-sort" value={q.sort ?? "newest"} onChange={(e) => setSource({ kind: "query", query: { ...q, sort: e.target.value } })}><option value="newest">Newest first</option><option value="oldest">Oldest first</option></select></div>
          </>}
          {src.kind === "insights" && <>
            <div className="hset-f"><label htmlFor="cw-met">Measure</label><select id="cw-met" value={src.insights?.metric} onChange={(e) => setSource({ kind: "insights", insights: { ...src.insights!, metric: e.target.value } })}>{(info?.metrics ?? []).map((m) => <option key={m} value={m}>{m.replace(/_/g, " ")}</option>)}</select></div>
            <div className="hset-f"><label htmlFor="cw-days">Days (1 to 90)</label><input id="cw-days" type="number" min={1} max={90} value={src.insights?.days ?? 28} onChange={(e) => setSource({ kind: "insights", insights: { ...src.insights!, days: Number(e.target.value) } })} /></div>
            <div className="hset-f"><label htmlFor="cw-ip">Project (optional)</label><select id="cw-ip" value={src.insights?.project ?? ""} onChange={(e) => setSource({ kind: "insights", insights: { ...src.insights!, project: e.target.value || undefined } })}><option value="">Everything I can see</option>{projects.map((p) => <option key={p.name} value={p.name}>{p.name}</option>)}</select></div>
          </>}
          {src.kind === "code" && <>
            <p className="wmuted">A lookup step of a repository's pipeline runs on a runner and writes a JSON list of rows ({"{"}"value", "label", "description"{"}"}), the same as the lists a form asks for. It gets no secrets. You need the operator role on the repository; people who only read see the last list made.</p>
            <div className="hset-f"><label htmlFor="cw-cp">Repository</label><select id="cw-cp" value={src.code?.project ?? ""} onChange={(e) => setSource({ kind: "code", code: { ...src.code!, project: e.target.value } })}><option value="">Choose one</option>{projects.map((p) => <option key={p.name} value={p.name}>{p.name}</option>)}</select></div>
            <div className="hset-f"><label htmlFor="cw-cf">Pipeline file (optional)</label><input id="cw-cf" type="text" maxLength={200} value={src.code?.file ?? ""} onChange={(e) => setSource({ kind: "code", code: { ...src.code!, file: e.target.value } })} /></div>
            <div className="hset-f"><label htmlFor="cw-cs">Lookup step</label><input id="cw-cs" type="text" maxLength={100} value={src.code?.step ?? ""} onChange={(e) => setSource({ kind: "code", code: { ...src.code!, step: e.target.value } })} /></div>
          </>}
        </fieldset>
        <fieldset>
          <legend>Words and link</legend>
          <div className="hset-f"><label htmlFor="cw-empty">Shown when there is nothing</label><input id="cw-empty" type="text" maxLength={120} value={draft.settings?.empty ?? ""} onChange={(e) => set("settings", { ...draft.settings, empty: e.target.value })} /></div>
          <div className="hset-f"><label htmlFor="cw-unit">Unit of a number</label><input id="cw-unit" type="text" maxLength={20} value={draft.settings?.unit ?? ""} onChange={(e) => set("settings", { ...draft.settings, unit: e.target.value })} /></div>
          <div className="hset-f"><label htmlFor="cw-link">View all goes to (a path on this server)</label><input id="cw-link" type="text" maxLength={300} value={draft.settings?.link ?? ""} onChange={(e) => set("settings", { ...draft.settings, link: e.target.value })} /></div>
        </fieldset>
        <ErrorBox error={error} />
        <div className="hset-a">
          <button type="submit" className="btn btn-primary" disabled={busy || !draft.title.trim() || draft.sizes.length === 0}>{editing ? "Save changes" : "Make the widget"}</button>
          {editing && <button type="button" className="btn" onClick={() => { setEditing(null); setDraft(BLANK); }}>New instead</button>}
          <button type="button" className="btn" onClick={onClose}>Close</button>
        </div>
      </form>
      {info && info.widgets.length > 0 && (
        <section aria-label="Your custom widgets">
          <h3 className="h-sm" style={{ padding: "0 16px" }}>Custom widgets you can use</h3>
          <ul className="hcat-l">
            {info.widgets.map((w) => (
              <li key={w.id}><div><b>{w.title}</b><div className="wmuted">{w.audience === "person" ? "Only you" : w.audience === "project" ? `Everyone in ${w.project}` : "Everyone"} · {w.source.kind}</div></div>
                {w.may_edit && <div className="waside"><button type="button" className="btn btn-sm" aria-label={`Change ${w.title}`} onClick={() => edit(w)}>Change</button><button type="button" className="btn btn-sm btn-danger-outline" aria-label={`Delete ${w.title}`} onClick={() => del(w)}>Delete</button></div>}
              </li>
            ))}
          </ul>
        </section>
      )}
    </Dialog>
  );
}
