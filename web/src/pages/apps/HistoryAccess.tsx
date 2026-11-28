import { useCallback, useMemo } from "react";
import { accessApi, PERMISSION_WORD, minutes, type AccessView, type GrantsView } from "../../accessApi";
import { api, type DeploymentView } from "../../api";
import { useMe } from "../../auth";
import { RollbackControl } from "../../components/Rollback";
import { HistoryNote } from "../../components/RollbackRun";
import { DeployStatePill } from "../../components/Deployment";
import { EntityLink } from "../../components/EntityLink";
import { ErrorBox } from "../../components/ui";
import { ago, clock, shortSha } from "../../format";
import { useLoad } from "../../guided/useLoad";
import { LinkButton, Sheet } from "../../kit/layout";
import { Chip } from "../../kit/Status";
import { DivLoading } from "../../kit/bits";
import { terms } from "../../terms";
import type { AppCtx } from "./ctx";
import { grantReach } from "./model";

/** What was launched here, newest first, with the rollback where the server says it will work. */
export function HistoryPane({ ctx }: { ctx: AppCtx }) {
  const { cell, repo, service, environment, now } = ctx;
  const fn = useCallback((bg: boolean) => api.deployments({ project: repo, service, limit: 30 }, bg), [repo, service]);
  const hist = useLoad<DeploymentView[]>(fn, 15000);
  const rows = (hist.data ?? []).filter((x) => x.environment === environment);
  return (
    <div className="stack" style={{ gap: 16 }}>
      {cell.unit.rollback && (
        <Sheet title={terms().say("{Rollback:do}")} actions={<span className="faint small">after a launch succeeded</span>}>
          <div className="sh-b"><RollbackControl action={cell.unit.rollback} unit={{ project: repo, service, environment }} /></div>
        </Sheet>
      )}
      <Sheet title="History" actions={<span className="faint small">launches of {service} to {environment}, newest first</span>}>
        <ErrorBox error={hist.error} />
        {!hist.data && hist.error == null && <DivLoading>Loading…</DivLoading>}
        {hist.data && rows.length === 0 && <p className="sh-b faint">Nothing has been launched here yet.</p>}
        {rows.length > 0 && (
          <ul className="rowlist" data-testid="history">
            {rows.map((x) => (
              <li key={x.id}>
                <div className="main"><div className="nm mono">{x.version}</div>
                  <div className="sb"><EntityLink kind="run" name={terms().say(`{run} #${x.run_number}`)} id={x.run_id} />{x.commit ? ` · ${shortSha(x.commit)}` : ""}{x.detail ? ` · ${x.detail}` : ""}</div><HistoryNote d={x} /></div>
                <DeployStatePill d={x} now={now} />
                <span className="faint small" title={clock(x.opened_at)}>{ago(x.opened_at, now)}</span>
              </li>
            ))}
          </ul>
        )}
      </Sheet>
    </div>
  );
}

const YES = <Chip tone="ok">You may</Chip>;
const NO = <Chip>Not for you</Chip>;

/** Who may read logs, open a terminal or a port where: what you may do in each environment, the rule that decides it, and, for an administrator, the grants. */
export function AccessPane({ ctx }: { ctx: AppCtx }) {
  const me = useMe();
  const cells = useMemo(() => ctx.cells.filter((c) => c.unit.last), [ctx.cells]);
  const mineFn = useCallback(async () => {
    const out: Record<string, AccessView | null> = {};
    await Promise.all(cells.map(async (c) => { out[c.environment] = await accessApi.view(c.unit.last!.run_id, c.unit.last!.id).catch(() => null); }));
    return out;
  }, [cells]);
  const mine = useLoad(mineFn, 60000);
  const grantsFn = useCallback(() => (me?.admin ? accessApi.grants() : Promise.resolve<GrantsView | null>(null)), [me?.admin]);
  const grants = useLoad(grantsFn);
  const here = mine.data?.[ctx.environment] ?? null;
  return (
    <div className="stack" style={{ gap: 16 }}>
      <Sheet title="What you may do">
        <ErrorBox error={mine.error} />
        {!mine.data && mine.error == null && <DivLoading>Loading…</DivLoading>}
        {mine.data && (
          <table className="ap-matrix" data-testid="access">
            <thead><tr><th scope="col">Environment</th><th scope="col">Logs, events, describe</th><th scope="col">Port-forward</th><th scope="col">Terminal</th><th scope="col">Debug container</th></tr></thead>
            <tbody>
              {cells.map((c) => {
                const a = mine.data?.[c.environment];
                return (
                  <tr key={c.environment}>
                    <th scope="row">{c.environment}{a?.production && <> <span className="ap-prod">production</span></>}</th>
                    {a ? <><td>{a.view ? YES : NO}</td><td>{a.forward ? YES : NO}</td><td>{a.shell ? <>{YES}{a.shell_read_only ? <span className="faint small"> watch only</span> : null}</> : NO}</td><td>{a.debug ? YES : NO}</td></> : <td colSpan={4} className="faint">not known</td>}
                  </tr>
                );
              })}
            </tbody>
          </table>
        )}
        <div className="sh-b stack" style={{ gap: 6 }}>
          <p className="faint small">Everything here is off until an administrator grants it to a group or a person for an environment. A shell, a debug container or a port also needs the operator role on the Repository.</p>
          {here?.production && <p className="ap-rule" role="note"><b>{ctx.environment} is a production environment.</b> A grant counts there only when it names {ctx.environment} exactly (a pattern such as * does not reach it), and a session asks why. {here.record ? "Terminals are recorded. " : ""}A session ends after {minutes(here.idle_seconds)} without typing, or {minutes(here.max_seconds)} at most.</p>}
          {here && !here.production && <p className="faint small">A session ends after {minutes(here.idle_seconds)} without typing, or {minutes(here.max_seconds)} at most.{here.record ? " A terminal is recorded." : ""}</p>}
        </div>
      </Sheet>
      <Sheet title="Who holds a grant here" actions={me?.admin ? <LinkButton sm href="/settings/access/workloads" icon="arrow">All grants and sessions</LinkButton> : undefined}>
        {!me?.admin && <p className="sh-b faint">Grants are read by administrators. If a button is off for you, the reason is next to it; an administrator can grant it.</p>}
        {me?.admin && <ErrorBox error={grants.error} />}
        {me?.admin && grants.data && (() => {
          const prod = here?.production ?? false;
          const rows = grants.data.grants.map((g) => ({ g, reach: grantReach(g, ctx.repo, ctx.environment, prod) })).filter((x) => x.reach.length > 0);
          if (rows.length === 0) return <p className="sh-b faint">No grant reaches {ctx.environment}{prod ? ", a production environment (it needs one that names it exactly)" : ""}. Only the operator role’s own reading of logs applies.</p>;
          return (
            <ul className="rowlist" data-testid="grants">
              {rows.map(({ g, reach }, i) => (
                <li key={i}><div className="main"><div className="nm">{g.group ? `Group ${g.group}` : `Person ${g.user}`}</div><div className="sb">{reach.map((p) => PERMISSION_WORD[p] ?? p).join(" · ")}{g.read_only ? " · a terminal to watch only" : ""}</div></div></li>
              ))}
            </ul>
          );
        })()}
      </Sheet>
    </div>
  );
}
