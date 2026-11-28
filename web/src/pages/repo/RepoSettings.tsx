import { lazy, Suspense, useEffect, useState } from "react";
import { forgeApi, type HostedRepo } from "../../forgeApi";
import { squadronsApi, type MovePreview, type SquadronSummary } from "../../squadronsApi";
import { ErrorBox, Link, Mono } from "../../components/ui";
import { ProjectTriggers } from "../../components/ProjectTriggers";
import { VariablesPanel } from "../../components/Variables";
import { useInstallation } from "../../guided/facts";
import { EmptyState, Sheet } from "../../kit/layout";
import { terms } from "../../terms";
import { oneOf, useSearch, useUrlState, useViewTitle } from "../../urlState";
import { HooksPanel } from "../HooksPanel";
import { MergeRulesPanel } from "../MergeRules";
import { ProtectedTags } from "../ProtectedTags";
import { RepoGeneral } from "../RepoGeneral";
import { RepoReach } from "../RepoReach";
import { CloneBox, DeployKeys, Protected } from "../Repositories";
import { MirrorsTab } from "../MirrorsTab";
import { RepoFrame } from "./common";
import { useLinked } from "./linked";

const ImportedHistory = lazy(() => import("../ImportedHistory"));

/** The sections of a repository's settings, in the order of the design. Each is wired to what the server has; a
 * section that needs a Repository (a pipeline reading from this one) says so when there is none. */
export const SECTIONS = [
  ["general", "General"], ["branches", "Branch rules"], ["pulls", "Pull requests and merging"], ["owners", "Code owners and reviewers"],
  ["pipelines", "Pipelines and triggers"], ["environments", "Environments allowed"], ["variables", "Secrets and variables"], ["hooks", "Webhooks"],
  ["keys", "Deploy keys and access tokens"], ["scanning", "Security scanning"], ["mirroring", "Mirroring"], ["history", "Imported history"], ["project", "Project and CMDB"], ["danger", "Danger zone"],
] as const;
type Section = (typeof SECTIONS)[number][0];

/** The tabs the settings page had before it had sections, and the section of each. */
const OLD_TABS: Record<string, Section> = { keys: "keys", reach: "keys", hooks: "hooks", branches: "branches", merge: "pulls" };

/** The settings of one repository, with a list of sections beside the one being edited. */
export function RepoSettings({ path, section: forced }: { path: string; section?: Section }) {
  const [chosen, setChosen] = useUrlState<Section>("section", "general", oneOf(...SECTIONS.map((s) => s[0])));
  // Older links named a tab (?tab=hooks); they open the section that took its place.
  const query = new URLSearchParams(useSearch());
  const old = OLD_TABS[query.get("tab") ?? ""];
  const section = forced ?? (query.get("section") ? chosen : (old ?? chosen));
  useViewTitle(section === "general" ? "" : (SECTIONS.find((s) => s[0] === section)?.[1] ?? ""));
  const [repo, setRepo] = useState<HostedRepo | null>(null);
  const [admin, setAdmin] = useState(false);
  const [error, setError] = useState<unknown>(null);
  const [owner, ...rest] = path.split("/");
  const name = rest.join("/");
  useEffect(() => {
    forgeApi.repository(owner, name).then(setRepo).catch(setError);
    forgeApi.deployKeys(owner, name).then(() => setAdmin(true), () => setAdmin(false));
  }, [owner, name]);
  const visible = SECTIONS.filter(([id]) => admin || id === "general" || id === "owners" || id === "project" || id === "environments" || id === "variables" || id === "scanning" || id === "pipelines");
  return (
    <RepoFrame path={path} tab={section === "mirroring" ? "mirrors" : section === "history" ? "history" : "settings"} title="Settings" error={error}>
      <div className="rs-layout">
        <nav className="rs-nav" aria-label="Settings sections">
          <ul>{visible.map(([id, label]) => (
            <li key={id}><a href={`/repositories/${path}/settings?section=${id}`} aria-current={section === id ? "page" : undefined} className={section === id ? "on" : ""}
              onClick={(e) => { e.preventDefault(); setChosen(id, "push"); }}>{label}</a></li>
          ))}</ul>
        </nav>
        <div className="rs-body">
          {!repo ? <div className="loading" role="status">Loading…</div> : <Body section={section} repo={repo} admin={admin} onChanged={setRepo} path={path} />}
        </div>
      </div>
    </RepoFrame>
  );
}

function Body({ section, repo, admin, onChanged, path }: { section: Section; repo: HostedRepo; admin: boolean; onChanged: (r: HostedRepo) => void; path: string }) {
  const linked = useLinked(path);
  const project = linked.project;
  const inst = useInstallation();
  const needAdmin = <Sheet><EmptyState title="For the repository's administrators">Ask one of them to change this, or to make you one.</EmptyState></Sheet>;
  const needPipeline = <Sheet><EmptyState title="Nothing runs for this repository yet" action={<Link href="/projects/new" className="btn btn-primary">Add a pipeline</Link>}>{terms().say("These settings belong to the {project} that reads a pipeline from this repository.")}</EmptyState></Sheet>;
  switch (section) {
    case "general": return <><CloneBox repo={repo} /><RepoGeneral repo={repo} admin={admin} onChanged={onChanged} part="general" /></>;
    case "danger": return <RepoGeneral repo={repo} admin={admin} onChanged={onChanged} part="danger" />;
    case "branches": return admin ? <><Protected repo={repo} /><ProtectedTags repo={repo} /></> : needAdmin;
    case "pulls": return admin ? <MergeRulesPanel path={repo.path} /> : needAdmin;
    case "owners": return (
      <Sheet title="Code owners and reviewers" pad>
        <p className="sub">Who must review a change is read from a <Mono>CODEOWNERS</Mono> file in the repository (at the top, in <Mono>docs/</Mono> or in <Mono>.launchway/</Mono>), on the pull request's target branch. Each pull request shows who owns the files it changes and who still has to approve.</p>
        <p><Link href={`/repositories/${path}/code?path=CODEOWNERS`} className="btn">Open CODEOWNERS</Link> <Link href={`/repositories/${path}/pulls`} className="btn">Pull requests</Link></p>
      </Sheet>
    );
    case "pipelines": return project ? <><ProjectTriggers project={project} /><Sheet title="More" pad><p><Link href={`/projects/${encodeURIComponent(project)}/outside`} className="btn">What this repository's host reports</Link> <Link href={`/projects/${encodeURIComponent(project)}/caches`} className="btn">Caches</Link></p></Sheet></> : needPipeline;
    case "environments": {
      const envs = project ? inst.environments.filter((e) => e.projects.includes(project)) : [];
      return !project ? needPipeline : (
        <Sheet title="Environments allowed" pad>
          {envs.length === 0 ? <p className="sub">This repository's Flights may not launch to any environment yet.</p> : <ul className="plain">{envs.map((e) => <li key={e.name}><Link href={`/deployments/environments/${encodeURIComponent(e.name)}`}>{e.name}</Link>{e.protected ? " (protected)" : ""}</li>)}</ul>}
          <p className="sub">Which environments a repository may launch to is set on the environment.</p>
        </Sheet>
      );
    }
    case "variables": return project ? <VariablesPanel level="project" scope={project} /> : needPipeline;
    case "hooks": return admin ? <HooksPanel scope={{ owner: repo.home ?? "", name: repo.name }} who={`events of ${repo.path}`} /> : needAdmin;
    case "keys": return admin ? <><DeployKeys repo={repo} /><RepoReach repo={repo} /></> : needAdmin;
    case "scanning": return project ? (
      <Sheet title="Security scanning" pad>
        <p className="sub">Which checks run on this repository, and which block a merge or a launch, are its policies.</p>
        <p><Link href={`/projects/${encodeURIComponent(project)}/standards`} className="btn">Policies for this repository</Link> <Link href={`/repositories/${path}/security`} className="btn">Security</Link></p>
      </Sheet>
    ) : needPipeline;
    case "mirroring": return admin ? <MirrorsPanel path={repo.path} /> : needAdmin;
    case "history": return <Suspense fallback={<div className="loading">Loading…</div>}><ImportedHistory path={repo.path} /></Suspense>;
    case "project": return <ProjectMove project={project} loaded={linked.loaded} current={linked.row?.project ?? ""} row={linked.row} />;
  }
}

function MirrorsPanel({ path }: { path: string }) {
  const [repo, setRepo] = useState<import("../../mirrors").Repository | null>(null);
  const [error, setError] = useState<unknown>(null);
  const load = () => import("../../mirrors").then((m) => m.mirrorsApi.repository(path)).then(setRepo).catch(setError);
  useEffect(() => { void load(); }, [path]); // eslint-disable-line react-hooks/exhaustive-deps
  return <><ErrorBox error={error} />{repo && <MirrorsTab repo={repo} reload={load} />}</>;
}

/** Which Project the Repository is filed in, and moving it, with what the move changes shown first. */
function ProjectMove({ project, loaded, current, row }: { project: string; loaded: boolean; current: string; row: import("../../repoListApi").RepoRow | null }) {
  const [units, setUnits] = useState<SquadronSummary[] | null>(null);
  const [pick, setPick] = useState<string | null>(null);
  const to = pick ?? current;
  const [plan, setPlan] = useState<MovePreview | null>(null);
  const [busy, setBusy] = useState(false);
  const [done, setDone] = useState("");
  const [error, setError] = useState<unknown>(null);
  useEffect(() => { squadronsApi.list().then((l) => setUnits(l.squadrons)).catch(setError); }, []);
  if (loaded && !project) return <Sheet><EmptyState title="Nothing runs for this repository yet" action={<Link href="/projects/new" className="btn btn-primary">Add a pipeline</Link>}>{terms().say("A repository is filed in a {unit} once it is a {project}.")}</EmptyState></Sheet>;
  const preview = async () => { setBusy(true); setError(null); setDone(""); try { setPlan(await squadronsApi.previewMove([project], to)); } catch (e) { setError(e); } finally { setBusy(false); } };
  const move = async () => { setBusy(true); setError(null); try { await squadronsApi.move([project], to); setDone(`Moved to ${to || "no project"}.`); setPlan(null); } catch (e) { setError(e); } finally { setBusy(false); } };
  const p = plan?.plans[0];
  return (
    <Sheet title={terms().say("{Unit}")} pad>
      <ErrorBox error={error} />
      <p className="sub">{current ? <>Filed in <Link href={`/units/${encodeURIComponent(current)}`}>{current}</Link>.</> : "Not filed in any project."}</p>
      <label className="field"><span>Move to</span>
        <select value={to} onChange={(e) => { setPick(e.target.value); setPlan(null); setDone(""); }}>
          <option value="">No project</option>
          {(units ?? []).map((u) => <option key={u.name} value={u.name}>{u.display_name || u.name}</option>)}
        </select></label>
      <div><button type="button" className="btn" disabled={busy || to === current} onClick={preview}>See what moving changes</button></div>
      {p && (
        <div role="status">
          {p.blocked ? <p className="callout callout-err">{p.reasons.join(" ")}</p> : (
            <>
              <p>{p.stops.length + p.starts.length + p.variables.length + p.secrets.length + p.access.length === 0 ? "Nothing else changes." : `${p.stops.length} stop, ${p.starts.length} start, ${p.variables.length} variables and ${p.access.length} access changes.`}</p>
              <button type="button" className="btn btn-primary" disabled={busy} onClick={move}>Move</button>
            </>
          )}
        </div>
      )}
      {done && <p role="status">{done}</p>}
      {row && (row.cmdb_id || (row.projects ?? []).length > 0) && (
        <dl className="kvlist">
          {row.cmdb_id && <><dt>CMDB component</dt><dd className="mono">{row.cmdb_id}</dd></>}
          {(row.projects ?? []).length > 0 && <><dt>Belongs to</dt><dd>{(row.projects ?? []).map((p, i) => <span key={p}>{i > 0 && ", "}<Link href={`/units/${encodeURIComponent(p)}`}>{p}</Link>{p === (row.home_project || row.project) ? " (home)" : ""}</span>)}</dd></>}
        </dl>
      )}
      {current && <p className="faint small">The CMDB id, other Projects and the rules that assign it are changed on <Link href={`/units/${encodeURIComponent(current)}`}>the Project's page</Link>.</p>}
    </Sheet>
  );
}
