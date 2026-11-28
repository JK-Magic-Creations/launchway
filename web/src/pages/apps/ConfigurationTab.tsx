import { useCallback, useMemo, useState } from "react";
import { appConfigApi, SETTING_TYPES, type ConfigChange, type Delivered, type Setting, type SettingMode, type SettingType, type SettingValue } from "../../appConfigApi";
import { canOperate, useMe } from "../../auth";
import { ErrorBox } from "../../components/ui";
import { clock } from "../../format";
import { useLoad } from "../../guided/useLoad";
import { Dialog } from "../../kit/Dialog";
import { Button, Sheet } from "../../kit/layout";
import { Chip } from "../../kit/Status";
import { DivLoading } from "../../kit/bits";
import type { AppCtx } from "./ctx";
import { changeWords, diffLines, DRIFT_WORDS, driftState, parseSetting, showSetting } from "./configModel";

type Section = "values" | "compare" | "history" | "delivery";
const SECTIONS: { id: Section; label: string }[] = [{ id: "values", label: "Values" }, { id: "compare", label: "Compare environments" }, { id: "history", label: "History" }, { id: "delivery", label: "Delivery and drift" }];

/** An application's configuration in this environment: typed settings with their rules, which are live (served to the running application over OpenFeature) and which static (delivered to the runtime), who changed them and whether what runs still matches. */
export function AppConfigTab({ ctx }: { ctx: AppCtx }) {
  const [section, setSection] = useState<Section>("values");
  return (
    <div className="ap-page">
      <Sheet title="Configuration" actions={<span className="ap-actions" role="group" aria-label="Parts of the configuration">
        {SECTIONS.map((s) => <Button key={s.id} sm kind={section === s.id ? "pri" : undefined} aria-pressed={section === s.id} onClick={() => setSection(s.id)}>{s.label}</Button>)}
      </span>}>
        {section === "values" && <ValuesPane ctx={ctx} />}
        {section === "compare" && <ComparePane ctx={ctx} />}
        {section === "history" && <HistoryPaneCfg ctx={ctx} />}
        {section === "delivery" && <DeliveryPane ctx={ctx} />}
      </Sheet>
    </div>
  );
}

function useCan(ctx: AppCtx) {
  const me = useMe();
  return !!me?.admin || canOperate(me, ctx.repo);
}

function ValuesPane({ ctx }: { ctx: AppCtx }) {
  const can = useCan(ctx);
  const view = useLoad(useCallback((bg: boolean) => appConfigApi.view(ctx.repo, ctx.service, ctx.environment, bg), [ctx.repo, ctx.service, ctx.environment]), 20000);
  const del = useLoad(useCallback((bg: boolean) => appConfigApi.delivery(ctx.repo, ctx.service, bg), [ctx.repo, ctx.service]), 30000);
  const [edit, setEdit] = useState<SettingValue | null>(null);
  const [making, setMaking] = useState(false);
  const [importing, setImporting] = useState(false);
  const [said, setSaid] = useState("");
  const here = (del.data?.deliveries ?? []).filter((d) => d.environment === ctx.environment);
  const states = here.map((d) => driftState(d));
  const badge = states.includes("drifted") ? "drifted" : states.includes("failed") ? "failed" : states.includes("behind") ? "behind" : states.includes("ok") ? "ok" : "none";
  const values = view.data?.values ?? [];
  const waiting = (view.data?.waiting ?? []).filter((w) => !w.environment || w.environment === ctx.environment);
  return (
    <>
      <div className="ap-tools">
        <span className="ap-actions">
          <span className="faint small">in {ctx.environment}</span>
          {badge !== "none" && <Chip tone={badge === "ok" ? "ok" : badge === "behind" ? "warn" : "bad"} icon={badge === "ok" ? "check" : "alert"}>{DRIFT_WORDS[badge]}</Chip>}
        </span>
        {can && <span className="ap-actions"><Button sm onClick={() => setImporting(true)}>Import</Button><Button sm kind="pri" icon="plus" onClick={() => setMaking(true)}>New setting</Button></span>}
      </div>
      <ErrorBox error={view.error} />
      {!view.data && view.error == null && <DivLoading>Loading…</DivLoading>}
      {said && <p className="callout callout-info" role="status">{said}</p>}
      {waiting.length > 0 && <Waiting project={ctx.repo} changes={waiting} can={can} onDone={() => { view.reload(); }} />}
      {view.data && values.length === 0 && <p className="sh-b faint">No settings are defined for {ctx.service} yet. A setting is a typed value (text, number, true or false, JSON, a duration, or a reference to a secret) that the application reads, with rules about what it may be. Import a file you already have, or make one.</p>}
      {values.length > 0 && (
        <ul className="rowlist" data-testid="settings">
          {values.map((v) => (
            <li key={v.name}>
              <div className="main"><div className="nm mono">{v.name}</div><div className="sb">{v.type}{v.description ? ` · ${v.description}` : ""}</div></div>
              <div className="cell"><Chip tone={v.mode === "live" ? "run" : undefined}>{v.mode === "live" ? "Live" : "Static"}</Chip></div>
              <div className="cell mono" data-testid={`value-${v.name}`}>{v.set ? showSetting(v.value) : <span className="faint">not set here</span>}{v.conflict && <span className="ap-prod"> conflict</span>}</div>
              <div className="cell faint small">{v.why.rule}</div>
              <div className="cell">{can && <Button sm onClick={() => setEdit(v)}>Edit<span className="visually-hidden"> {v.name} in {ctx.environment}</span></Button>}</div>
            </li>
          ))}
        </ul>
      )}
      <p className="sh-b faint small">A live setting is read by the running application over OpenFeature without a restart; a static one is delivered to the runtime. Secrets are references: the value stays in its store. Every change asks why, goes through {ctx.environment}’s safeguards (an approval where it is protected; going back is never held) and is in the history.</p>
      {edit && <EditValue ctx={ctx} v={edit} setting={view.data?.settings.find((s) => s.name === edit.name)} onClose={() => setEdit(null)} onDone={(m) => { setEdit(null); setSaid(m); view.reload(); del.reload(); }} />}
      {making && <NewSetting ctx={ctx} onClose={() => setMaking(false)} onDone={() => { setMaking(false); view.reload(); }} />}
      {importing && <ImportDialog ctx={ctx} onClose={() => setImporting(false)} onDone={() => { setImporting(false); view.reload(); }} />}
    </>
  );
}

function Waiting({ project, changes, can, onDone }: { project: string; changes: ConfigChange[]; can: boolean; onDone: () => void }) {
  const [error, setError] = useState<unknown>(null);
  const act = async (id: number, what: "approve" | "reject" | "withdraw") => {
    setError(null);
    try { await appConfigApi.decide(project, id, what, ""); onDone(); } catch (e) { setError(e); }
  };
  return (
    <div className="ap-rule" role="region" aria-label="Changes waiting for approval">
      <strong>Waiting for approval</strong>
      <ul className="rowlist">
        {changes.map((c) => (
          <li key={c.id}>
            <div className="main"><div className="nm mono">{c.name} → {showSetting(c.new)}</div><div className="sb">{c.actor} asked in {c.environment || "every environment"}: {c.reason}</div></div>
            <div className="cell">{can && <><Button sm onClick={() => act(c.id, "approve")}>Approve<span className="visually-hidden"> change {c.id}</span></Button> <Button sm onClick={() => act(c.id, "reject")}>Reject<span className="visually-hidden"> change {c.id}</span></Button></>}</div>
          </li>
        ))}
      </ul>
      <ErrorBox error={error} />
    </div>
  );
}

function EditValue({ ctx, v, setting, onClose, onDone }: { ctx: AppCtx; v: SettingValue; setting?: Setting; onClose: () => void; onDone: (said: string) => void }) {
  const [text, setText] = useState(v.set ? showSetting(v.value) : "");
  const [zone, setZone] = useState("");
  const [owner, setOwner] = useState("application");
  const [reason, setReason] = useState("");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<unknown>(null);
  const hasSafe = v.safe !== undefined && v.safe !== null;
  const save = async (e: React.FormEvent, unset = false) => {
    e.preventDefault();
    setBusy(true); setError(null);
    try {
      const value = unset ? undefined : parseSetting(v.type, text);
      const out = await appConfigApi.set(ctx.repo, ctx.service, v.name, { environment: ctx.environment, zone: zone || undefined, owner, value, unset, reason: reason.trim() });
      onDone(out.waiting ? `Waiting: ${out.needs ?? "an approval"}. The value does not change until it is approved.` : `${v.name} is changed in ${ctx.environment}.`);
    } catch (err) { setError(err instanceof Error && !("status" in err) ? new Error(err.message) : err); setBusy(false); }
  };
  const retreat = async () => {
    setBusy(true); setError(null);
    try { await appConfigApi.retreat(ctx.repo, ctx.service, v.name, { environment: ctx.environment, zone: zone || undefined, reason: reason.trim() || "retreat" }); onDone(`${v.name} went back. A retreat is never held for approval, and it is recorded.`); }
    catch (err) { setError(err); setBusy(false); }
  };
  return (
    <Dialog label={`Edit ${v.name} in ${ctx.environment}`} onClose={onClose} className="ap-modal">
      <div className="pj-head"><h2>Edit <span className="mono">{v.name}</span> in {ctx.environment}</h2><Button sm onClick={onClose}>Cancel</Button></div>
      <form className="ap-form" onSubmit={(e) => save(e)}>
        <label className="field"><span>Value ({v.type}{v.type === "secret" ? ", a reference such as vault://team/app#key" : ""})</span>
          {v.type === "json" ? <textarea rows={6} value={text} onChange={(e) => setText(e.target.value)} className="mono" /> : <input value={text} onChange={(e) => setText(e.target.value)} className="mono" data-autofocus />}</label>
        {setting?.rules && <p className="faint small">Rules: {Object.entries(setting.rules).filter(([k]) => k !== "schema").map(([k, x]) => `${k} ${showSetting(x)}`).join(", ") || "none"}{setting.rules.schema ? ", a JSON schema" : ""}.</p>}
        <label className="field"><span>Zone (optional)</span><input value={zone} onChange={(e) => setZone(e.target.value)} placeholder="eu-west" /></label>
        <label className="field"><span>For</span><select value={owner} onChange={(e) => setOwner(e.target.value)}><option value="application">this application</option><option value="repository">every application of {ctx.repo}</option></select></label>
        <label className="field"><span>Why</span><input value={reason} onChange={(e) => setReason(e.target.value)} /></label>
        <p className="faint small">{v.why.rule}.{hasSafe ? ` The safe value is ${showSetting(v.safe)}.` : ""}</p>
        <ErrorBox error={error} />
        <div className="ap-actions">
          <Button kind="pri" type="submit" disabled={busy || reason.trim() === ""}>{busy ? "Saving…" : "Save the change"}</Button>
          {v.set && <Button type="button" disabled={busy} onClick={retreat}>{hasSafe ? "Go back to the safe value" : "Go back to the previous value"}</Button>}
          {v.set && <Button type="button" disabled={busy || reason.trim() === ""} onClick={(e) => save(e, true)}>Remove the value</Button>}
        </div>
      </form>
    </Dialog>
  );
}

function NewSetting({ ctx, onClose, onDone }: { ctx: AppCtx; onClose: () => void; onDone: () => void }) {
  const [name, setName] = useState("");
  const [type, setType] = useState<SettingType>("string");
  const [mode, setMode] = useState<SettingMode>("static");
  const [description, setDescription] = useState("");
  const [safe, setSafe] = useState("");
  const [min, setMin] = useState("");
  const [max, setMax] = useState("");
  const [regex, setRegex] = useState("");
  const [reason, setReason] = useState("");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<unknown>(null);
  const go = async (e: React.FormEvent) => {
    e.preventDefault();
    setBusy(true); setError(null);
    try {
      const rules: Record<string, unknown> = {};
      if (type === "number" && min !== "") rules.min = Number(min);
      if (type === "number" && max !== "") rules.max = Number(max);
      if (type === "string" && regex !== "") rules.regex = regex;
      await appConfigApi.define(ctx.repo, ctx.service, name.trim(), { type, mode, description: description.trim() || undefined, rules, safe: safe === "" ? undefined : parseSetting(type, safe), reason: reason.trim() });
      onDone();
    } catch (err) { setError(err); setBusy(false); }
  };
  return (
    <Dialog label="New setting" onClose={onClose}>
      <div className="pj-head"><h2>New setting</h2><Button sm onClick={onClose}>Cancel</Button></div>
      <form className="ap-form" onSubmit={go}>
        <label className="field"><span>Name</span><input value={name} required onChange={(e) => setName(e.target.value)} placeholder="db.pool_size" data-autofocus /></label>
        <label className="field"><span>Type</span><select value={type} onChange={(e) => { const t = e.target.value as SettingType; setType(t); if (t === "secret") setMode("static"); }}>{SETTING_TYPES.map((x) => <option key={x}>{x}</option>)}</select></label>
        <label className="field"><span>How the application gets it</span><select value={mode} onChange={(e) => setMode(e.target.value as SettingMode)} disabled={type === "secret"}><option value="static">Static: delivered to the runtime</option><option value="live">Live: read over OpenFeature, no restart</option></select></label>
        {type === "number" && <><label className="field"><span>Smallest</span><input value={min} onChange={(e) => setMin(e.target.value)} inputMode="decimal" /></label><label className="field"><span>Largest</span><input value={max} onChange={(e) => setMax(e.target.value)} inputMode="decimal" /></label></>}
        {type === "string" && <label className="field"><span>Pattern the text must match (optional)</span><input value={regex} onChange={(e) => setRegex(e.target.value)} className="mono" /></label>}
        <label className="field"><span>Safe value (what going back sets; optional)</span><input value={safe} onChange={(e) => setSafe(e.target.value)} className="mono" /></label>
        <label className="field"><span>What it is for</span><input value={description} onChange={(e) => setDescription(e.target.value)} /></label>
        <label className="field"><span>Why</span><input value={reason} onChange={(e) => setReason(e.target.value)} /></label>
        <ErrorBox error={error} />
        <div><Button kind="pri" type="submit" disabled={busy || !name.trim()}>{busy ? "Making…" : "Make the setting"}</Button></div>
      </form>
    </Dialog>
  );
}

function ImportDialog({ ctx, onClose, onDone }: { ctx: AppCtx; onClose: () => void; onDone: () => void }) {
  const [format, setFormat] = useState("env");
  const [text, setText] = useState("");
  const [reason, setReason] = useState("");
  const [plan, setPlan] = useState<{ name: string; type: string; result: string; detail?: string }[] | null>(null);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<unknown>(null);
  const run = async (apply: boolean) => {
    setBusy(true); setError(null);
    try {
      const out = await appConfigApi.import(ctx.repo, ctx.service, { environment: ctx.environment, format, text, apply, reason: reason.trim() });
      setPlan(out.items);
      if (apply) onDone();
    } catch (err) { setError(err); }
    setBusy(false);
  };
  return (
    <Dialog label="Import configuration" onClose={onClose} className="ap-modal">
      <div className="pj-head"><h2>Import into {ctx.environment}</h2><Button sm onClick={onClose}>Cancel</Button></div>
      <div className="ap-form">
        <label className="field"><span>What it is</span><select value={format} onChange={(e) => setFormat(e.target.value)}><option value="env">An environment file (NAME=value)</option><option value="configmap">A Kubernetes ConfigMap (YAML)</option></select></label>
        <label className="field"><span>Paste it here</span><textarea rows={8} className="mono" value={text} onChange={(e) => { setText(e.target.value); setPlan(null); }} /></label>
        <label className="field"><span>Why</span><input value={reason} onChange={(e) => setReason(e.target.value)} /></label>
        <p className="faint small">A name that looks like a secret (a password, token or key) is never imported: its value is not kept. Make a reference to the secret’s store instead.</p>
        {plan && <table className="ap-matrix" data-testid="import-plan"><thead><tr><th scope="col">Name</th><th scope="col">Type</th><th scope="col">Result</th></tr></thead><tbody>
          {plan.map((i) => <tr key={i.name}><th scope="row" className="mono">{i.name}</th><td>{i.type}</td><td>{i.result}{i.detail ? ` — ${i.detail}` : ""}</td></tr>)}</tbody></table>}
        <ErrorBox error={error} />
        <div className="ap-actions"><Button disabled={busy || !text.trim()} onClick={() => run(false)}>Show what would happen</Button><Button kind="pri" disabled={busy || !text.trim() || !reason.trim()} onClick={() => run(true)}>Import</Button></div>
      </div>
    </Dialog>
  );
}

function ComparePane({ ctx }: { ctx: AppCtx }) {
  const others = ctx.envNames.filter((e) => e !== ctx.environment);
  const [other, setOther] = useState(others[0] ?? "");
  const r = useLoad(useCallback(() => (other ? appConfigApi.compare(ctx.repo, ctx.service, ctx.environment, other) : Promise.resolve(null)), [ctx.repo, ctx.service, ctx.environment, other]));
  if (others.length === 0) return <p className="sh-b faint">This application is in one environment only, so there is nothing to compare it with.</p>;
  return (
    <>
      <div className="ap-tools"><label>Compare {ctx.environment} with <select value={other} onChange={(e) => setOther(e.target.value)}>{others.map((e) => <option key={e}>{e}</option>)}</select></label></div>
      <ErrorBox error={r.error} />
      {!r.data && r.error == null && <DivLoading>Loading…</DivLoading>}
      {r.data && r.data.changes.length === 0 && <p className="sh-b faint">{ctx.environment} and {other} have the same {r.data.same} settings.</p>}
      {r.data && r.data.changes.length > 0 && (
        <table className="ap-matrix" data-testid="cfg-compare">
          <thead><tr><th scope="col">Setting</th><th scope="col">{ctx.environment}</th><th scope="col">{other}</th></tr></thead>
          <tbody>{r.data.changes.map((c) => (
            <tr key={c.name} className={c.kind === "changed" ? "ap-diff-different" : "ap-diff-only-left"}>
              <th scope="row" className="mono">{c.name}</th>
              <td className="mono">{c.kind === "added" ? <span className="faint">not set</span> : showSetting(c.from)}</td>
              <td className="mono">{c.kind === "removed" ? <span className="faint">not set</span> : showSetting(c.to)}</td>
            </tr>))}</tbody>
        </table>
      )}
      {r.data && r.data.same > 0 && r.data.changes.length > 0 && <p className="sh-b faint small">{r.data.same} more are the same.</p>}
    </>
  );
}

function HistoryPaneCfg({ ctx }: { ctx: AppCtx }) {
  const h = useLoad(useCallback((bg: boolean) => appConfigApi.history(ctx.repo, ctx.service, ctx.environment, "", bg), [ctx.repo, ctx.service, ctx.environment]), 30000);
  const can = useCan(ctx);
  const [open, setOpen] = useState<number | null>(null);
  const [error, setError] = useState<unknown>(null);
  const revert = async (c: ConfigChange) => {
    setError(null);
    try { await appConfigApi.decide(ctx.repo, c.id, "revert", "reverted from the history"); h.reload(); } catch (e) { setError(e); }
  };
  const changes = h.data?.changes ?? [];
  return (
    <>
      <ErrorBox error={h.error ?? error} />
      {!h.data && h.error == null && <DivLoading>Loading…</DivLoading>}
      {h.data && changes.length === 0 && <p className="sh-b faint">Nothing has changed in {ctx.environment} yet.</p>}
      {changes.length > 0 && (
        <ul className="rowlist" data-testid="cfg-history">
          {changes.map((c) => (
            <li key={c.id}>
              <div className="main"><div className="nm">{changeWords(c)}</div><div className="sb">{clock(c.at)}{c.reason ? ` · ${c.reason}` : ""}{c.change_record ? ` · change record ${c.change_record}` : ""}</div>
                {open === c.id && <pre className="ap-pre" aria-label={`What change ${c.id} did`}>{diffLines(c.old, c.new).map((l, i) => <span key={i} className={l.kind === "add" ? "ap-diff-only-right" : l.kind === "del" ? "ap-diff-only-left" : undefined}>{l.kind === "add" ? "+ " : l.kind === "del" ? "- " : "  "}{l.text}{"\n"}</span>)}</pre>}
              </div>
              <div className="cell"><Button sm aria-expanded={open === c.id} onClick={() => setOpen(open === c.id ? null : c.id)}>{open === c.id ? "Hide" : "Show"} the difference<span className="visually-hidden"> of change {c.id}</span></Button>{" "}
                {can && c.status === "applied" && (c.action === "set" || c.action === "unset") && <Button sm onClick={() => revert(c)}>Revert<span className="visually-hidden"> change {c.id}</span></Button>}</div>
            </li>
          ))}
        </ul>
      )}
    </>
  );
}

function DeliveryPane({ ctx }: { ctx: AppCtx }) {
  const d = useLoad(useCallback((bg: boolean) => appConfigApi.delivery(ctx.repo, ctx.service, bg), [ctx.repo, ctx.service]), 20000);
  const rows = useMemo(() => d.data?.deliveries ?? [], [d.data]);
  const [file, setFile] = useState<{ title: string; body: string; step: string } | null>(null);
  const [error, setError] = useState<unknown>(null);
  const download = async (x: Delivered) => {
    setError(null);
    try { const r = await appConfigApi.render(ctx.repo, ctx.service, x.environment, x.spec.host?.format ?? "env"); setFile({ title: `${x.environment} (${x.spec.runtime})`, body: r.body, step: r.step }); } catch (e) { setError(e); }
  };
  return (
    <>
      <ErrorBox error={d.error ?? error} />
      {!d.data && d.error == null && <DivLoading>Loading…</DivLoading>}
      {d.data && rows.length === 0 && <p className="sh-b faint">No environment receives {ctx.service}’s static settings from Launchway yet. Set how with <span className="mono">launchway config app delivery-set</span>: a ConfigMap on Kubernetes (written by the deploy runner, which only calls out to the server), a file and a step on a machine, a step for a function.</p>}
      {rows.length > 0 && (
        <ul className="rowlist" data-testid="deliveries">
          {rows.map((x) => {
            const s = driftState(x);
            return (
              <li key={`${x.environment}/${x.zone ?? ""}`}>
                <div className="main"><div className="nm">{x.environment}{x.zone ? ` / ${x.zone}` : ""}</div>
                  <div className="sb">{x.spec.runtime}{x.spec.kubernetes ? ` · ${x.spec.kubernetes.namespace}/${x.spec.kubernetes.config_map ?? ""} · reload ${x.spec.kubernetes.reload ?? "file"}` : ""}{x.spec.host ? ` · ${x.spec.host.path}` : ""}{x.result ? ` · ${x.result}` : ""}</div>
                  {(x.drift ?? []).length > 0 && <ul className="small" aria-label={`Differences in ${x.environment}`}>{x.drift!.map((f) => <li key={f.name}><span className="mono">{f.name}</span>: {f.kind === "missing" ? "missing in the cluster" : f.kind === "extra" ? `only in the cluster (${f.observed})` : `Launchway holds ${f.held}, the cluster has ${f.observed}`}</li>)}</ul>}
                </div>
                <div className="cell">{s !== "none" ? <Chip tone={s === "ok" ? "ok" : s === "behind" ? "warn" : "bad"}>{DRIFT_WORDS[s]}</Chip> : <Chip>{x.channel === "manual" ? "File and step" : "Not seen yet"}</Chip>}</div>
                <div className="cell">{x.channel === "manual" && <Button sm onClick={() => download(x)}>Show the file<span className="visually-hidden"> for {x.environment}</span></Button>}</div>
              </li>
            );
          })}
        </ul>
      )}
      {file && (
        <Dialog label={`Rendered settings for ${file.title}`} onClose={() => setFile(null)} className="ap-modal">
          <div className="pj-head"><h2>Settings for {file.title}</h2><Button sm onClick={() => setFile(null)}>Close</Button></div>
          <pre className="ap-pre" aria-label="The file">{file.body}</pre>
          <pre className="ap-pre" aria-label="A step that puts it in place">{file.step}</pre>
        </Dialog>
      )}
      <p className="sh-b faint small">Kubernetes is delivered by the deploy runner, which only calls out to Launchway and looks at the ConfigMap every few minutes to find drift. A machine or a function is given a file and a step to adapt: no runner reaches it yet.</p>
    </>
  );
}
