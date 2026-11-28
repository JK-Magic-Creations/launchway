import { useEffect, useMemo, useState } from "react";
import { api, type Approval, type Me } from "../../api";
import { v2bApi, type ApprovalSettings } from "../../api/v2b";
import { ago, duration } from "../../format";
import { useInstallation } from "../../guided/facts";
import { useLaunchLines } from "../../guided/useLaunchLines";
import { announce } from "../../kit/announce";
import { onLink } from "../../router";
import { terms } from "../../terms";
import { Card } from "./Card";
import { Confirm } from "../../dash/RowActions";
import { evidenceOf, tapsFor } from "./oneTap";
import type { WidgetProps } from "./widgets";

/** The Clearances waiting on this person, each with the risk summary and two buttons that answer in one tap: the same calls
 * as the Flight's own page, so the same rules (who may decide, not the starter, not twice, the deadline, the quorum) apply.
 * A button the server would refuse is off, with the reason beside it. */
export function Clearances({ def, item, me, now, onScope }: WidgetProps) {
  const inst = useInstallation();
  const lines = useLaunchLines(30);
  const [settings, setSettings] = useState<ApprovalSettings | null>(null);
  const [done, setDone] = useState<Record<string, string>>({});
  const [busy, setBusy] = useState("");
  const [error, setError] = useState<{ key: string; text: string } | null>(null);
  useEffect(() => { v2bApi.approvalSettings().then(setSettings, () => undefined); }, []);
  const approvals = inst.approvals;
  const oldest = approvals.reduce((a, x) => (a === 0 || (x.waiting_since && x.waiting_since < a) ? x.waiting_since : a), 0);
  const runs = useMemo(() => new Map(inst.runs.map((r) => [r.id, r])), [inst.runs]);
  const lineOf = useMemo(() => new Map((lines ?? []).map((l) => [l.run, l])), [lines]);
  const show = item.size === "s" ? 1 : 4;
  const key = (a: Approval) => a.run_id + "/" + a.step_id;

  const answer = async (a: Approval, go: boolean) => {
    setBusy(key(a)); setError(null);
    try {
      await (go ? api.approve : api.reject)(a.run_id, a.step_id, "");
      const said = go ? terms().say(`Cleared ${a.project} #${a.run_number}.`) : terms().say(`Held ${a.project} #${a.run_number}.`);
      setDone((d) => ({ ...d, [key(a)]: said }));
      announce(said);
      inst.reload();
    } catch (e) {
      setError({ key: key(a), text: e instanceof Error ? e.message : "The server refused it." });
    } finally { setBusy(""); }
  };

  return (
    <Card def={def} count={null} scope={undefined} onScope={onScope} href="/activity/approvals">
      <div className="wbig">{approvals.length}</div>
      <div className="wmuted">{approvals.length === 0 ? "Nothing waits on you." : `oldest ${ago(oldest, now)}`}</div>
      {approvals.length > 0 && (
        <ul className="wlist wclear">
          {approvals.slice(0, show).map((a) => (
            <ClearanceRow key={key(a)} a={a} me={me} now={now} settings={settings} said={done[key(a)]} busy={busy === key(a)} anyBusy={busy !== ""}
              evidence={[...evidenceOf(runs.get(a.run_id)), ...(lineOf.get(a.run_id)?.now ? [lineOf.get(a.run_id)!.now] : [])]}
              error={error?.key === key(a) ? error.text : ""} onAnswer={(go) => answer(a, go)} />
          ))}
        </ul>
      )}
    </Card>
  );
}

function ClearanceRow({ a, me, now, settings, said, busy, anyBusy, evidence, error, onAnswer }: {
  a: Approval; me: Me; now: number; settings: ApprovalSettings | null; said?: string; busy: boolean; anyBusy: boolean; evidence: string[]; error: string; onAnswer: (go: boolean) => void;
}) {
  const taps = tapsFor(a, me, settings, now);
  // On a protected environment (the server's flag) the answer is asked for twice: a tap on a phone is easy to make by mistake.
  const [ask, setAsk] = useState<null | boolean>(null);
  const tap = (go: boolean) => (a.protected ? setAsk(go) : onAnswer(go));
  const id = `why-${a.run_id}-${a.step_id}`.replace(/[^a-zA-Z0-9_-]/g, "_");
  const why = [taps.clear, taps.hold].filter((x, i, l) => x && l.indexOf(x) === i).join(" ");
  return (
    <li className="wrow wclr">
      <div className="wtx">
        <a href={`/runs/${a.run_id}`} onClick={onLink}><b>{a.project} #{a.run_number}</b></a>
        <span className="wmuted">{a.message || a.commit_subject}{a.started_by ? ` · by ${a.started_by}` : ""}{a.deadline > now ? ` · expires in ${duration(a.deadline - now)}` : ""}</span>
        {(evidence.length > 0 || taps.quorum) && <span className="wmuted wev">{[taps.quorum, ...evidence].filter(Boolean).join(" · ")}</span>}
      </div>
      {said ? <span className="wmuted" role="status">{said}</span> : (
        <div className="waside wtap">
          <button type="button" className="btn btn-primary" disabled={busy || anyBusy || !!taps.clear} aria-describedby={taps.clear ? id : undefined}
            aria-label={`Clear ${a.project} #${a.run_number} for launch`} onClick={() => tap(true)}>Clear</button>
          <button type="button" className="btn btn-danger-outline" disabled={busy || anyBusy || !!taps.hold} aria-describedby={taps.hold ? id : undefined}
            aria-label={`Hold ${a.project} #${a.run_number}`} onClick={() => tap(false)}>Hold</button>
        </div>
      )}
      {ask !== null && (
        <Confirm title={`${ask ? "Clear" : "Hold"} ${a.project} #${a.run_number} for ${a.environment}?`} label={ask ? "Clear for launch" : "Hold"} danger={!ask} onClose={() => setAsk(null)}
          go={async () => onAnswer(ask)}>
          <p>{a.environment} is a protected environment. {terms().say(ask ? "Clear lets the {deploy} go ahead." : "Hold fails this {clearance} and the {run} stops here.")}</p>
        </Confirm>
      )}
      {why && !said && <p id={id} className="wmuted wwhy" role="note">{why}</p>}
      {error && <p role="alert" className="wmuted wwhy">{error}</p>}
    </li>
  );
}
