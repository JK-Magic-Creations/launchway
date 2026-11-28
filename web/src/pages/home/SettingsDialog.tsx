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
  const [values, setValues] = useState<Record<string, string>>(() => Object.fromEntries(fields.map((f) => [f.key, typeof item.settings?.[f.key] === "string" ? (item.settings[f.key] as string) : ""])));
  const set = (k: string, v: string) => setValues((x) => ({ ...x, [k]: v }));
  const title = terms().say(def.title);
  const bad = fields.some((f) => f.format === "address" && values[f.key] && (!values[f.key].startsWith("/") || values[f.key].startsWith("//")));
  return (
    <Dialog label={`Edit ${title}`} onClose={onClose} className="hcat">
      <form className="hset" onSubmit={(e) => { e.preventDefault(); if (!bad) onSave(Object.fromEntries(fields.filter((f) => values[f.key]).map((f) => [f.key, values[f.key]]))); }}>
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
        <div className="hset-a"><button type="submit" className="btn btn-primary" disabled={bad}>Save</button><button type="button" className="btn" onClick={onClose}>Cancel</button></div>
      </form>
    </Dialog>
  );
}
