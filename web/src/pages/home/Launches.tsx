import { useCallback } from "react";
import { api, type DeploymentView } from "../../api";
import { ago } from "../../format";
import { useLoad } from "../../guided/useLoad";
import { onLink } from "../../router";
import { terms } from "../../terms";
import { Status, type State } from "../../kit/Status";
import { Card } from "./Card";
import { RollbackLaunch } from "./CardActions";
import { byScope, customization, narrow } from "./data";
import type { WidgetProps } from "./widgets";

const stateOf = (d: DeploymentView): State => (d.verdict === "failed" || ["sync_failed", "degraded", "rollout_aborted", "source_error"].includes(d.phase) ? "bad" : d.closed_at ? "ok" : "run");

/** The latest Launches, each a card with its environment and version, and Roll back where the server offers it. */
export function Launches({ def, item, me, now, onScope }: WidgetProps) {
  const scope = item.scope ?? def.scopes[0] ?? "all";
  const fn = useCallback((bg: boolean) => api.deployments({ limit: 12 }, bg), []);
  const { data } = useLoad(fn, 30000, LAUNCH_TOPICS);
  const cz = customization(item);
  const list = data ? narrow(cz, byScope(scope, me, data, (d) => d.project), (d) => d.project) : [];
  return (
    <Card def={def} count={data ? list.length : null} scope={scope} onScope={onScope} href="/deployments">
      {!data ? <div className="wskel" aria-busy="true" /> : cz.view === "number" ? <div className="wbig">{list.length}</div> : list.length === 0 ? <p className="wempty">{terms().say("No {deploys} yet.")}</p> : (
        <ul className="wlist">{list.slice(0, 6).map((d) => (
          <li key={d.id} className="wrow">
            <Status state={stateOf(d)} />
            <div className="wtx">
              <a href={`/runs/${d.run_id}`} onClick={onLink}><b>{d.project} → {d.environment}</b></a>
              <span className="wmuted">{d.version || "no version"} · {d.phase} · {ago(d.opened_at, now)}</span>
            </div>
            <div className="waside"><RollbackLaunch d={d} me={me} /></div>
          </li>
        ))}</ul>
      )}
    </Card>
  );
}

const LAUNCH_TOPICS: ("launch" | "run")[] = ["launch", "run"];
