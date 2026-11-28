import { lazy, Suspense, useState } from "react";
import { PERMISSION_WORD, whyNot, type AccessView } from "../../accessApi";
import { OpenInArgo } from "../../components/ArgoLink";
import { ErrorBox } from "../../components/ui";
import { plainHealth, plainSync } from "../../guided/derive";
import { Button, LinkButton, Sheet } from "../../kit/layout";
import { Chip, type Tone } from "../../kit/Status";
import { DivLoading } from "../../kit/bits";
import type { LNode } from "../../launchApi";
import { accessApi } from "../../accessApi";
import { Dialog } from "../../kit/Dialog";
import { useLoad } from "../../guided/useLoad";
import { useCallback } from "react";
import type { AppCtx } from "./ctx";
import { ForwardDialog } from "./ForwardDialog";

const TerminalDialog = lazy(() => import("./TerminalDialog"));
const TONE: Record<string, Tone | undefined> = { ok: "ok", warn: "warn", bad: "bad", run: "run", idle: undefined };
const HEALTH_TONE: Record<string, Tone | undefined> = { Healthy: "ok", Progressing: "run", Degraded: "bad", Missing: "bad", Suspended: "warn", Completed: "ok" };

/** The rules for what a person may do in the pods of this environment, said once where the buttons are: why a button is off, and the stricter production rule. */
export function AccessRules({ access, environment }: { access: AccessView | null; environment: string }) {
  if (!access) return null;
  const off = (["access.shell", "access.forward", "access.view"] as const).filter((p) => !({ "access.shell": access.shell, "access.forward": access.forward, "access.view": access.view })[p]);
  return (
    <div className="stack" style={{ gap: 6 }}>
      {access.production && (
        <p className="ap-rule" role="note"><b>{environment} is a production environment.</b> A terminal, a debug container or a port needs a grant that names {environment} exactly (a pattern such as * does not reach it), and every session asks why. Each one is in the audit log.</p>
      )}
      {off.map((p) => <p key={p} className="ap-why"><b>{PERMISSION_WORD[p]}:</b> {whyNot(access, p) || "not allowed here."}</p>)}
    </div>
  );
}

function podRow(n: LNode) {
  const cs = (n.containers ?? []).filter((c) => !c.init);
  const ready = cs.filter((c) => c.ready).length;
  const restarts = cs.reduce((a, c) => a + c.restarts, 0);
  return { ready, total: cs.length, restarts };
}

/** What the controller manages: each object with its sync and health, and the pods, with a way to read, describe, open a terminal in or reach a port of each. */
export function ResourcesTab({ ctx }: { ctx: AppCtx }) {
  const { cell, tree, access } = ctx;
  const [dialog, setDialog] = useState<null | { kind: "terminal" | "forward" | "describe"; pod: LNode }>(null);
  const snap = cell.unit.live?.snapshot ?? ctx.d?.snapshot;
  const resources = snap?.app?.resources ?? [];
  const a = access.data;
  const pods = (tree.data?.tree.nodes ?? []).filter((n) => n.kind === "Pod" && n.change !== "leftover");
  const sync = cell.app ? plainSync(cell.app.sync) : null;
  const health = cell.app ? plainHealth(cell.app.health) : null;
  return (
    <div className="stack" style={{ gap: 16 }}>
      <Sheet title="Resources" actions={<span className="ap-actions">
        {sync && <Chip tone={TONE[sync.tone]}>{sync.label}</Chip>}{health && <Chip tone={TONE[health.tone]}>{health.label}</Chip>}
        {cell.app && <OpenInArgo application={cell.app.name} sm />}
        {ctx.d && <LinkButton sm href={`/runs/${ctx.run}/launch/${ctx.dep}`} icon="arrow">Full object tree</LinkButton>}
      </span>}>
        {resources.length === 0 ? <p className="sh-b faint">The controller has not reported its objects yet. They appear here once a launch runner has looked at the application.</p> : (
          <ul className="rowlist">
            {resources.map((r) => (
              <li key={`${r.kind}/${r.namespace}/${r.name}`} className={!r.found || (r.health && r.health !== "Healthy") ? "warn" : ""}>
                <div className="main"><div className="nm"><span className="mono">{r.kind}</span> {r.name}</div><div className="sb">{r.namespace ?? ""}{r.message ? ` · ${r.message}` : ""}</div></div>
                <div className="cell">{r.found ? [r.sync, r.health].filter(Boolean).join(", ") || "no state reported" : "not found"}</div>
              </li>
            ))}
          </ul>
        )}
      </Sheet>

      <Sheet title="Pods" actions={<span className="faint small">{pods.length} {pods.length === 1 ? "pod" : "pods"}</span>}>
        {tree.error != null && !tree.data && <ErrorBox error={tree.error} />}
        {!tree.data && tree.error == null && <DivLoading>Reading the pods…</DivLoading>}
        {tree.data && pods.length === 0 && <p className="sh-b faint">No pods yet. They appear here as soon as the launch starts them.</p>}
        {pods.length > 0 && (
          <ul className="rowlist" data-testid="pods">
            {pods.map((n) => {
              const r = podRow(n);
              return (
                <li key={n.id} className={n.health === "Healthy" || n.health === "Completed" ? "" : "warn"}>
                  <div className="main">
                    <div className="nm mono">{n.name}</div>
                    <div className="sb">{r.ready}/{r.total} ready{r.restarts ? ` · ${r.restarts} restarts` : ""}{n.image ? ` · ${n.image}` : ""}{n.not_ready?.why ? ` · ${n.not_ready.why}` : ""}</div>
                  </div>
                  <div className="cell"><Chip tone={HEALTH_TONE[n.health]}>{n.health}</Chip></div>
                  <div className="cell ap-actions">
                    <Button sm disabled={!a?.view} title={a?.view ? undefined : whyNot(a, "access.view")} onClick={() => ctx.readLogs("pod:" + n.name)}>Logs</Button>
                    <Button sm disabled={!a?.view} title={a?.view ? undefined : whyNot(a, "access.view")} onClick={() => setDialog({ kind: "describe", pod: n })}>Describe</Button>
                    <Button sm icon="terminal" disabled={!a?.shell && !a?.debug} title={a?.shell || a?.debug ? undefined : whyNot(a, "access.shell")} onClick={() => setDialog({ kind: "terminal", pod: n })}>Terminal</Button>
                    <Button sm disabled={!a?.forward} title={a?.forward ? undefined : whyNot(a, "access.forward")} onClick={() => setDialog({ kind: "forward", pod: n })}>Port-forward</Button>
                  </div>
                </li>
              );
            })}
          </ul>
        )}
        <div className="sh-b"><AccessRules access={a} environment={ctx.environment} /></div>
      </Sheet>

      {dialog?.kind === "describe" && <Describe run={ctx.run} dep={ctx.dep} pod={dialog.pod.name} onClose={() => setDialog(null)} />}
      {dialog?.kind === "forward" && a && <ForwardDialog run={ctx.run} dep={ctx.dep} pod={dialog.pod.name} ports={dialog.pod.ports ?? []} access={a} environment={ctx.environment} onClose={() => setDialog(null)} />}
      {dialog?.kind === "terminal" && a && (
        <Suspense fallback={<DivLoading>Loading the terminal…</DivLoading>}>
          <TerminalDialog run={ctx.run} dep={ctx.dep} pod={dialog.pod} access={a} environment={ctx.environment} onClose={() => setDialog(null)} />
        </Suspense>
      )}
    </div>
  );
}

function Describe({ run, dep, pod, onClose }: { run: string; dep: string; pod: string; onClose: () => void }) {
  const fn = useCallback(() => accessApi.describe(run, dep, pod), [run, dep, pod]);
  const d = useLoad(fn);
  return (
    <Dialog label={`Description of ${pod}`} onClose={onClose} className="ap-modal">
      <div className="pj-head"><h2>Description of <span className="mono">{pod}</span></h2><Button sm onClick={onClose}>Close</Button></div>
      {d.error != null && <ErrorBox error={d.error} />}
      {!d.data && d.error == null && <DivLoading>Reading…</DivLoading>}
      {/* A region wider than the page scrolls, and a keyboard reaches it only when it takes focus. */}
      {/* eslint-disable-next-line jsx-a11y/no-noninteractive-tabindex */}
      {d.data && <pre className="ap-pre" tabIndex={0}>{d.data.text}</pre>}
    </Dialog>
  );
}
