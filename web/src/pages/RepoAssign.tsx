import { useState } from "react";
import { ErrorBox } from "../components/ui";
import { Dialog } from "../kit/Dialog";
import { projectsApi, type ProjectRow } from "../projectsApi";
import { rowName, type RepoRow } from "../repoListApi";

/** Files one repository under a Project, from its row: pick the Project, and the inventory's component for the repository is assigned. */
export function RepoAssignDialog({ row, projects, onClose, onDone }: { row: RepoRow; projects: ProjectRow[]; onClose: () => void; onDone: () => void }) {
  const name = rowName(row);
  const [project, setProject] = useState("");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<unknown>(null);
  const submit = async (e: React.FormEvent) => {
    e.preventDefault();
    setBusy(true); setError(null);
    try {
      const found = (await projectsApi.components({ unassigned: true })).components?.find((c) => c.kind === "repository" && (c.name === name || c.ref === name));
      if (!found) throw new Error(`${name} is not in the inventory yet, so it cannot be assigned from here. Open the Project and use Assign repositories.`);
      await projectsApi.assign(found.id, project, false);
      onDone();
    } catch (err) { setError(err); setBusy(false); }
  };
  return (
    <Dialog label={`Assign ${name} to a Project`} onClose={onClose}>
      <h2 className="h-sm">Assign {name} to a Project</h2>
      <form onSubmit={submit} className="inputs-form" aria-label="Assign to a Project">
        <label className="field"><span>Project</span>
          <select value={project} required data-autofocus onChange={(e) => setProject(e.target.value)}>
            <option value="">Choose a Project</option>
            {projects.map((p) => <option key={p.name} value={p.name}>{p.display_name || p.name}</option>)}
          </select></label>
        <ErrorBox error={error} />
        <div className="dialog-actions">
          <button type="button" className="btn" onClick={onClose}>Cancel</button>
          <button type="submit" className="btn btn-primary" disabled={busy || !project}>{busy ? "Assigning…" : "Assign"}</button>
        </div>
      </form>
    </Dialog>
  );
}
