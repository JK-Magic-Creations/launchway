import { useState } from "react";
import type { Me, Project } from "../../api";
import type { Following, SharedOffer } from "../../api/dashboard";
import { ErrorBox } from "../../components/ui";
import { announce } from "../../kit/announce";
import { Dialog } from "../../kit/Dialog";

/** What a person who is offered a Project's layout, or follows one, sees above their Home. */
export function SharedBanner({ offers, following, customized, busy, onUse, onStop, onArrange }: {
  offers: SharedOffer[]; following: Following | null; customized: boolean; busy: boolean;
  onUse: (project: string, mode: "adopt" | "follow") => void; onStop: () => void; onArrange: () => void;
}) {
  if (following) {
    return (
      <section className="hshared" aria-label="Shared layout">
        <p>You are following <b>{following.name}</b>, the layout {following.by} shared with {following.project}. When it changes, your Home changes. Arranging your own Home stops this.</p>
        <div className="hbar-a">
          <button type="button" className="btn" onClick={onArrange}>Arrange my own</button>
          <button type="button" className="btn" disabled={busy} onClick={onStop}>Stop following, keep what I see</button>
        </div>
      </section>
    );
  }
  if (customized || offers.length === 0) return null;
  return (
    <>
      {offers.slice(0, 2).map((o) => (
        <section key={o.project} className="hshared" aria-label={`Layout shared with ${o.project}`}>
          <p><b>Use {o.name}</b>: the layout {o.by} shared with {o.project}. Take a copy to change as you like, or follow it and keep in step with it.</p>
          <div className="hbar-a">
            <button type="button" className="btn btn-primary" disabled={busy} aria-label={`Use ${o.name} as a copy`} onClick={() => onUse(o.project, "adopt")}>Use a copy</button>
            <button type="button" className="btn" disabled={busy} aria-label={`Follow ${o.name}`} onClick={() => onUse(o.project, "follow")}>Follow it</button>
          </div>
        </section>
      ))}
    </>
  );
}

/** The projects a person leads (the admin role on them, or an administrator's everything): where they may share a layout. */
export function leadProjects(me: Me, projects: Project[]): string[] {
  return projects.filter((p) => me.admin || me.roles?.[p.name] === "admin").map((p) => p.name);
}

/** Share my layout with a Project, or stop sharing it. */
export function ShareDialog({ projects, offers, onShare, onUnshare, onClose }: {
  projects: string[]; offers: SharedOffer[]; onShare: (project: string, name: string) => Promise<void>; onUnshare: (project: string) => Promise<void>; onClose: () => void;
}) {
  const [project, setProject] = useState(projects[0] ?? "");
  const [name, setName] = useState("");
  const [error, setError] = useState<unknown>(null);
  const [busy, setBusy] = useState(false);
  const shared = offers.find((o) => o.project === project);
  const run = (f: () => Promise<void>, said: string) => { setBusy(true); setError(null); f().then(() => { announce(said); setBusy(false); onClose(); }, (e) => { setError(e); setBusy(false); }); };
  return (
    <Dialog label="Share my layout" onClose={onClose} className="hcat">
      <form className="hset" onSubmit={(e) => { e.preventDefault(); run(() => onShare(project, name), `Shared with ${project}.`); }}>
        <div className="sh-h"><h2>Share my layout with a project</h2></div>
        <p className="wmuted">Members of the project who can read it are offered your layout; they copy it or follow it. Your own changes after you share do not reach them until you share again.</p>
        <div className="hset-f">
          <label htmlFor="sh-project">Project</label>
          <select id="sh-project" value={project} onChange={(e) => setProject(e.target.value)}>{projects.map((p) => <option key={p} value={p}>{p}</option>)}</select>
        </div>
        <div className="hset-f">
          <label htmlFor="sh-name">Name of the layout</label>
          <input id="sh-name" type="text" maxLength={60} value={name} placeholder={shared?.name ?? "for example, On call"} onChange={(e) => setName(e.target.value)} />
        </div>
        {shared && <p className="wmuted">{shared.by} already shared “{shared.name}” with {project}. Sharing again replaces it.</p>}
        <ErrorBox error={error} />
        <div className="hset-a">
          <button type="submit" className="btn btn-primary" disabled={busy || !project}>Share</button>
          {shared && <button type="button" className="btn btn-danger-outline" disabled={busy} onClick={() => run(() => onUnshare(project), `Stopped sharing with ${project}.`)}>Stop sharing</button>}
          <button type="button" className="btn" onClick={onClose}>Cancel</button>
        </div>
      </form>
    </Dialog>
  );
}
