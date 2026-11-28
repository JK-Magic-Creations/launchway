import { useCallback } from "react";
import { accessApi, minutes, PERMISSION_WORD, type SessionRow } from "../../accessApi";
import { ErrorBox } from "../../components/ui";
import { useMe } from "../../auth";
import { clock } from "../../format";
import { useLoad } from "../../guided/useLoad";
import { Empty } from "../../components/ui";
import { PageHead, Sheet } from "../../kit/layout";
import { Chip } from "../../kit/Status";
import { DivLoading, SpanHidden } from "../../kit/bits";
import "../../apps.css";

/** The grants of access to running workloads and the sessions that were opened: who, which environment, which permission, and for how long.
 * The grants are set in the server's configuration (workload_access.grants); this page reads them. */
export function WorkloadAccessPage() {
  const me = useMe();
  const gfn = useCallback(() => accessApi.grants(), []);
  const sfn = useCallback(() => accessApi.sessions().then((r) => r.sessions), []);
  const grants = useLoad(gfn);
  const sessions = useLoad(sfn, 15000);
  if (me && !me.admin) return <div className="page"><Empty title="Administrators only">Who holds a grant is read by an administrator.</Empty></div>;
  const g = grants.data;
  return (
    <div className="page ap-page">
      <PageHead eyebrow="Settings · People and access" title="Access to running workloads"
        sentence="Nothing here is on until a grant turns it on for an environment. A production environment accepts only a grant that names it exactly." />
      <Sheet title="Grants" actions={<span className="faint small">set in the server’s configuration, under workload_access.grants</span>}>
        <ErrorBox error={grants.error} />
        {!g && grants.error == null && <DivLoading>Loading…</DivLoading>}
        {g && g.grants.length === 0 && <p className="sh-b faint">No grants: nobody may open a terminal, a debug container or a port, and only the operator role of a Repository reads its logs.</p>}
        {g && g.grants.length > 0 && (
          // eslint-disable-next-line jsx-a11y/no-noninteractive-tabindex
          <div role="region" aria-label="Grants" tabIndex={0} style={{ overflowX: "auto" }}>
            <table className="ap-matrix" data-testid="grants-table">
              <thead><tr><th scope="col">Who</th><th scope="col">Environments</th><th scope="col">Permissions</th><th scope="col">Repositories</th></tr></thead>
              <tbody>
                {g.grants.map((x, i) => (
                  <tr key={i}>
                    <th scope="row">{x.group ? `Group ${x.group}` : `Person ${x.user}`}</th>
                    <td className="mono">{x.environments.join(", ")}{x.production_exact.length > 0 && <div className="faint small">named exactly (only these can reach a production environment): {x.production_exact.join(", ")}</div>}</td>
                    <td>{x.permissions.map((p) => PERMISSION_WORD[p] ?? p).join(", ")}{x.read_only && <> <Chip>terminal to watch only</Chip></>}</td>
                    <td className="mono">{x.projects?.length ? x.projects.join(", ") : <span className="faint">all</span>}</td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        )}
        {g && (
          <p className="sh-b faint small">
            A session ends after {minutes(g.limits.idle_seconds)} without typing, or {minutes(g.limits.max_seconds)} at most; {g.limits.sessions_per_user} open at once per person;
            {g.limits.record ? ` terminals are recorded and kept ${g.limits.recording_retention_days} days.` : " terminals are not recorded."}
          </p>
        )}
      </Sheet>
      <Sheet title="Sessions" actions={<span className="faint small">newest first</span>}>
        <ErrorBox error={sessions.error} />
        {!sessions.data && sessions.error == null && <DivLoading>Loading…</DivLoading>}
        {sessions.data && sessions.data.length === 0 && <p className="sh-b faint">No sessions have been opened.</p>}
        {sessions.data && sessions.data.length > 0 && (
          <ul className="rowlist" data-testid="sessions">
            {(sessions.data as SessionRow[]).map((s) => (
              <li key={s.id}>
                <div className="main"><div className="nm">{s.actor} · {s.kind}</div><div className="sb">{s.project} in {s.airfield} · {clock(s.started_at)}{s.error ? ` · ${s.error}` : ""}</div></div>
                <div className="cell"><Chip>{s.state}</Chip></div>
                <div className="cell">{s.kind !== "forward" && <a href={accessApi.recordingHref(s.id)} download>Recording<SpanHidden> of session {s.id}</SpanHidden></a>}</div>
              </li>
            ))}
          </ul>
        )}
      </Sheet>
    </div>
  );
}
