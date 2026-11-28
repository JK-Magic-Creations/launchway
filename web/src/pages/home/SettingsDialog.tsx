import { useState } from "react";
import { settingFields, type DashboardItem, type WidgetDef } from "../../api/dashboard";
import type { Project } from "../../api";
import { Dialog } from "../../kit/Dialog";
import { terms } from "../../terms";

/** The editor of a widget's own settings, drawn from the settings the widget's definition declares: a line, a text,
 * an address on this server or one of the projects. */
export function SettingsDialog({ def, item, projects, onSave, onClose }: {
  def: WidgetDef; item: DashboardItem; projects: Project[]; onSave: (settings: Record<string, unknown>) => void; onClose: () => void;
}) {
  const fields = settingFields(def);
  const views = def.views ?? [];
  const filters = def.filters ?? [];
  const [extra, setExtra] = useState<Record<string, string>>(() => Object.fromEntries(["view", ...filters.map((f) => "filter_" + f)].map((k) => [k, typeof item.settings?.[k] === "string" ? (item.settings[k] as string) : ""])));
  const [values, setValues] = useState<Record<string, string>>(() => Object.fromEntries(fields.map((f) => [f.key, typeof item.settings?.[f.key] === "string" ? (item.settings[f.key] as string) : ""])));
  const set = (k: string, v: string) => setValues((x) => ({ ...x, [k]: v }));
  const title = terms().say(def.title);
  const bad = fields.some((f) => f.format === "address" && values[f.key] && (!values[f.key].startsWith("/") || values[f.key].startsWith("//")));
  return (
    <Dialog label={`Edit ${title}`} onClose={onClose} className="hcat">
      <form className="hset" onSubmit={(e) => { e.preventDefault(); if (!bad) onSave({ ...Object.fromEntries(fields.filter((f) => values[f.key]).map((f) => [f.key, values[f.key]])), ...Object.fromEntries(Object.entries(extra).filter(([, v]) => v)) }); }}>
        <div className="sh-h"><h2>Edit {title}</h2></div>
        {fields.map((f) => {
          const id = `hs-${f.key}`;
          const label = terms().say(f.title);
          return (
            <div key={f.key} className="hset-f">
              <label htmlFor={id}>{label}</label>
              {f.format === "textarea" ? <textarea id={id} rows={6} maxLength={f.maxLength} value={values[f.key]} onChange={(e) => set(f.key, e.target.value)} />
                : f.format === "project" ? (
                  <select id={id} value={values[f.key]} onChange={(e) => set(f.key, e.target.value)}>
                    <option value="">Choose one</option>
                    {projects.map((p) => <option key={p.name} value={p.name}>{p.name}</option>)}
                  </select>
                ) : <input id={id} type="text" maxLength={f.maxLength} value={values[f.key]} onChange={(e) => set(f.key, e.target.value)} aria-invalid={f.format === "address" && bad ? true : undefined} />}
              {f.format === "address" && bad && <p role="alert" className="pn-err">The address must be a path on this server, such as /pipelines.</p>}
              {f.format === "textarea" && <p className="wmuted">Markdown: bold, code, links, lists and headings. Only safe formatting is shown.</p>}
            </div>
          );
        })}
        {views.length > 0 && (
          <div className="hset-f">
            <label htmlFor="hs-view">Show it as</label>
            <select id="hs-view" value={extra.view} onChange={(e) => setExtra((x) => ({ ...x, view: e.target.value }))}>
              <option value="">{def.view === "number" ? "A number" : "A list"} (as shipped)</option>
              {views.filter((v) => v !== def.view).map((v) => <option key={v} value={v}>{v === "number" ? "A number" : v === "list" ? "A list" : v}</option>)}
            </select>
          </div>
        )}
        {filters.map((f) => (
          <div key={f} className="hset-f">
            <label htmlFor={"hs-f-" + f}>Only this {f}</label>
            {f === "project" ? (
              <select id="hs-f-project" value={extra.filter_project} onChange={(e) => setExtra((x) => ({ ...x, filter_project: e.target.value }))}>
                <option value="">Every {terms().say("{project}").toLowerCase()}</option>{projects.map((p) => <option key={p.name} value={p.name}>{p.name}</option>)}
              </select>
            ) : <input id={"hs-f-" + f} type="text" maxLength={100} value={extra["filter_" + f]} placeholder="Any" onChange={(e) => setExtra((x) => ({ ...x, ["filter_" + f]: e.target.value }))} />}
          </div>
        ))}
        <div className="hset-a"><button type="submit" className="btn btn-primary" disabled={bad}>Save</button><button type="button" className="btn" onClick={onClose}>Cancel</button></div>
      </form>
    </Dialog>
  );
}
