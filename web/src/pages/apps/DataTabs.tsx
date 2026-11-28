import { useCallback, useMemo, useState } from "react";
import { call } from "../../api";
import { canOperate, useMe } from "../../auth";
import { ToggleRules } from "../../components/ToggleRules";
import { ErrorBox } from "../../components/ui";
import { useLoad } from "../../guided/useLoad";
import { Dialog } from "../../kit/Dialog";
import { Button, LinkButton, Sheet } from "../../kit/layout";
import { Chip } from "../../kit/Status";
import { DivLoading } from "../../kit/bits";
import { clock } from "../../format";
import { TOGGLE_KINDS, TOGGLE_TYPES, togglesApi, type EnvView, type Toggle, type ToggleState, type ToggleType } from "../../togglesApi";
import { variablesApi, type VarEntry } from "../../variablesApi";
import type { AppCtx } from "./ctx";
import { ConnectApp } from "./ConnectApp";
import { compareVariables } from "./model";

const enc = encodeURIComponent;

// ---- feature toggles of this environment ----

/** The toggles of the application's Repository as they are in this environment, with a way to change each (audited, with a reason, through the same safeguards as anywhere) and to add one. */
export function TogglesTab({ ctx }: { ctx: AppCtx }) {
  const me = useMe();
  const fn = useCallback((bg: boolean) => togglesApi.list(ctx.repo, bg), [ctx.repo]);
  const list = useLoad(fn, 20000);
  const [edit, setEdit] = useState<Toggle | null>(null);
  const [making, setMaking] = useState(false);
  const can = !!me?.admin || canOperate(me, ctx.repo);
  const rows = (list.data?.toggles ?? []).map((t) => ({ t, e: t.environments.find((x) => x.environment === ctx.environment) }));
  return (
    <Sheet title="Feature toggles" actions={<span className="ap-actions">
      <span className="faint small">in {ctx.environment}</span>
      {can && <Button sm kind="pri" icon="plus" onClick={() => setMaking(true)}>New toggle</Button>}
      <LinkButton sm href={`/projects/${enc(ctx.repo)}/toggles`} icon="arrow">All environments</LinkButton>
    </span>}>
      <ErrorBox error={list.error} />
      {!list.data && list.error == null && <DivLoading>Loading…</DivLoading>}
      {list.data && rows.length === 0 && <p className="sh-b faint">No toggles yet. A toggle lets this application turn something on, off or to a share of users without a launch.</p>}
      {rows.length > 0 && (
        <ul className="rowlist" data-testid="toggles">
          {rows.map(({ t, e }) => (
            <li key={t.key}>
              <div className="main"><div className="nm mono">{t.key}</div><div className="sb">{t.type} · {t.kind}{t.description ? ` · ${t.description}` : ""}{t.lock ? ` · locked: ${t.lock.reason}` : ""}</div></div>
              <div className="cell">{e ? <Mode e={e} /> : <Chip>Not set here</Chip>}</div>
              <div className="cell">{e?.updated_at ? <span className="faint small">by {e.updated_by}, {clock(e.updated_at)}</span> : null}</div>
              <div className="cell">{can && !t.inherited && !t.lock && e && <Button sm onClick={() => setEdit(t)}>Edit<span className="visually-hidden"> {t.key} in {ctx.environment}</span></Button>}</div>
            </li>
          ))}
        </ul>
      )}
      {list.data && <p className="sh-b faint small">Every change asks why, goes through the environment’s safeguards (an approval where one is required) and is in the audit log and the toggle’s history.</p>}
      {list.data && <ConnectApp ctx={ctx} flag={rows[0]?.t.key ?? "my-flag"} />}
      {edit && <EditToggle project={ctx.repo} toggle={edit} env={ctx.environment} others={(list.data?.toggles ?? []).map((x) => x.key).filter((k) => k !== edit.key)} onClose={() => setEdit(null)} onDone={() => { setEdit(null); list.reload(); }} />}
      {making && <NewToggle project={ctx.repo} onClose={() => setMaking(false)} onDone={() => { setMaking(false); list.reload(); }} />}
    </Sheet>
  );
}

function Mode({ e }: { e: EnvView }) {
  if (!e.configured) return <Chip>Off (never set here)</Chip>;
  const word = e.mode === "off" ? "Off" : e.mode === "on" ? "On" : e.mode === "rollout" ? "Rollout" : "Targeted";
  return <span><Chip tone={e.mode === "off" ? undefined : "ok"}>{word}</Chip> <span className="faint small">{e.serves}</span>{e.waiting > 0 ? <span className="faint small"> · {e.waiting} waiting for approval</span> : null}</span>;
}

function EditToggle({ project, toggle, env, others, onClose, onDone }: { project: string; toggle: Toggle; env: string; others: string[]; onClose: () => void; onDone: () => void }) {
  const cur = toggle.environments.find((x) => x.environment === env)!;
  const [state, setState] = useState<ToggleState>(() => JSON.parse(JSON.stringify(cur.state)) as ToggleState);
  const [reason, setReason] = useState("");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<unknown>(null);
  const [said, setSaid] = useState("");
  const segs = useLoad(useCallback(() => call<{ segments: { name: string }[] }>("GET", `/api/v1/projects/${enc(project)}/toggle-segments`).then((r) => (r.segments ?? []).map((s) => s.name)), [project]));
  const save = async (e: React.FormEvent) => {
    e.preventDefault();
    setBusy(true); setError(null);
    try {
      const out = await togglesApi.setState(project, toggle.key, env, { state, reason: reason.trim() });
      if ("scheduled" in out) setSaid(`Scheduled for ${clock(out.scheduled.run_at)}.`);
      else if (out.waiting) setSaid(`Not made yet: it needs ${out.needs}. Change #${out.change.id} waits for someone else to approve it.`);
      else { onDone(); return; }
      setBusy(false);
    } catch (err) { setError(err); setBusy(false); }
  };
  return (
    <Dialog label={`Edit ${toggle.key} in ${env}`} onClose={onClose} className="ap-modal">
      <div className="pj-head"><h2>Edit <span className="mono">{toggle.key}</span> in {env}</h2><Button sm onClick={onClose}>Cancel</Button></div>
      <form className="ap-form" onSubmit={save}>
        <ToggleRules type={toggle.type} state={state} onChange={setState} segments={segs.data ?? []} otherToggles={others} />
        <label className="field"><span>Why</span><input value={reason} required onChange={(e) => setReason(e.target.value)} /></label>
        <ErrorBox error={error} />
        {said && <p className="callout callout-info" role="status">{said}</p>}
        <div>{said ? <Button type="button" onClick={onDone}>Close</Button> : <Button kind="pri" type="submit" disabled={busy || reason.trim() === ""}>{busy ? "Saving…" : "Save the change"}</Button>}</div>
      </form>
    </Dialog>
  );
}

function NewToggle({ project, onClose, onDone }: { project: string; onClose: () => void; onDone: () => void }) {
  const [key, setKey] = useState("");
  const [type, setType] = useState<ToggleType>("boolean");
  const [kind, setKind] = useState<string>("release");
  const [description, setDescription] = useState("");
  const [reason, setReason] = useState("");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<unknown>(null);
  const go = async (e: React.FormEvent) => {
    e.preventDefault();
    setBusy(true); setError(null);
    try { await togglesApi.create(project, { key: key.trim(), type, kind, description: description.trim() || undefined, reason: reason.trim() }); onDone(); }
    catch (err) { setError(err); setBusy(false); }
  };
  return (
    <Dialog label="New toggle" onClose={onClose}>
      <div className="pj-head"><h2>New toggle</h2><Button sm onClick={onClose}>Cancel</Button></div>
      <form className="ap-form" onSubmit={go}>
        <label className="field"><span>Key</span><input value={key} required onChange={(e) => setKey(e.target.value)} placeholder="checkout-v2" data-autofocus /></label>
        <label className="field"><span>Type</span><select value={type} onChange={(e) => setType(e.target.value as ToggleType)}>{TOGGLE_TYPES.map((x) => <option key={x}>{x}</option>)}</select></label>
        <label className="field"><span>Kind</span><select value={kind} onChange={(e) => setKind(e.target.value)}>{TOGGLE_KINDS.map((x) => <option key={x}>{x}</option>)}</select></label>
        <label className="field"><span>What it does</span><input value={description} onChange={(e) => setDescription(e.target.value)} /></label>
        <label className="field"><span>Why</span><input value={reason} required onChange={(e) => setReason(e.target.value)} /></label>
        <p className="faint small">It starts off everywhere. Switch it on per environment from this tab.</p>
        <ErrorBox error={error} />
        <div><Button kind="pri" type="submit" disabled={busy || !key.trim() || !reason.trim()}>{busy ? "Making…" : "Make the toggle"}</Button></div>
      </form>
    </Dialog>
  );
}

// ---- secrets by reference ----

/** Where this application’s secrets are kept: the reference (the store and key), where it was set and whether it is locked. A value is never read or shown. */
export function SecretsTab({ ctx }: { ctx: AppCtx }) {
  const fn = useCallback((bg: boolean) => variablesApi.project(ctx.repo, ctx.environment, bg), [ctx.repo, ctx.environment]);
  const v = useLoad(fn, 30000);
  const secrets = (v.data?.variables ?? []).filter((x) => x.type === "secret" || x.type === "connection");
  return (
    <Sheet title="Secrets" actions={<span className="faint small">references only, in {ctx.environment}</span>}>
      <ErrorBox error={v.error} />
      {!v.data && v.error == null && <DivLoading>Loading…</DivLoading>}
      {v.data && secrets.length === 0 && <p className="sh-b faint">No secret references are set for {ctx.repo} in {ctx.environment}. Set one as a variable of type “Secret reference”; its value stays in the store and never reaches this server.</p>}
      {secrets.length > 0 && (
        <ul className="rowlist" data-testid="secrets">
          {secrets.map((s) => <SecretRow key={s.name} s={s} />)}
        </ul>
      )}
      <p className="sh-b faint small">A value is never read or shown here: Launchway keeps the reference (which store, which key) and the launch runner reads the value where it is needed. The store’s own version, rotation and list of readers are read in the store; Launchway does not ask it.</p>
    </Sheet>
  );
}

function SecretRow({ s }: { s: VarEntry }) {
  const at = s.from.kind === "level" ? `${s.from.level}${s.from.scope ? " " + s.from.scope : ""}${s.from.environment ? " · " + s.from.environment : ""}` : s.from.kind;
  return (
    <li>
      <div className="main"><div className="nm mono">{s.name}</div><div className="sb">{s.description ?? s.why}</div></div>
      <div className="cell mono">{s.display}</div>
      <div className="cell faint small">set at {at}{s.locked ? " · locked" : ""}</div>
    </li>
  );
}

// ---- configuration compared across environments ----

/** Two environments’ variables side by side: what is the same, what differs and what is in only one. Secrets show their reference, never a value. */
export function ConfigTab({ ctx }: { ctx: AppCtx }) {
  const others = ctx.envNames.filter((e) => e !== ctx.environment);
  const [other, setOther] = useState(others[0] ?? "");
  const [onlyDiff, setOnlyDiff] = useState(true);
  const l = useLoad(useCallback((bg: boolean) => variablesApi.project(ctx.repo, ctx.environment, bg), [ctx.repo, ctx.environment]));
  const r = useLoad(useCallback((bg: boolean) => (other ? variablesApi.project(ctx.repo, other, bg) : Promise.resolve(null)), [ctx.repo, other]));
  const rows = useMemo(() => compareVariables(l.data?.variables ?? [], r.data?.variables ?? []), [l.data, r.data]);
  const shown = onlyDiff ? rows.filter((x) => x.kind !== "same") : rows;
  if (others.length === 0) return <Sheet title="Variables compared across environments"><p className="sh-b faint">This application is in one environment only, so there is nothing to compare it with.</p></Sheet>;
  return (
    <Sheet title="Variables compared across environments" actions={<span className="ap-actions">
      <label>Compare {ctx.environment} with <select value={other} onChange={(e) => setOther(e.target.value)}>{others.map((e) => <option key={e}>{e}</option>)}</select></label>
      <label><input type="checkbox" checked={onlyDiff} onChange={(e) => setOnlyDiff(e.target.checked)} /> Only differences</label>
    </span>}>
      <ErrorBox error={l.error ?? r.error} />
      {(!l.data || !r.data) && l.error == null && r.error == null && <DivLoading>Loading…</DivLoading>}
      {l.data && r.data && shown.length === 0 && <p className="sh-b faint">{rows.length === 0 ? "No variables are set for either environment." : `${ctx.environment} and ${other} have the same ${rows.length} variables.`}</p>}
      {shown.length > 0 && (
        <table className="ap-matrix" data-testid="compare">
          <thead><tr><th scope="col">Variable</th><th scope="col">{ctx.environment}</th><th scope="col">{other}</th></tr></thead>
          <tbody>
            {shown.map((x) => (
              <tr key={x.name} className={`ap-diff-${x.kind}`}>
                <th scope="row" className="mono">{x.name}</th>
                <td className="mono">{x.left ?? <span className="faint">not set</span>}</td>
                <td className="mono">{x.right ?? <span className="faint">not set</span>}</td>
              </tr>
            ))}
          </tbody>
        </table>
      )}
      <p className="sh-b faint small">Secrets show the reference, not a value.</p>
    </Sheet>
  );
}
