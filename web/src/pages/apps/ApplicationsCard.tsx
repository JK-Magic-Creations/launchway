import { useInstallation } from "../../guided/facts";
import { Sheet } from "../../kit/layout";
import { Chip } from "../../kit/Status";
import { onLink } from "../../router";
import type { ProjectInventory } from "../../projectsApi";
import { terms } from "../../terms";
import { applicationHref, applicationsHref, applicationsOf, reposOf } from "./model";

/** The card of a Project's page: how many applications run, how many are not healthy or have drifted, and the way into each. */
export function ApplicationsCard({ unit, data }: { unit: string; data: ProjectInventory }) {
  const inst = useInstallation();
  const list = applicationsOf(inst.environments, inst.applications, reposOf(data));
  const unhealthy = list.filter((a) => a.cells.some((c) => c.unhealthy)).length;
  const drifted = list.filter((a) => a.cells.some((c) => c.drifted)).length;
  return (
    <Sheet title={<>Applications <span className="faint">{list.length}</span></>} actions={<a href={applicationsHref(unit)} onClick={onLink}>See them against environments</a>}>
      {list.length === 0 ? <p className="sh-b faint">{terms().say("None {deploy:did} yet.")}</p> : (
        <>
          <p className="sh-b">
            {unhealthy === 0 && drifted === 0 ? <Chip tone="ok">All healthy</Chip> : <>{unhealthy > 0 && <Chip tone="bad">{unhealthy} not healthy</Chip>} {drifted > 0 && <Chip tone="warn">{drifted} drifted</Chip>}</>}
          </p>
          <ul className="pj-list">
            {list.slice(0, 6).map((a) => (
              <li key={a.key}><a href={applicationHref(unit, a.repo, a.service)} onClick={onLink}>{a.service}</a><span className="faint">{a.cells.map((c) => c.environment).join(", ")}</span></li>
            ))}
          </ul>
        </>
      )}
    </Sheet>
  );
}
