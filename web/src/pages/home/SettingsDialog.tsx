import { useState } from "react";
import type { DashboardItem } from "../../api/dashboard";
import type { Project } from "../../api";
import type { AnyWidget } from "../../dash/contract";
import { Dialog } from "../../kit/Dialog";
import { terms } from "../../terms";

/** The editor of a widget's own settings, drawn from the settings its definition declares (a line, a text, an address on this
 * server), and of the two choices a shipped widget lets a person make without copying it: show it as a number, and narrow it
 * to one Repository or branch. */
export function SettingsDialog({ def, item, projects, onSave, onClose }: {
  def: AnyWidget; item: DashboardItem; projects: Project[]; onSave: (settings: Record<string, unknown>) => void; onClose: () => void;
}) {
  const fields = Object.entries(def.settings ?? {});
  const number = !!def.controls?.asNumber;
  const filters = def.controls?.filters ?? [];
  const text = (k: string) => (typeof item.settings?.[k] === "string" ? (item.settings[k] as string) : "");
  // A Repository is kept under the machine key `project`.
  const key = (f: string) => "filter_" + (f === "repository" ? "project" : f);
  const [extra, setExtra] = useState<Record<string, string>>(() => Object.fromEntries(["view", ...filters.map(key)].map((k) => [k, text(k)])));
  const [values, setValues] = useState<Record<string, string>>(() => Object.fromEntries(fields.map(([k]) => [k, text(k)])));
  const set = (k: string, v: string) => setValues((x) => ({ ...x, [k]: v }));
  const title = terms().say(def.title);
  const bad = fields.some(([k, f]) => f.format === "address" && values[k] && (!values[k].startsWith("/") || values[k].startsWith("//")));
  return (
    <Dialog label={`Edit ${title}`} onClose={onClose} className="hcat">
      <form className="hset" onSubmit={(e) => { e.preventDefault(); if (!bad) onSave({ ...Object.fromEntries(fields.filter(([k]) => values[k]).map(([k]) => [k, values[k]])), ...Object.fromEntries(Object.entries(extra).filter(([, v]) => v)) }); }}>
        <div className="sh-h"><h2>Edit {title}</h2></div>
        {fields.map(([k, f]) => {
          const id = `hs-${k}`;
          return (
            <div key={k} className="hset-f">
              <label htmlFor={id}>{terms().say(f.title)}</label>
              {f.format === "textarea" ? <textarea id={id} rows={6} maxLength={f.max} value={values[k]} onChange={(e) => set(k, e.target.value)} />
                : <input id={id} type="text" maxLength={f.max} value={values[k]} onChange={(e) => set(k, e.target.value)} aria-invalid={f.format === "address" && bad ? true : undefined} />}
              {f.format === "address" && bad && <p role="alert" className="pn-err">The address must be a path on this server, such as /pipelines.</p>}
              {f.format === "textarea" && <p className="wmuted">Markdown: bold, code, links, lists and headings. Only safe formatting is shown.</p>}
            </div>
          );
        })}
        {number && (
          <div className="hset-f">
            <label htmlFor="hs-view">Show it as</label>
            <select id="hs-view" value={extra.view} onChange={(e) => setExtra((x) => ({ ...x, view: e.target.value }))}>
              <option value="">A list (as shipped)</option>
              <option value="number">A number</option>
            </select>
          </div>
        )}
        {filters.map((f) => (
          <div key={f} className="hset-f">
            <label htmlFor={"hs-f-" + f}>Only this {f === "repository" ? terms().say("{project}") : f}</label>
            {f === "repository" ? (
              <select id="hs-f-repository" value={extra[key(f)]} onChange={(e) => setExtra((x) => ({ ...x, [key(f)]: e.target.value }))}>
                <option value="">Every {terms().say("{project}").toLowerCase()}</option>{projects.map((p) => <option key={p.name} value={p.name}>{p.name}</option>)}
              </select>
            ) : <input id={"hs-f-" + f} type="text" maxLength={100} value={extra[key(f)]} placeholder="Any" onChange={(e) => setExtra((x) => ({ ...x, [key(f)]: e.target.value }))} />}
          </div>
        ))}
        <div className="hset-a"><button type="submit" className="btn btn-primary" disabled={bad}>Save</button><button type="button" className="btn" onClick={onClose}>Cancel</button></div>
      </form>
    </Dialog>
  );
}
