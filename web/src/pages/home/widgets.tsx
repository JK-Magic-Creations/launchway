import { lazy, Suspense, useCallback, useEffect, useMemo, useRef, useState, type ReactNode } from "react";
import type { Me, RunSummary } from "../../api";
import { isCustom, type DashboardItem, type WidgetDef, type WidgetScope } from "../../api/dashboard";
import { ago, count, duration, needLook } from "../../format";
import { checklist, nextStep } from "../../guided/derive";
import { useInstallation } from "../../guided/facts";
import { usePullInbox } from "../../guided/pullNeeds";
import { useLaunchLines } from "../../guided/useLaunchLines";
import { insightsApi, type InsightDelivery } from "../../insightsApi";
import { statusLabel } from "../../components/ui";
import { DoraPanel } from "../../components/DoraPanel";
import { useLivePoll } from "../../homeLive";
import { LaunchLine, toStations } from "../../kit/LaunchLine";
import { Status, stateOf, type State } from "../../kit/Status";
import { Markdown } from "../../markdown";
import { onLink } from "../../router";
import { terms } from "../../terms";
import { organizeApi, type AttentionItem } from "../../organizeApi";
import { announce } from "../../kit/announce";
import { ActionMenu } from "../../kit/ActionMenu";
import { Icon } from "../../kit/Icon";
import { Card } from "./Card";
import type { Needs as NeedsState } from "./needs";
import { Clearances } from "./WaitingCards";
import { CancelFlight, RerunFailed } from "./CardActions";
import { Launches } from "./Launches";
import { CustomWidgetCard } from "./Custom";
import { byScope, customization, forgetHome, inTeam, narrow, useHomeAnswer } from "./data";

const HomeWork = lazy(() => import("../../work/HomeWork"));

/** What a widget is given to draw. */
export interface WidgetProps {
  def: WidgetDef;
  item: DashboardItem;
  me: Me;
  now: number;
  onScope: (s: WidgetScope) => void;
  /** The widget has nothing to show for this person at all (no deliveries yet, setup done): the page leaves it out until it is being arranged. */
  onUnavailable: (gone: boolean) => void;
  /** What the Needs you card lists, read once by the page (the header sentence counts the same). */
  needs: NeedsState;
}

const scopeOf = (item: DashboardItem, def: WidgetDef): WidgetScope => item.scope ?? (def.scopes ?? [])[0] ?? "all";
const Empty = ({ children }: { children: ReactNode }) => <p className="wempty">{children}</p>;
const Loading = () => <div className="wskel" aria-busy="true" />;
const KIND_WORD: Record<AttentionItem["kind"], () => string> = {
  failed: () => "Failed", decision: () => terms().say("{Clearance}"), deployment: () => "Needs a look", stuck: () => "Stuck",
};

/** The body of a list widget the person chose to see as a number. */
const AsNumber = ({ n, what }: { n: number; what: string }) => <><div className="wbig">{n}</div><div className="wmuted">{what}</div></>;

function Row({ state, children, aside }: { state?: State; children: ReactNode; aside?: ReactNode }) {
  return <li className="wrow">{state && <Status state={state} />}<div className="wtx">{children}</div>{aside && <div className="waside">{aside}</div>}</li>;
}

// ---- Needs you ----

/** The title of an entry as the person reads it: the server prefixes a Clearance with "Waiting for a decision: ", but the row's own
 * line already says it is a Clearance, so the title is the thing itself. */
export const needTitle = (n: Pick<AttentionItem, "title" | "kind">): string => (n.kind === "decision" ? n.title.replace(/^Waiting for a decision: /, "") : n.title);

export function Needs({ def, item, now, onScope, needs }: WidgetProps) {
  const scope = scopeOf(item, def);
  const { data, error, reload, extra, list, setAside, total, view } = needs;
  const [showSet, setShowSet] = useState(false);
  // The row an action was made on is gone when the list is read again: focus goes to the menu button that took its place (the next row's, or the
  // last one's), or to the card's heading when no row is left, never to the page.
  const after = useRef<{ card: HTMLElement; at: number } | null>(null);
  const shown = [...extra, ...list, ...(showSet ? setAside : [])].map((n) => n.key).join("|");
  useEffect(() => {
    const was = after.current;
    if (!was) return;
    after.current = null;
    if (!was.card.isConnected) return;
    const menus = was.card.querySelectorAll<HTMLElement>(".wmore-menu > button");
    (menus[Math.min(was.at, menus.length - 1)] ?? was.card.querySelector<HTMLElement>("h2"))?.focus();
  }, [shown]);
  if (error && !data) return <Card def={def} scope={scope} onScope={onScope}><Empty>This could not be loaded. It tries again in a moment.</Empty></Card>;
  // Set aside and snooze are personal: nothing changes for anyone else, and a newer failure brings the entry back by itself.
  const act = async (fn: () => Promise<unknown>, said: string) => {
    const card = (document.activeElement as HTMLElement | null)?.closest<HTMLElement>("section");
    if (card) after.current = { card, at: [...card.querySelectorAll(".wmore-menu > button")].indexOf(document.activeElement as Element) };
    await fn(); forgetHome(); announce(said); reload();
  };
  const row = (n: AttentionItem, aside?: boolean) => (
    <Row key={n.key} state={n.tone === "bad" ? "bad" : "wait"} aside={<>
      <a className="btn btn-sm btn-primary" href={n.href} onClick={onLink}>{n.kind === "decision" ? "Review" : "See why"}</a>
      <ActionMenu className="wmore-menu" label={<Icon name="more" size="s" />} caret={false} ariaLabel={`More for ${needTitle(n)}`} entries={aside
        ? [{ id: "back", label: "Bring back", onChoose: () => void act(() => organizeApi.restore(n.key), "Brought back.") }]
        : [{ id: "snooze", label: "Snooze a day", onChoose: () => void act(() => organizeApi.dismiss(n.key, 24), "Snoozed for a day.") },
          { id: "aside", label: "Set aside", onChoose: () => void act(() => organizeApi.dismiss(n.key, 0), "Set aside.") }]} />
    </>}>
      <a href={n.href} onClick={onLink}><b>{needTitle(n)}</b></a>
      <span className="wmuted">{KIND_WORD[n.kind]()} · {n.why} · {ago(n.since, now)}</span>
    </Row>
  );
  return (
    <Card def={def} count={data ? total : null} scope={scope} onScope={onScope} href="/activity?attention=needs">
      {!data ? <Loading /> : view === "number" ? <AsNumber n={total} what={total === 1 ? "thing needs you" : "things need you"} /> : total === 0 && setAside.length === 0 ? <Empty>Nothing needs you.</Empty> : (
        <>
          {total === 0 && <Empty>Nothing needs you.</Empty>}
          <ul className="wlist wneeds">
            {extra.slice(0, 3).map((n) => <Row key={n.key} state={n.tone === "bad" ? "bad" : "warn"} aside={<a className="btn btn-sm btn-primary" href={n.href} onClick={onLink}>{n.button}</a>}><b>{n.title}</b><span className="wmuted">{n.detail}</span></Row>)}
            {list.slice(0, 5).map((n) => row(n))}
            {showSet && setAside.map((n) => row(n, true))}
          </ul>
          {setAside.length > 0 && <button type="button" className="btn btn-sm wtoggle" aria-pressed={showSet} onClick={() => setShowSet(!showSet)}>{showSet ? "Hide" : "Show"} set aside ({setAside.length})</button>}
        </>
      )}
    </Card>
  );
}

// ---- in the air ----

function progress(r: RunSummary | undefined): number {
  if (!r || r.steps.length === 0) return 0;
  return Math.round((100 * r.steps.filter((s) => s.status === "succeeded" || s.status === "skipped").length) / r.steps.length);
}

export function Running({ def, item, me, now, onScope }: WidgetProps) {
  const scope = scopeOf(item, def);
  const { data } = useHomeAnswer(scope);
  const inst = useInstallation();
  const byId = useMemo(() => new Map(inst.runs.map((r) => [r.id, r])), [inst.runs]);
  const cz = customization(item);
  const list = data ? narrow(cz, byScope(scope, me, data.running, (r) => r.project), (r) => r.project, (r) => r.branch) : [];
  return (
    <Card def={def} count={data ? list.length : null} scope={scope} onScope={onScope} href="/activity?attention=running">
      {!data ? <Loading /> : cz.view === "number" ? <AsNumber n={list.length} what={terms().say("{runs} in the air")} /> : list.length === 0 ? <Empty>Nothing is in the air.</Empty> : (
        <ul className="wlist">
          {list.slice(0, 8).map((r) => {
            const pct = progress(byId.get(r.id));
            const queued = r.status === "queued";
            return (
              <Row key={r.id} state={r.waiting ? "wait" : queued ? "hold" : "run"} aside={<CancelFlight id={r.id} project={r.project} number={r.number} me={me} />}>
                <a href={`/runs/${r.id}`} onClick={onLink}><b>{r.project} #{r.number}</b></a>
                <span className="wmuted">{r.waiting ? terms().say("waiting for a {clearance}") : queued ? terms().say("waiting for a {runner}") : r.step ? `step ${r.step}` : "starting"} · {duration(now - (r.started_at || r.created_at))}</span>
                {!queued && <div className="wbar" role="progressbar" aria-label={`${r.project} #${r.number} progress`} aria-valuemin={0} aria-valuemax={100} aria-valuenow={pct}><i style={{ width: pct + "%" }} /></div>}
              </Row>
            );
          })}
        </ul>
      )}
    </Card>
  );
}

// ---- failed ----

export function Failed({ def, item, me, now, onScope }: WidgetProps) {
  const scope = scopeOf(item, def);
  const { data } = useHomeAnswer(scope);
  const cz = customization(item);
  const list = data ? narrow(cz, byScope(scope, me, data.needs.filter((n) => n.kind === "failed"), (n) => n.project), (n) => n.project, (n) => n.branch) : [];
  return (
    <Card def={def} count={data ? list.length : null} scope={scope} onScope={onScope} href="/activity?attention=needs">
      {!data ? <Loading /> : cz.view === "number" ? <AsNumber n={list.length} what={terms().say("failed {runs}")} /> : list.length === 0 ? <Empty>Nothing has failed.</Empty> : (
        <ul className="wlist">{list.slice(0, 6).map((n) => (
          <Row key={n.key} state="bad" aside={n.run_id ? <RerunFailed id={n.run_id} project={n.project} number={n.run_number ?? 0} me={me} /> : undefined}><a href={n.href} onClick={onLink}><b>{n.project}{n.run_number ? ` #${n.run_number}` : ""}</b></a><span className="wmuted">{n.branch ?? ""} · {ago(n.since, now)}</span></Row>
        ))}</ul>
      )}
    </Card>
  );
}

// ---- changes on their way ----

/** The three most relevant changes: waiting on the person, then failed, then the furthest along. */
export function mostRelevant<T extends { tone: string; run: string; stations: { state: string }[] }>(lines: T[], waitingRuns: Set<string>, n = 3): T[] {
  const far = (l: T) => l.stations.filter((s) => s.state === "done").length;
  const rank = (l: T) => (waitingRuns.has(l.run) ? 0 : l.tone === "bad" ? 1 : 2);
  return [...lines].sort((a, b) => rank(a) - rank(b) || far(b) - far(a)).slice(0, n);
}

export function Changes({ def, item, me, now, onScope }: WidgetProps) {
  const scope = scopeOf(item, def);
  const inst = useInstallation();
  const all = useLaunchLines(30);
  const scoped = all ? (scope === "mine" ? all.filter((l) => l.actor === me.user || inst.approvals.some((a) => a.run_id === l.run)) : byScope(scope, me, all, (l) => l.project)) : null;
  const waiting = new Set(inst.approvals.map((a) => a.run_id));
  const top = scoped ? mostRelevant(scoped, waiting) : [];
  return (
    <Card def={def} count={scoped ? `${top.length} of ${scoped.length}` : null} scope={scope} onScope={onScope} href="/activity" hint="Always the three most relevant: waiting on you, then failed, then furthest along.">
      {!scoped ? <Loading /> : top.length === 0 ? <Empty>Nothing is on its way.</Empty> : (
        <ul className="wlist wchanges">{top.map((l) => (
          <li key={l.run} className="wrow wchange">
            <div className="wtx"><a href={`/runs/${l.run}`} onClick={onLink}><b>{l.message || terms().say(`{Run} #${l.number}`)}</b></a><span className="wmuted">{l.project} · #{l.number}{l.actor ? ` · ${l.actor}` : ""} · {ago(l.created_at, now)}</span></div>
            <LaunchLine stations={toStations(l.stations)} compact />
            <span className="wmuted wnow">{l.now}</span>
          </li>
        ))}</ul>
      )}
    </Card>
  );
}

// ---- delivery metrics ----

const RANGES = [7, 30, 90] as const;

export function Metrics({ def, item, onScope }: WidgetProps) {
  const [days, setDays] = useState<number>(30);
  const [d, setD] = useState<{ cur: InsightDelivery | null; prev: InsightDelivery | null } | undefined>(undefined);
  const project = typeof item.settings?.filter_project === "string" ? (item.settings.filter_project as string) : "";
  const reload = useCallback(() => {
    const ask = project ? { flight: project } : {};
    Promise.all([insightsApi.get({ ...ask, days }, true), insightsApi.get({ ...ask, days, before: days }, true)])
      .then(([a, b]) => setD({ cur: a.insights.delivery ?? null, prev: b.insights.delivery ?? null }))
      .catch(() => setD({ cur: null, prev: null }));
  }, [days, project]);
  useEffect(() => { reload(); }, [reload]);
  useLivePoll(["launch"], reload, 60000); // a Launch changes the numbers; without the live channel, once a minute
  return (
    <Card def={def} count={null} onScope={onScope} href="/activity/insights">
      <div className="wdays" role="group" aria-label="Period">
        {RANGES.map((r) => <button key={r} type="button" className="btn btn-sm" aria-pressed={days === r} onClick={() => setDays(r)}>{r} days</button>)}
      </div>
      {d === undefined ? <Loading /> : <DoraPanel d={d.cur} prev={d.prev} days={days} />}
    </Card>
  );
}

// ---- my projects ----

export function Projects({ def, item, me, now, onScope }: WidgetProps) {
  const scope = scopeOf(item, def);
  const { data } = useHomeAnswer(scope);
  const rows = data ? data.categories.flatMap((c) => c.projects.map((p) => ({ ...p, folder: c.kind === "unit" ? c.label : "" }))) : [];
  const list = byScope(scope, me, rows, (p) => p.name).sort((a, b) => b.needs - a.needs || Number(b.last === "failed") - Number(a.last === "failed") || a.name.localeCompare(b.name));
  return (
    <Card def={def} count={data ? list.length : null} scope={scope} onScope={onScope} href="/units">
      {!data ? <Loading /> : list.length === 0 ? <Empty>{terms().say("No {project} to show here.")}</Empty> : (
        <ul className="wlist">{list.slice(0, 10).map((p) => {
          const state: State = p.needs > 0 || p.last === "failed" ? "bad" : p.running > 0 ? "run" : p.last === "succeeded" ? "ok" : "idle";
          return (
            <Row key={p.name} state={state} aside={p.last_at ? <span className="wmuted">{ago(p.last_at, now)}</span> : undefined}>
              <a href={`/projects/${encodeURIComponent(p.name)}/pipeline`} onClick={onLink}><b>{p.name}</b></a>
              <span className="wmuted">{p.folder ? p.folder + " · " : ""}{p.needs > 0 ? needLook(p.needs) : p.last === "failed" ? "latest failed" : p.running > 0 ? `${p.running} running` : p.last === "succeeded" ? "healthy" : "no result yet"}</span>
            </Row>
          );
        })}</ul>
      )}
    </Card>
  );
}

// ---- security findings ----

export function Security({ def, item, me, onScope }: WidgetProps) {
  const scope = scopeOf(item, def);
  const inst = useInstallation();
  const runs = inst.projects.map((p) => p.last_run).filter((r): r is RunSummary => !!r);
  const list = scope === "mine" ? runs.filter((r) => r.actor === me.user) : scope === "team" ? runs.filter((r) => inTeam(me, r.project)) : runs;
  const sum = (k: "critical" | "high" | "medium" | "low") => list.reduce((n, r) => n + (r.findings?.[k] ?? 0), 0);
  const worst = sum("critical") + sum("high");
  const total = list.reduce((n, r) => n + (r.findings?.total ?? 0), 0);
  return (
    <Card def={def} count={inst.loaded ? total : null} scope={scope} onScope={onScope}>
      <div className={"wbig" + (worst > 0 ? " bad" : "")}>{worst}</div>
      <div className="wmuted">critical or high, in the latest {terms().say("{runs}")}</div>
      <div className="wchips">
        {sum("critical") > 0 && <span className="vchip bad">Critical {sum("critical")}</span>}
        {sum("high") > 0 && <span className="vchip bad">High {sum("high")}</span>}
        {sum("medium") > 0 && <span className="vchip warn">Medium {sum("medium")}</span>}
        {total === 0 && <span className="vchip ok">No findings</span>}
      </div>
    </Card>
  );
}

// ---- waiting and runners ----

export function Queue({ def, me, onScope, onUnavailable }: WidgetProps) {
  const inst = useInstallation();
  useEffect(() => { onUnavailable(!me.runners); }, [me.runners, onUnavailable]);
  const waiting = inst.runs.filter((r) => r.status === "queued").length;
  const online = inst.runners.filter((r) => r.online).length;
  return (
    <Card def={def} count={null} onScope={onScope} href="/settings/runners">
      <div className="wbig">{waiting} <span className="wmuted">waiting</span></div>
      <div className="wmuted">{online} of {count(inst.runners.length, terms().say("{runner}"), terms().say("{runners}"))} answering</div>
      <div className="wbar" role="progressbar" aria-label={`${terms().say("{Runners}")} answering`} aria-valuemin={0} aria-valuemax={Math.max(inst.runners.length, 1)} aria-valuenow={online}><i style={{ width: `${(100 * online) / Math.max(inst.runners.length, 1)}%` }} /></div>
    </Card>
  );
}

// ---- pull requests ----

export function PullRequests({ def, onScope }: WidgetProps) {
  const items = usePullInbox();
  return (
    <Card def={def} count={items.length} onScope={onScope} href="/inbox">
      {items.length === 0 ? <Empty>No pull request waits on you.</Empty> : (
        <ul className="wlist">{items.slice(0, 6).map((p) => (
          <Row key={p.repository + p.number} aside={<span className="vchip warn">{p.kind.replace(/_/g, " ")}</span>}>
            <a href={`/repositories/${p.repository}/pulls/${p.number}`} onClick={onLink}><b>#{p.number} {p.title}</b></a><span className="wmuted">{p.repository} · {p.why}</span>
          </Row>
        ))}</ul>
      )}
    </Card>
  );
}

// ---- recent activity ----

export function Activity({ def, item, me, now, onScope }: WidgetProps) {
  const scope = scopeOf(item, def);
  const { data } = useHomeAnswer(scope);
  const cz = customization(item);
  const list = data ? narrow(cz, byScope(scope, me, data.recent, (r) => r.project), (r) => r.project, (r) => r.branch) : [];
  return (
    <Card def={def} count={null} scope={scope} onScope={onScope} href="/activity">
      {!data ? <Loading /> : cz.view === "number" ? <AsNumber n={list.length} what={terms().say("{runs} finished lately")} /> : list.length === 0 ? <Empty>Nothing has finished lately.</Empty> : (
        <ul className="wlist">{list.slice(0, 8).map((r) => (
          <Row key={r.id} state={stateOf(r.status as RunSummary["status"])} aside={<span className="wmuted">{ago(r.finished_at, now)}</span>}>
            <a href={`/runs/${r.id}`} onClick={onLink}><b>{r.project} #{r.number}</b></a><span className="wmuted">{statusLabel(r.status).toLowerCase()}{r.branch ? ` on ${r.branch}` : ""}</span>
          </Row>
        ))}</ul>
      )}
    </Card>
  );
}

// ---- finish setting up ----

export function Setup({ def, me, onScope, onUnavailable }: WidgetProps) {
  const inst = useInstallation();
  const items = me.admin ? checklist(me, { projects: inst.projects, runners: inst.runners, runs: inst.runs, environments: inst.environments }) : [];
  const next = nextStep(items);
  const gone = !inst.loaded || items.length === 0 || next.item === null;
  useEffect(() => { onUnavailable(inst.loaded && gone); }, [gone, inst.loaded, onUnavailable]);
  return (
    <Card def={def} count={null} onScope={onScope}>
      {!next.item ? <Empty>You are all set up.</Empty> : (
        <>
          <div className="wmuted">{next.done} of {next.total} done</div>
          <div className="wbar" role="progressbar" aria-label="Setup progress" aria-valuemin={0} aria-valuemax={next.total} aria-valuenow={next.done}><i className="ok" style={{ width: `${(100 * next.done) / Math.max(next.total, 1)}%` }} /></div>
          <p className="wnext"><b>Next: {next.item.title}</b><br /><span className="wmuted">{next.item.why}</span></p>
          <a className="btn btn-sm btn-primary" href={next.item.href} onClick={onLink}>{next.item.button}</a>
        </>
      )}
    </Card>
  );
}

// ---- notes, saved views and one project: what the person kept on the old Home ----

const text = (item: DashboardItem, key: string) => (typeof item.settings?.[key] === "string" ? (item.settings[key] as string) : "");

export function Note({ def, item, onScope }: WidgetProps) {
  const body = text(item, "text");
  return <Card def={def} id={item.id} title={text(item, "title") || undefined} onScope={onScope}>{body ? <Markdown text={body} /> : <Empty>This note is empty. Choose Customize, then Edit.</Empty>}</Card>;
}

export function Pinned({ def, item, onScope }: WidgetProps) {
  const raw = text(item, "href");
  const href = raw.startsWith("/") && !raw.startsWith("//") ? raw : "";
  const [path, query] = href.split("?");
  const words = [...new URLSearchParams(query ?? "").entries()].filter(([k]) => k !== "node").map(([k, v]) => `${k.replace(/_/g, " ")} ${v}`);
  return (
    <Card def={def} id={item.id} title={text(item, "title") || undefined} onScope={onScope}>
      {href ? <><p><a className="btn btn-sm btn-primary" href={href} onClick={onLink}>Open this view</a></p><p className="wmuted">{path}{words.length > 0 ? ` with ${words.join(", ")}` : ""}</p></> : <Empty>This saved view has no address on this server. Choose Customize, then Edit.</Empty>}
    </Card>
  );
}

export function OneProject({ def, item, now, onScope }: WidgetProps) {
  const name = text(item, "project");
  const { data } = useHomeAnswer("all");
  const p = data?.categories.flatMap((c) => c.projects).find((x) => x.name === name);
  const state: State = !p ? "idle" : p.needs > 0 || p.last === "failed" ? "bad" : p.last === "succeeded" ? "ok" : p.running > 0 ? "run" : "idle";
  return (
    <Card def={def} id={item.id} title={name || undefined} onScope={onScope} href={name ? `/projects/${encodeURIComponent(name)}/pipeline` : undefined}>
      {!data ? <Loading /> : !p ? <Empty>{name ? `${name} is not in this view, or you cannot see it.` : terms().say("No {project} chosen. Choose Customize, then Edit.")}</Empty> : (
        <ul className="wlist"><Row state={state}><b>{p.needs > 0 ? needLook(p.needs) : p.last === "failed" ? "latest failed" : p.last === "succeeded" ? "healthy" : "no result yet"}</b>
          <span className="wmuted">{p.last_at ? `latest ${ago(p.last_at, now)} · ` : ""}{p.running > 0 ? `${p.running} running` : "nothing running"}</span></Row></ul>
      )}
    </Card>
  );
}

// ---- my work items ----

export function WorkItems({ def, onScope }: WidgetProps) {
  return <Card def={def} onScope={onScope} href="/work"><Suspense fallback={<Loading />}><HomeWork bare /></Suspense></Card>;
}

/** The body of each widget of the shipped catalog, by its id. A widget the page does not know is not drawn. */
export const RENDERERS: Record<string, (p: WidgetProps) => ReactNode> = {
  // A custom widget's id is its own (x-...), and the page draws every one of them the same way, from its definition.
  custom: (p) => <CustomWidgetCard {...p} />,
  needs: (p) => <Needs {...p} />, clearances: (p) => <Clearances {...p} />, running: (p) => <Running {...p} />, failed: (p) => <Failed {...p} />,
  changes: (p) => <Changes {...p} />, launches: (p) => <Launches {...p} />, metrics: (p) => <Metrics {...p} />, projects: (p) => <Projects {...p} />, security: (p) => <Security {...p} />,
  queue: (p) => <Queue {...p} />, work: (p) => <WorkItems {...p} />, note: (p) => <Note {...p} />, pinned: (p) => <Pinned {...p} />, project: (p) => <OneProject {...p} />, prs: (p) => <PullRequests {...p} />, activity: (p) => <Activity {...p} />, setup: (p) => <Setup {...p} />,
};

/** What draws a layout item: a shipped widget's own body, or the generic one for a custom widget. */
export function rendererOf(id: string, base: string): ((p: WidgetProps) => ReactNode) | undefined {
  return isCustom(id) ? RENDERERS.custom : RENDERERS[base];
}
