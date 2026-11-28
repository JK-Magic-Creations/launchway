import { lazy, Suspense, useCallback, useEffect, useMemo, useRef, useState } from "react";
import type { Me } from "../api";
import { baseId, dashboardApi, settingFields, type Catalog, type DashboardItem, type DashboardLayout, type Following, type SharedOffer, type WidgetDef, type WidgetSize } from "../api/dashboard";
import { useMe } from "../auth";
import { Link } from "../components/ui";
import { ErrorBoundary } from "../components/ErrorBoundary";
import { useInstallation } from "../guided/facts";
import { useLaunchLines } from "../guided/useLaunchLines";
import { announce } from "../kit/announce";
import { DivLoading, DivPage, PSub } from "../kit/bits";
import { Dialog } from "../kit/Dialog";
import { Icon } from "../kit/Icon";
import { PageHead } from "../kit/layout";
import { useNow } from "../live";
import { terms } from "../terms";
import { useHostedRepos } from "./hostedRepos";
import { setScope as setScopeOf, setSettings, add, dashboardRole, moveBy, moveTo, notOnLayout, remove, resize, type RoleId } from "./home/layout";
import { flushSave, queueSave } from "./home/saver";
import { homeSentence, onTheirWay, useNeeds } from "./home/needs";
import { SettingsDialog } from "./home/SettingsDialog";
import { Toasts } from "../dash/toast";
import { rendererOf, scopeOf } from "./home/widgets";
import { whenForgotten } from "../dash/api";
import type { Context, Period } from "../dash/contract";
import { Grid } from "../dash/Grid";
import { registry } from "../dash/registry";
import { Shell } from "../dash/Shell";
import { leadProjects, ShareDialog, SharedBanner } from "./home/Shared";
import "./home/home.css";
import "../dash/dash.css";

const WidgetEditor = lazy(() => import("./home/WidgetEditor").then((m) => ({ default: m.WidgetEditor })));

const SIZE_WORD: Record<WidgetSize, string> = { s: "Small", m: "Wide", l: "Full width" };

/** Home answers one question: what should I do next? A grid of widgets that each person arranges, starting from the
 * default of their role. Everything on it comes from the server's own state. */
export function HomePage() {
  const me = useMe();
  const inst = useInstallation();
  if (!me) return null;
  if (!inst.loaded) return <DivPage><DivLoading>Loading…</DivLoading></DivPage>;
  return <Home me={me} />;
}

/** Repositories Launchway hosts but that no project reads a pipeline from: said plainly, with the way to add one. */
export function HostedWithoutPipelines({ projects, admin }: { projects: number; admin: boolean }) {
  const hosted = useHostedRepos();
  if (projects > 0 || !hosted || hosted.length === 0) return null;
  const n = hosted.length;
  return (
    <section className="card" aria-labelledby="hosted-h">
      <h2 id="hosted-h" className="h-sm">{n} {n === 1 ? "repository" : "repositories"}, none has a pipeline yet</h2>
      <PSub>Launchway hosts {n === 1 ? "this repository" : "these repositories"}, and you can browse {n === 1 ? "it" : "them"} {terms().say("now. Add a {project} to read a pipeline from one and run it on each push.")}</PSub>
      <div className="guided-next-actions">
        {admin && <Link href="/projects/new" className="btn btn-primary">Add a pipeline</Link>}
        <Link href="/projects" className="btn">Browse the code</Link>
      </div>
    </section>
  );
}

type Target = "me" | RoleId;

export function Home({ me }: { me: Me }) {
  const inst = useInstallation();
  const now = useNow(30000);
  const role = useMemo(() => dashboardRole(me), [me]);
  const [catalog, setCatalog] = useState<Catalog | null>(null);
  const [layout, setLayout] = useState<DashboardLayout | null>(null);
  const [customized, setCustomized] = useState(false);
  const [following, setFollowing] = useState<Following | null>(null);
  const [offers, setOffers] = useState<SharedOffer[]>([]);
  const [sharing, setSharing] = useState(false);
  const [making, setMaking] = useState(false);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const [editing, setEditing] = useState(false);
  const [target, setTarget] = useState<Target>("me");
  const [adding, setAdding] = useState(false);
  const [editId, setEditId] = useState<string | null>(null);
  const [gone, setGone] = useState<Set<string>>(new Set());
  const [dragging, setDragging] = useState<string | null>(null);
  const [over, setOver] = useState<string | null>(null);
  const focusId = useRef<string | null>(null);

  // What the Needs you card lists, read once for the card and for the header sentence (the same scope and filters), so setting an entry aside changes both.
  const needsItem = layout?.widgets.find((w) => baseId(w.id) === "needs");
  const needsScope = layout && catalog ? (needsItem?.scope ?? catalog.widgets.find((d) => d.id === "needs")?.scopes?.[0] ?? "all") : null;
  const lines = useLaunchLines(30);
  const needs = useNeeds(needsScope, needsItem, me, now, lines);
  // The sentence reads the answer the Needs you widget reads; when an action there forgets it, the sentence reads again.
  const reloadNeeds = needs.reload;
  useEffect(() => whenForgotten(reloadNeeds), [reloadNeeds]);
  const [period, setPeriod] = useState<Period>(30);
  const local = useMemo(() => ({ installation: inst, lines }), [inst, lines]);

  // The catalog and the person's arrangement; an administrator editing a role's default sees that role's.
  useEffect(() => {
    let live = true;
    dashboardApi.catalog().then((c) => { if (live) setCatalog(c); }).catch(() => { if (live) setError("The widgets could not be loaded."); });
    return () => { live = false; };
  }, []);
  const load = useCallback((t: Target) => {
    const p = t === "me" ? dashboardApi.mine(role).then((d) => ({ layout: d.layout, customized: d.customized, following: d.following, shared: d.shared })) : dashboardApi.role(t).then((d) => ({ layout: d.layout, customized: d.customized, following: null, shared: [] as SharedOffer[] }));
    p.then((d) => { setLayout(d.layout); setCustomized(d.customized); setFollowing(d.following); setOffers(d.shared ?? []); setError(""); }).catch(() => setError("Your Home could not be loaded."));
  }, [role]);
  useEffect(() => { load("me"); }, [load]);

  // Every change is kept a moment after it is made, together with where it goes; it is written at once on Done, when
  // another layout is chosen, on leaving the page and when the tab is closed.
  const save = useCallback((next: DashboardLayout) => {
    setLayout(next);
    queueSave({
      layout: next, target,
      run: () => (target === "me" ? dashboardApi.saveMine(role, next).then((d) => { setCustomized(d.customized); setFollowing(d.following); }) : dashboardApi.saveRole(target, next).then(() => setCustomized(true))),
      failed: () => setError("The change could not be kept. Try again."),
    });
  }, [role, target]);
  useEffect(() => {
    const out = () => flushSave();
    window.addEventListener("pagehide", out);
    return () => { window.removeEventListener("pagehide", out); flushSave(); };
  }, []);
  // After a move or an add the widget keeps (or takes) the focus.
  useEffect(() => {
    if (!focusId.current) return;
    document.querySelector<HTMLElement>(`[data-widget="${focusId.current}"]`)?.focus();
    focusId.current = null;
  }, [layout]);

  const defs = useMemo(() => new Map((catalog?.widgets ?? []).map((d) => [d.id, d])), [catalog]);
  const unavailable = useCallback((id: string, g: boolean) => setGone((s) => { if (s.has(id) === g) return s; const n = new Set(s); if (g) n.add(id); else n.delete(id); return n; }), []);

  if (error && !layout) return <DivPage><p role="alert" className="callout">{error} <button type="button" className="btn btn-sm" onClick={() => load(target)}>Try again</button></p></DivPage>;
  if (!layout || !catalog) return <DivPage><DivLoading>Loading…</DivLoading></DivPage>;

  const sizeOf = (item: DashboardItem) => { const d = defs.get(baseId(item.id)); return d && !d.sizes.includes(item.size) ? d.sizes[0] : item.size; };
  // What a widget on the shared shell is asked: for now the viewing it had as its own scope (until the page has one control), the filters of its item, a period the page holds.
  const ctxOf = (item: DashboardItem, def: WidgetDef, follows?: boolean): Context => ({
    level: "home", viewing: follows ? scopeOf(item, def) : "all", period, viewer: me, now, local,
    repository: typeof item.settings?.filter_project === "string" ? item.settings.filter_project : undefined,
    branch: typeof item.settings?.filter_branch === "string" ? item.settings.filter_branch : undefined,
  });
  const place = (id: string) => `${layout.widgets.findIndex((w) => w.id === id) + 1} of ${layout.widgets.length}`;
  const move = (id: string, to: number | -1 | 1, relative?: boolean) => {
    const next = relative ? moveBy(layout, id, to as -1 | 1) : moveTo(layout, id, to);
    if (next === layout) return;
    focusId.current = id;
    save(next);
    announce(`${terms().say(defs.get(id)?.title ?? id)} moved to ${next.widgets.findIndex((w) => w.id === id) + 1} of ${next.widgets.length}.`);
  };
  const reset = async () => {
    try {
      await flushSave();
      const l = target === "me" ? (await dashboardApi.resetMine(role)).layout : (await dashboardApi.resetRole(target)).layout;
      setLayout(l); setCustomized(false); announce(target === "me" ? "Home is back to the default of your role." : "The default is back to the built-in one.");
    } catch { setError("It could not be reset. Try again."); }
  };
  const visible = layout.widgets.filter((w) => defs.has(baseId(w.id)) && (registry.has(baseId(w.id)) || rendererOf(w.id, baseId(w.id))) && (editing || !gone.has(w.id)));
  const hasPeriod = visible.some((w) => registry.get(baseId(w.id))?.controls?.period);
  // The header counts what the Needs you card counts, and the changes the card of changes would show; until both answers are in, a calm general line.
  const sentence = !needs.data || !lines ? "Here is what needs you, and what is on its way." : homeSentence(needs.total, onTheirWay(lines));
  const useShared = (project: string, mode: "adopt" | "follow") => {
    setBusy(true);
    dashboardApi.use(project, mode, role).then((d) => { setLayout(d.layout); setCustomized(d.customized); setFollowing(d.following); setOffers(d.shared ?? []); announce(mode === "adopt" ? "A copy of the shared layout is now yours." : "You are following the shared layout."); })
      .catch(() => setError("That layout could not be used.")).finally(() => setBusy(false));
  };
  const stopFollowing = () => {
    setBusy(true);
    dashboardApi.unfollow(role).then((d) => { setLayout(d.layout); setCustomized(d.customized); setFollowing(d.following); setOffers(d.shared ?? []); announce("You stopped following. What you see is now your own."); })
      .catch(() => setError("It could not be changed.")).finally(() => setBusy(false));
  };
  const leads = leadProjects(me, inst.projects);
  const done = (
    <button type="button" className="btn btn-primary" onClick={() => { flushSave(); setEditing(false); setTarget("me"); if (target !== "me") load("me"); }}>Done</button>
  );

  return (
    <div className={"page home" + (editing ? " editing" : "")}>
      <PageHead eyebrow={me.user ? `Hello, ${me.user}` : undefined} title={terms().say("{Home}")} sentence={sentence}
        actions={<>
          {hasPeriod && <label className="hbar-sel">Period <select value={period} onChange={(e) => setPeriod(Number(e.target.value) as Period)}>{[7, 30, 90].map((d) => <option key={d} value={d}>{d} days</option>)}</select></label>}
          {editing ? done : <button type="button" className="btn" onClick={() => setEditing(true)} data-act="customize"><Icon name="edit" size="s" />Customize</button>}
        </>} />
      <ErrorBoundary name="The repositories without a pipeline"><HostedWithoutPipelines projects={inst.projects.length} admin={!!me.admin} /></ErrorBoundary>
      {error && <p role="alert" className="callout">{error}</p>}
      {!editing && <SharedBanner offers={offers} following={following} customized={customized} busy={busy} onUse={useShared} onStop={stopFollowing} onArrange={() => setEditing(true)} />}

      {editing && (
        <section className="hbar" aria-label="Customize Home">
          <p className="hbar-t">Drag a widget to move it, or focus it and use the arrow keys. Each widget has buttons to change its size or remove it.</p>
          <div className="hbar-a">
            {me.admin && (
              <label className="hbar-sel">Arranging
                <select value={target} onChange={(e) => { const t = e.target.value as Target; flushSave(); setLayout(null); setTarget(t); load(t); }}>
                  <option value="me">My Home</option>
                  {catalog.roles.map((r) => <option key={r.id} value={r.id}>The default of {r.title}</option>)}
                </select>
              </label>
            )}
            <button type="button" className="btn" onClick={() => setAdding(true)} disabled={notOnLayout(layout, catalog.widgets).length === 0 || layout.widgets.length >= catalog.max_widgets}><Icon name="plus" size="s" />Add widget</button>
            {target === "me" && leads.length > 0 && <button type="button" className="btn" onClick={async () => { await flushSave(); setSharing(true); }}>Share with a {terms().say("{project}").toLowerCase()}</button>}
            <button type="button" className="btn" onClick={reset} disabled={target === "me" && !customized}>{target === "me" ? "Reset to my role's default" : "Reset to the built-in default"}</button>
          </div>
        </section>
      )}

      {visible.length === 0 && <p className="wempty">{editing ? "Nothing is here. Add a widget." : "Nothing is on your Home. Choose Customize to add widgets."}</p>}
      <Grid items={visible} sizeOf={sizeOf}>
        {(item, span) => {
          const def = defs.get(baseId(item.id)) as WidgetDef;
          const size = sizeOf(item);
          const title = terms().say(def.title);
          const w = registry.get(baseId(item.id));
          return (
            // eslint-disable-next-line jsx-a11y/no-noninteractive-element-interactions -- while arranging, a widget is a draggable item moved with the arrow keys (the buttons in it do the same)
            <section key={item.id} data-widget={item.id} aria-labelledby={"w-" + item.id}
              style={{ gridColumn: `span ${span}` }}
              className={`w ${size}${dragging === item.id ? " drag" : ""}${over === item.id ? " over" : ""}${gone.has(item.id) ? " gone" : ""}`}
              {...(editing ? { tabIndex: 0, draggable: true } : {})}
              aria-describedby={editing ? "hint-" + item.id : undefined}
              onDragStart={(e) => { setDragging(item.id); e.dataTransfer.setData("text/plain", item.id); e.dataTransfer.effectAllowed = "move"; }}
              onDragEnd={() => { setDragging(null); setOver(null); }}
              onDragOver={(e) => { if (editing && dragging) { e.preventDefault(); setOver(item.id); } }}
              onDragLeave={() => setOver((o) => (o === item.id ? null : o))}
              onDrop={(e) => { e.preventDefault(); const from = e.dataTransfer.getData("text/plain") || dragging; setDragging(null); setOver(null); if (from && from !== item.id) move(from, layout.widgets.findIndex((w) => w.id === item.id)); }}
              onKeyDown={(e) => {
                if (!editing || e.target !== e.currentTarget) return;
                const step = ({ ArrowLeft: -1, ArrowUp: -1, ArrowRight: 1, ArrowDown: 1 } as Record<string, -1 | 1>)[e.key];
                if (step) { e.preventDefault(); move(item.id, step, true); }
              }}>
              {editing && (
                <div className="wtools">
                  <span id={"hint-" + item.id} className="sr-only">{title}, widget {place(item.id)}. Use the arrow keys to move it.</span>
                  <Icon name="grip" size="s" className="wgrip" />
                  <div role="group" aria-label={`Size of ${title}`} className="wsizes">
                    {def.sizes.map((s) => <button key={s} type="button" className="btn btn-sm" aria-pressed={size === s} aria-label={`${SIZE_WORD[s]}: ${title}`} title={SIZE_WORD[s]} onClick={() => save(resize(layout, item.id, s))}>{s.toUpperCase()}</button>)}
                  </div>
                  {(settingFields(def).length > 0 || (def.views?.length ?? 0) > 0 || (def.filters?.length ?? 0) > 0) && <button type="button" className="btn btn-sm" aria-label={`Edit ${title}`} onClick={() => setEditId(item.id)}><Icon name="edit" size="s" /></button>}
                  <button type="button" className="btn btn-sm" aria-label={`Move ${title} earlier`} onClick={() => move(item.id, -1, true)}>↑</button>
                  <button type="button" className="btn btn-sm" aria-label={`Move ${title} later`} onClick={() => move(item.id, 1, true)}>↓</button>
                  <button type="button" className="btn btn-sm" aria-label={`Remove ${title}`} onClick={() => { save(remove(layout, item.id)); announce(`${title} removed.`); }}><Icon name="x" size="s" /></button>
                </div>
              )}
              <ErrorBoundary name={`The ${title.toLowerCase()} widget`} resetKey={item.id}>
                {w ? (
                  <Shell def={w} id={item.id} size={size} settings={item.settings} ctx={ctxOf(item, def, w.controls?.viewing)}
                    scope={w.controls?.viewing && def.scopes.length > 0 ? { value: scopeOf(item, def), options: def.scopes, onChange: (s) => save(setScopeOf(layout, item.id, s)) } : undefined} />
                ) : rendererOf(item.id, baseId(item.id))!({ def, item: { ...item, size }, me, now, onScope: (s) => save(setScopeOf(layout, item.id, s)), onUnavailable: (g) => unavailable(item.id, g) })}
              </ErrorBoundary>
              {editing && gone.has(item.id) && <p className="wmuted wgone">Nothing to show for you now, so this is hidden when you are done.</p>}
            </section>
          );
        }}
      </Grid>

      <Toasts />
      {sharing && <ShareDialog projects={leads} offers={offers} onClose={() => setSharing(false)}
        onShare={async (p, n) => { await dashboardApi.share(p, n, layout); load("me"); }} onUnshare={async (p) => { await dashboardApi.unshare(p); load("me"); }} />}
      {editId && (() => {
        const it = layout.widgets.find((w) => w.id === editId);
        const d = it && defs.get(baseId(it.id));
        return it && d ? <SettingsDialog def={d} item={it} projects={inst.projects} onClose={() => setEditId(null)} onSave={(st) => { save(setSettings(layout, it.id, st)); setEditId(null); }} /> : null;
      })()}
      {adding && (
        <Dialog label="Add a widget" onClose={() => setAdding(false)} className="hcat">
          <div className="sh-h"><h2>Add a widget</h2><div className="r"><button type="button" className="iconbtn" onClick={() => setAdding(false)} aria-label="Close"><Icon name="x" /></button></div></div>
          <ul className="hcat-l">
            {notOnLayout(layout, catalog.widgets).map((d) => (
              <li key={d.id}>
                <div><b>{terms().say(d.title)}</b><div className="wmuted">{terms().say(d.description)}</div></div>
                <button type="button" className="btn btn-primary btn-sm" aria-label={`Add ${terms().say(d.title)}`} onClick={() => { const next = add(layout, d, catalog.max_widgets); save(next); announce(`${terms().say(d.title)} added.`); setAdding(false); if (settingFields(d).length > 0) setEditId(next.widgets[next.widgets.length - 1].id); }}>Add</button>
              </li>
            ))}
            {notOnLayout(layout, catalog.widgets).length === 0 && <li className="wmuted">Every widget is already on your Home.</li>}
          </ul>
          <div className="hset-a" style={{ padding: "0 16px 16px" }}><button type="button" className="btn" onClick={() => { setAdding(false); setMaking(true); }}>Make a widget…</button></div>
        </Dialog>
      )}
      {making && (
        <Suspense fallback={null}>
          <WidgetEditor projects={inst.projects} canOrg={!!me.admin} leads={leads} onClose={() => setMaking(false)}
            onSaved={() => { dashboardApi.catalog().then(setCatalog, () => undefined); }} />
        </Suspense>
      )}
    </div>
  );
}
