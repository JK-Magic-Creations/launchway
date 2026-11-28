import { Suspense, useCallback, useEffect, useId, useRef, useState } from "react";
import type { WidgetScope } from "../api/dashboard";
import { ago, duration } from "../format";
import { useLivePoll } from "../homeLive";
import { Status } from "../kit/Status";
import { navigate, onLink } from "../router";
import { terms } from "../terms";
import { scopeWords } from "./legacy";
import type { Action, AnyWidget, Context, Said, Size } from "./contract";
import { forget } from "./api";
import { Confirm, reasonOff, RowActions } from "./RowActions";
import { showToast } from "./toast";

/** How many rows a size shows before "Show N more", and the most one card ever unfolds (past that: View all). */
const CAP: Record<Size, number> = { s: 3, m: 5, l: 8 };
const MAX = 20;
const NONE: never[] = [];

interface State { key: string; ok: boolean; data?: unknown; error?: unknown; stale?: boolean }

/** Reads the widget's data: when it is placed or its context changes, on the live notices it names (and by `every` while the
 * channel is down), and on Try again. A failed read after one that worked keeps the old data and says so. */
function useWidget(def: AnyWidget, ctx: Context, settings: Record<string, unknown>) {
  const [st, set] = useState<State>({ key: "", ok: false });
  const seq = useRef(0);
  const now = useRef({ ctx, settings });
  useEffect(() => { now.current = { ctx, settings }; });
  const key = [def.id, ctx.level, ctx.viewing, ctx.period, ctx.repository, ctx.branch, JSON.stringify(settings)].join("|");
  const run = useCallback((background: boolean) => {
    const n = ++seq.current;
    def.load(now.current.ctx, { background, settings: now.current.settings }).then(
      (data) => { if (n === seq.current) set({ key, ok: true, data }); },
      (error) => { if (n === seq.current) set((p) => ({ ...p, key, error, stale: p.key === key && p.ok })); });
  }, [def, key]);
  const stop = useCallback(() => { seq.current++; }, []);
  useEffect(() => { run(false); return stop; }, [run, stop]);
  const reload = useCallback(() => run(true), [run]);
  useLivePoll(def.live ?? NONE, reload, def.every ?? 30000);
  // What was read for another context (the key changed a moment ago) is not shown: the card loads again.
  return { s: st.key === key ? st : { key, ok: false, error: undefined, stale: false } as State, reload, retry: () => { set({ key: "", ok: false }); run(false); } };
}

function Figure({ f }: { f: ReturnType<Extract<AnyWidget["show"], { kind: "number" }>["value"]> }) {
  return (
    <>
      <div className={"wbig" + (f.tone ? " " + f.tone : "")}>{f.n}{f.unit && <>{" "}<span className="wmuted">{f.unit}</span></>}</div>
      {f.detail && <div className="wmuted">{f.detail}</div>}
      {f.bar && <div className="wbar" role="progressbar" aria-label={f.bar.label} aria-valuemin={0} aria-valuemax={Math.max(f.bar.of, 1)} aria-valuenow={f.bar.value}><i style={{ width: `${(100 * f.bar.value) / Math.max(f.bar.of, 1)}%` }} /></div>}
      {!!f.chips?.length && <div className="wchips">{f.chips.map((c) => <span key={c.text} className={"vchip" + (c.tone ? " " + c.tone : "")}>{c.text}</span>)}</div>}
    </>
  );
}

/** What went wrong, as a sentence: a network failure says the server could not be reached; the server's own reason starts with a capital. */
function why(e: unknown): string {
  const m = e instanceof TypeError ? "The server could not be reached." : e instanceof Error ? e.message : "";
  return m ? m[0].toUpperCase() + m.slice(1) : "";
}

interface ScopeSwitch { value: WidgetScope; options: WidgetScope[]; onChange(s: WidgetScope): void }

/** The frame of every widget: header (title, count, View all), loading, empty, error with Try again, rows with one action and
 * a "more" menu, the cap with "Show N more", confirmation, and live reload. A widget declares data and rows; this draws them. */
export function Shell({ def, id, size, settings = {}, ctx, scope, onEmpty }: { def: AnyWidget; id: string; size: Size; settings?: Record<string, unknown>; ctx: Context; scope?: ScopeSwitch; onEmpty?(empty: boolean): void }) {
  // A widget with a title setting (a note, a pinned view) is titled by what the person wrote.
  const own = def.settings?.title && typeof settings.title === "string" ? settings.title.trim() : "";
  const title = own || terms().say(def.title);
  const uid = useId();
  const { s, reload, retry } = useWidget(def, ctx, settings);
  const [open, setOpen] = useState(false);
  const [aside, setAside] = useState(false);
  const [busy, setBusy] = useState(false);
  const [failed, setFailed] = useState<{ key: string; text: string } | null>(null);
  const [pending, setPending] = useState<Action | null>(null);
  const body = useRef<HTMLDivElement>(null);
  const head = useRef<HTMLHeadingElement>(null);
  const was = useRef<{ at: number; when: number } | null>(null);
  const show = def.show;
  const list = s.ok && show.kind === "list" ? show : null;
  const rows = list ? list.rows(s.data, ctx) : [];
  const set = list?.aside?.(s.data, ctx) ?? [];
  const n = !s.ok ? null : def.count ? def.count(s.data, ctx) : list ? rows.length : null;
  const gone = !!def.hideWhenEmpty && s.ok && !!list && rows.length === 0;
  useEffect(() => { onEmpty?.(gone); }, [gone, onEmpty]);
  const cap = open ? MAX : CAP[size];
  const shown = [...rows.slice(0, cap), ...(aside ? set : [])];
  const sig = shown.map((r) => r.key).join("|");

  // The row an action was made on is gone when the list is read again: focus goes to the button that took its place (the next
  // row's, or the last one's), or to the heading when no row is left, never to the page.
  useEffect(() => {
    const w = was.current;
    if (!w) return;
    was.current = null;
    const there = document.activeElement;
    if (Date.now() - w.when > 8000 || (there && there !== document.body && !body.current?.contains(there))) return;
    const rs = body.current?.querySelectorAll("li.wrow");
    const r = rs?.[Math.min(w.at, rs.length - 1)];
    (r?.querySelector<HTMLElement>(".wmore-menu > button") ?? r?.querySelector<HTMLElement>("button, a.btn") ?? head.current)?.focus();
  }, [sig]);

  const finish = (said: Said) => { forget(); showToast(typeof said === "string" ? { text: said } : said); reload(); };
  const act = (a: Action, rowKey = "") => {
    if (a.href) return navigate(a.href);
    // One call at a time: a second tap while one is running does nothing, and an action that is off stays off whoever calls it.
    if (busy || reasonOff(a, ctx)) return;
    setFailed(null);
    const i = [...(body.current?.querySelectorAll("li.wrow") ?? [])].findIndex((r) => r.contains(document.activeElement));
    // eslint-disable-next-line react-hooks/purity -- an event handler, not render
    if (i >= 0 && a.removes) was.current = { at: i, when: Date.now() };
    if (a.dialog || a.confirm) setPending(a);
    else if (a.run) {
      setBusy(true);
      a.run(ctx).then(finish, (e) => { const text = "That could not be done. " + why(e); setFailed({ key: rowKey, text }); showToast({ text }); }).finally(() => setBusy(false));
    }
  };

  const href = def.viewAll?.(ctx);
  const asNumber = s.ok && n !== null && settings.view === "number" ? def.controls?.asNumber : undefined;
  const Dialog = pending?.dialog;
  const skel = <div className="wskel" style={{ height: CAP[size] * 52 }} />;
  const row = (r: (typeof rows)[number]) => {
    const reason = r.primary && !r.primary.href ? reasonOff(r.primary, ctx) : "";
    const whyId = `${uid}-${r.key}`.replace(/[^a-zA-Z0-9_-]/g, "_");
    return (
    <li key={r.key} className="wrow">
      {r.status && <Status state={r.status} />}
      <div className="wtx">
        {r.href ? <a href={r.href} onClick={onLink}><b>{r.title}</b></a> : <b>{r.title}</b>}
        {(r.detail || r.time) && <span className="wmuted">{[r.detail, r.time && (r.time.word === "ago" ? ago(r.time.at, ctx.now) : duration(ctx.now - r.time.at))].filter(Boolean).join(" · ")}</span>}
        {r.note && <span className="wmuted">{r.note}</span>}
        {failed?.key === r.key && <span role="alert" className="wmuted wwhy">{failed.text}</span>}
        {reason && <span id={whyId} className="wmuted wwhy">{reason}</span>}
        {r.progress !== undefined && <div className="wbar" role="progressbar" aria-label={`${r.title} progress`} aria-valuemin={0} aria-valuemax={100} aria-valuenow={r.progress}><i style={{ width: r.progress + "%" }} /></div>}
      </div>
      {(r.primary || !!r.more?.length) && <div className="waside"><RowActions row={r} ctx={ctx} act={(a) => act(a, r.key)} busy={busy} why={whyId} /></div>}
    </li>
    );
  };

  return (
    <>
      <div className="wh">
        <h2 id={"w-" + id} tabIndex={-1} ref={head}>{title}{n !== null && <>{" "}<span className="wn">{n}</span></>}</h2>
        {scope && (
          <select className="wscope" aria-label={`What ${title} shows`} value={scope.value} onChange={(e) => scope.onChange(e.target.value as WidgetScope)}>
            {scope.options.map((o) => <option key={o} value={o}>{scopeWords()[o]}</option>)}
          </select>
        )}
        {href && <a className="wmore" href={href} onClick={onLink} aria-label={`View all: ${title}`}>View all</a>}
      </div>
      <div className="wb" ref={body} aria-busy={!s.ok && !s.error}>
        {!s.ok ? (s.error ? (
          <div className="callout" role="alert">
            <p>This could not be loaded.</p>
            <p className="wmuted">{why(s.error)}</p>
            <button type="button" className="btn btn-sm" onClick={retry}>Try again</button>
          </div>
        ) : skel) : (
          <>
            {s.stale && <p className="wmuted" role="status">Not up to date: the last try to read this again failed.</p>}
            {show.kind === "body" ? <Suspense fallback={skel}><show.body data={s.data} ctx={ctx} size={size} settings={settings} reload={reload} /></Suspense>
              : show.kind === "number" ? <Figure f={show.value(s.data, ctx)} />
              : asNumber ? <><div className="wbig">{n}</div><div className="wmuted">{asNumber(n!)}</div></>
              : (
                <>
                  {rows.length === 0 && <p className="wempty">{terms().say(def.empty)}</p>}
                  {shown.length > 0 && <ul className="wlist wd">{shown.map(row)}</ul>}
                  {rows.length > CAP[size] && <button type="button" className="btn btn-sm wtoggle" aria-expanded={open} onClick={() => setOpen(!open)}>{open ? "Show fewer" : `Show ${Math.min(rows.length, MAX) - CAP[size]} more`}</button>}
                  {set.length > 0 && <button type="button" className="btn btn-sm wtoggle" aria-pressed={aside} onClick={() => setAside(!aside)}>{aside ? "Hide" : "Show"} set aside ({set.length})</button>}
                </>
              )}
          </>
        )}
      </div>
      {pending?.confirm && !Dialog && (
        <Confirm title={pending.confirm.title} label={pending.confirm.go} danger={pending.confirm.danger} onClose={() => setPending(null)} go={async () => finish(await pending.run!(ctx))}>
          <p>{pending.confirm.body}</p>
        </Confirm>
      )}
      {Dialog && <Suspense fallback={null}><Dialog ctx={ctx} arg={pending.arg} close={() => setPending(null)} done={finish} /></Suspense>}
    </>
  );
}
