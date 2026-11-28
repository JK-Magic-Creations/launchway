import { followMove } from "../../movedRepo";
import { ErrorBoundary } from "../../components/ErrorBoundary";
import { useCallback, useEffect, useRef, useState, type ReactNode } from "react";
import { announce } from "../../kit/announce";
import { ago } from "../../format";
import { forgeApi, type HostedRepo } from "../../forgeApi";
import { ErrorBox, Link } from "../../components/ui";
import { codeHref, type RefInfo, browseApi } from "../../browseApi";
import { onLink } from "../../router";
import { RepoTabs, TAB_LABEL, PARENT_TAB, type RepoTabId, type TabCounts } from "../../components/RepoTabs";
import { projectsApi } from "../../projectsApi";
import { ActionPicture, type ActionIcon } from "./icons";
import { useMe, canOperate } from "../../auth";
import { StartDialog } from "../../components/StartRun";
import { Dialog } from "../../kit/Dialog";
import { useCrumbLabel } from "../../nav/crumbs";
import { repoListApi, rowFavorite } from "../../repoListApi";
import { recordVisit, rowStatus } from "../../repoListLogic";
import { CloneBox } from "../Repositories";
import { useLinked, useProject, useProjectRuns } from "./linked";
import "../../styles/code.css";
import "../../styles/repolist.css";
import { BtnSm, SpanFaintSmall, SpanMono } from "../../kit/bits";

/** useQuery is the address's query, re-read when the address changes. */
export function useQuery(): URLSearchParams {
  const [q, setQ] = useState(() => new URLSearchParams(location.search));
  useEffect(() => {
    const on = () => setQ(new URLSearchParams(location.search));
    window.addEventListener("popstate", on);
    return () => window.removeEventListener("popstate", on);
  }, []);
  return q;
}

/** useFetched loads something that depends on a key (the page's address): what shows is only ever the answer for the
 * current key, so a stale answer never appears under a new address. fn is null when there is nothing to ask. */
export function useFetched<T>(key: string, fn: (() => Promise<T>) | null): { data: T | null; error: unknown; set: (v: T) => void } {
  const [st, setSt] = useState<{ k: string; v?: T; e?: unknown } | null>(null);
  const run = useRef(fn);
  const has = fn !== null;
  useEffect(() => { run.current = fn; });
  useEffect(() => {
    const f = run.current;
    if (!f) return;
    let alive = true;
    f().then((v) => alive && setSt({ k: key, v })).catch((e) => alive && setSt({ k: key, e }));
    return () => { alive = false; };
  }, [key, has]);
  const mine = has && st?.k === key ? st : null;
  return { data: mine && !mine.e ? (mine.v ?? null) : null, error: mine?.e ?? null, set: (v: T) => setSt({ k: key, v }) };
}

/** useRepo loads the repository itself: its default branch and clone addresses. */
export function useRepo(path: string): { repo: HostedRepo | null; error: unknown } {
  const [repo, setRepo] = useState<HostedRepo | null>(null);
  const [error, setError] = useState<unknown>(null);
  useEffect(() => {
    const [o, ...n] = path.split("/");
    forgeApi.repository(o, n.join("/")).then((r) => { followMove(path, r.path); setRepo(r); }).catch(setError);
  }, [path]);
  return { repo, error };
}

/** The age of a time written as text, or its date when it is older than a month. */
export function when(at: string, now = Date.now()): string {
  const t = Date.parse(at);
  if (!t) return "";
  return now - t > 30 * 86400_000 ? new Date(t).toISOString().slice(0, 10) : ago(t, now);
}

export function useCopy(): (text: string, what: string) => void {
  return useCallback((text: string, what: string) => {
    const done = () => announce(`Copied ${what}`);
    if (navigator.clipboard?.writeText) navigator.clipboard.writeText(text).then(done, () => announce(`Could not copy ${what}: select it and copy by hand`, "assertive"));
    else announce(`Could not copy ${what}: select it and copy by hand`, "assertive");
  }, []);
}

export function CopyButton({ text, what, label, icon }: { text: string; what: string; label?: string; icon?: ActionIcon }) {
  const copy = useCopy();
  if (icon) return <button type="button" className="btn btn-sm btn-icon" onClick={() => copy(text, what)} aria-label={`Copy ${what}`} title={label ?? `Copy ${what}`}><ActionPicture name={icon} /></button>;
  return <BtnSm onClick={() => copy(text, what)} aria-label={`Copy ${what}`}>{label ?? "Copy"}</BtnSm>;
}

/** A commit's message as a link: normal weight, a subdued color, one line cut with an ellipsis; the whole message is
 * the tooltip and, for someone using the keyboard, shows in full while the link has focus. */
export function MsgLink({ href, text }: { href: string; text: string }) {
  return <a href={href} onClick={onLink} className="msg-link" title={text}>{text}</a>;
}

/** A button or link that is only a picture: its name is for assistive technology and for the hover tooltip. */
export function IconAction({ icon, label, href, download, onClick }: { icon: ActionIcon; label: string; href?: string; download?: string | boolean; onClick?: () => void }) {
  const inner = <ActionPicture name={icon} />;
  if (href !== undefined && download) return <a className="btn btn-sm btn-icon" href={href} download={download === true ? "" : download} aria-label={label} title={label}>{inner}</a>;
  if (href !== undefined) return <a href={href} onClick={onLink} className="btn btn-sm btn-icon" aria-label={label} title={label}>{inner}</a>;
  return <button type="button" className="btn btn-sm btn-icon" onClick={onClick} aria-label={label} title={label}>{inner}</button>;
}

export type RepoTab = RepoTabId;

/** The head every page of one repository has: its name and health, then one line (the Project it is filed in, its
 * default branch, its host), and what a person does with it at once: follow it, run its pipeline, clone it. */
export function RepoHeader({ path }: { path: string }) {
  const me = useMe();
  const linked = useLinked(path);
  const project = useProject(linked.project);
  const [starting, setStarting] = useState(false);
  const [cloning, setCloning] = useState(false);
  const [mayAssign, setMayAssign] = useState(false);
  const { repo } = useRepo(path);
  useCrumbLabel(path);
  useEffect(() => { recordVisit(linked.project || path); }, [linked.project, path]);
  const row = linked.row;
  // Only a person who may manage Projects is offered the move, and only for a repository no Project holds.
  const unfiled = linked.loaded && !!row && !row.project;
  useEffect(() => {
    if (!unfiled) return;
    let live = true;
    projectsApi.list().then((l) => { if (live) setMayAssign(!!l.may_manage); }).catch(() => undefined);
    return () => { live = false; };
  }, [unfiled]);
  const st = row ? rowStatus(row) : null;
  const star = async () => {
    if (!row) return;
    const on = !row.starred;
    linked.setStarred(on);
    try { await repoListApi.star(rowFavorite(row), on); } catch { linked.setStarred(!on); }
  };
  const name = path.split("/").slice(1).join("/");
  return (
    <header className="phead repo-head">
      <div className="t">
        <h1>{name} {st && <span className={`vchip ${st.state === "idle" ? "" : st.state}`}>{st.word}</span>}</h1>
        <p className="sentence repo-facts">
          {row?.project ? <Link href={`/units/${encodeURIComponent(row.project)}`} className="rl-tag home">{row.project_name || row.project}</Link>
            : linked.loaded ? <><span className="rl-tag">No Project</span>{mayAssign && <a href="/units/organize" onClick={onLink} className="rl-assign" aria-label={`Assign ${name} to a Project`}>Assign</a>}</> : null}
          <span><SpanMono>{repo?.default_branch ?? row?.default_branch ?? "main"}</SpanMono></span>
          <span>hosted on {row?.host ?? "Launchway"}</span>
          {repo && (repo.mirror || repo.archived) && <span>{[repo.mirror ? "a mirror" : "", repo.archived ? "archived" : ""].filter(Boolean).join(", ")}</span>}
        </p>
      </div>
      <div className="acts">
        {row && <button type="button" className="btn" aria-pressed={row.starred} onClick={star}>{row.starred ? "★ Starred" : "☆ Star"}</button>}
        {project && canOperate(me, project.name) && <button type="button" className="btn" onClick={() => setStarting(true)}>Run pipeline</button>}
        {repo && <button type="button" className="btn btn-primary" aria-haspopup="dialog" onClick={() => setCloning(true)}>Clone <span aria-hidden="true">▾</span></button>}
      </div>
      {starting && project && <StartDialog project={project} onClose={() => setStarting(false)} />}
      {cloning && repo && <Dialog label="Clone this repository" onClose={() => setCloning(false)}><CloneBox repo={repo} /><div className="dialog-actions"><button type="button" className="btn" onClick={() => setCloning(false)}>Close</button></div></Dialog>}
    </header>
  );
}

/** The frame every page of a repository has: its head, the tabs with their counts, and the page's own sentence. A page
 * whose title is only the name of its tab keeps that title for screen readers and does not show it twice. */
export function RepoFrame({ path, tab, title, sentence, actions, error, children }: {
  path: string; tab: RepoTab; title: ReactNode; sentence?: ReactNode; actions?: ReactNode; error?: unknown; children: ReactNode;
}) {
  const counts = useTabCounts(path);
  const same = typeof title === "string" && title === TAB_LABEL[PARENT_TAB[tab] ?? tab];
  return (
    <div className="page code-page">
      <RepoHeader path={path} />
      <RepoTabs path={path} on={tab} counts={counts} />
      {same && <h2 className="sr-only">{title}</h2>}
      {(!same || sentence || actions) && (
        <div className="repo-sub">
          {(!same || sentence) && <div>{!same && <h2 className="h-md">{title}</h2>}{sentence && <p className="sentence">{sentence}</p>}</div>}
          {actions && <div className="acts">{actions}</div>}
        </div>
      )}
      <ErrorBox error={error} />
      <ErrorBoundary name="This part of the repository page" resetKey={path + tab}>{children}</ErrorBoundary>
    </div>
  );
}

/** The numbers beside the tabs: open pull requests, and the findings of the newest scan. Nothing shows until it is known. */
function useTabCounts(path: string): TabCounts {
  const linked = useLinked(path);
  const runs = useProjectRuns(linked.project, 60000);
  const c = runs.data?.find((r) => r.findings)?.findings;
  return { pulls: linked.row?.open_pulls || undefined, security: c ? c.critical + c.high + c.medium + c.low || undefined : undefined };
}

/** A path as links: the repository, then each folder. */
export function Breadcrumb({ repo, refName, path }: { repo: string; refName: string; path: string }) {
  const parts = path ? path.split("/") : [];
  return (
    <nav aria-label="Path" className="crumbs-code">
      <ol>
        <li><Link href={codeHref(repo, refName)}>{repo.split("/").slice(1).join("/")}</Link></li>
        {parts.map((p, i) => {
          const to = parts.slice(0, i + 1).join("/");
          return <li key={to}>{i === parts.length - 1 ? <span aria-current="page">{p}</span> : <Link href={codeHref(repo, refName, to)}>{p}</Link>}</li>;
        })}
      </ol>
    </nav>
  );
}

/** RefSwitcher: the current branch, tag or commit, and a box to find another by typing. It is a combobox: the
 * arrows move through the matches, Enter picks, Escape closes. Its button never changes size with the name. */
export function RefSwitcher({ repo, current, onPick, label = "Switch branch or tag" }: { repo: string; current: string; onPick: (ref: string) => void; label?: string }) {
  const [open, setOpen] = useState(false);
  const [q, setQ] = useState("");
  const [kind, setKind] = useState<"branch" | "tag">("branch");
  const [items, setItems] = useState<RefInfo[] | null>(null);
  const [error, setError] = useState<unknown>(null);
  const [at, setAt] = useState(0);
  const input = useRef<HTMLInputElement>(null);
  const button = useRef<HTMLButtonElement>(null);
  useEffect(() => {
    if (!open) return;
    const t = setTimeout(() => {
      (kind === "branch" ? browseApi.branches(repo, q, 50) : browseApi.tags(repo, q, 50)).then((r) => { setItems(r.items); setAt(0); setError(null); }).catch(setError);
    }, q ? 120 : 0);
    return () => clearTimeout(t);
  }, [open, q, kind, repo]);
  useEffect(() => { if (open) input.current?.focus(); }, [open]);
  const close = () => { setOpen(false); setQ(""); button.current?.focus(); };
  const pick = (r: string) => { setOpen(false); setQ(""); onPick(r); };
  const exact = /^[0-9a-f]{7,40}$/.test(q.trim()) ? q.trim() : "";
  const list = [...(items ?? []).map((i) => i.name), ...(exact ? [exact] : [])];
  const key = (e: React.KeyboardEvent) => {
    if (e.key === "Escape") { e.preventDefault(); e.stopPropagation(); close(); }
    else if (e.key === "ArrowDown") { e.preventDefault(); setAt((a) => Math.min(a + 1, list.length - 1)); }
    else if (e.key === "ArrowUp") { e.preventDefault(); setAt((a) => Math.max(a - 1, 0)); }
    else if (e.key === "Enter" && list[at]) { e.preventDefault(); pick(list[at]); }
  };
  return (
    <div className="refsw">
      <button type="button" className="btn refsw-btn" ref={button} aria-haspopup="dialog" aria-expanded={open} aria-label={`${label}: ${current}`} onClick={() => setOpen(!open)}>
        <span className="refsw-name mono">{current.length === 40 ? current.slice(0, 10) : current}</span><span aria-hidden="true">▾</span>
      </button>
      {open && (
        <div className="refsw-pop" role="dialog" aria-label={label}>
          <div className="seg" role="group" aria-label="Kind">
            {(["branch", "tag"] as const).map((k) => <button key={k} type="button" className={"btn btn-sm" + (kind === k ? " btn-on" : "")} aria-pressed={kind === k} onClick={() => setKind(k)}>{k === "branch" ? "Branches" : "Tags"}</button>)}
          </div>
          <input ref={input} role="combobox" aria-expanded="true" aria-controls="refsw-list" aria-autocomplete="list" aria-activedescendant={list[at] ? `refsw-${at}` : undefined}
            aria-label="Find a branch, tag or commit" placeholder="Find a branch, tag or commit" value={q} onChange={(e) => setQ(e.target.value)} onKeyDown={key} />
          <ErrorBox error={error} />
          <ul id="refsw-list" role="listbox" aria-label="Matches">
            {list.map((n, i) => (
              <li key={n} id={`refsw-${i}`} role="option" aria-selected={i === at} className={i === at ? "on" : ""} onMouseDown={(e) => { e.preventDefault(); pick(n); }}>
                <SpanMono>{n.length === 40 ? n.slice(0, 10) : n}</SpanMono>{n === current && <SpanFaintSmall> current</SpanFaintSmall>}
                {i >= (items?.length ?? 0) && <SpanFaintSmall> commit</SpanFaintSmall>}
              </li>
            ))}
            {items && list.length === 0 && <li className="faint small" role="presentation">Nothing is called that. To open a commit, type at least 7 of its characters.</li>}
          </ul>
        </div>
      )}
    </div>
  );
}
