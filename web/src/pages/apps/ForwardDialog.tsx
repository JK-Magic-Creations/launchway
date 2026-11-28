import { useState } from "react";
import { accessApi, type AccessView, type SessionOut } from "../../accessApi";
import { ErrorBox } from "../../components/ui";
import { Dialog } from "../../kit/Dialog";
import { Button } from "../../kit/layout";
import { clock } from "../../format";

/** Opens a pod's port in a new tab. The server answers with a signed address that works once, as a click-through: the link is shown
 * for the person to follow (a tab a script opens is a tab a browser may block). */
export function ForwardDialog({ run, dep, pod, ports, access, environment, onClose }: { run: string; dep: string; pod: string; ports: string[]; access: AccessView; environment: string; onClose: () => void }) {
  const [port, setPort] = useState(ports[0]?.replace(/\D.*$/, "") ?? "");
  const [reason, setReason] = useState("");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<unknown>(null);
  const [out, setOut] = useState<SessionOut | null>(null);
  const go = async (e: React.FormEvent) => {
    e.preventDefault();
    setBusy(true); setError(null);
    try { setOut(await accessApi.open(run, dep, { kind: "forward", mode: "http", pod, port: Number(port), reason: reason.trim() || undefined })); }
    catch (err) { setError(err); setBusy(false); }
  };
  return (
    <Dialog label={`Open a port of ${pod}`} onClose={onClose}>
      <div className="pj-head"><h2>Open a port of <span className="mono">{pod}</span></h2><Button sm onClick={onClose}>Close</Button></div>
      {out ? (
        <div className="ap-form">
          <p role="status">The port is ready. Follow the link to open it in a new tab: the address works once, and the tab has the pod’s page until {clock(out.expires_at)}.</p>
          {out.url && <p><a className="btn btn-primary" href={out.url} target="_blank" rel="noopener noreferrer">Open port {port} in a new tab</a></p>}
          <p className="faint small">The server checks your access again while it is open, and closes the port when you lose it. Who opened it and why is in the audit log.</p>
        </div>
      ) : (
        <form className="ap-form" onSubmit={go}>
          <p className="faint small">{environment}{access.production ? " is a production environment, so this needs a grant that names it and a reason, which is kept in the audit log." : ""}</p>
          <label className="field"><span>Port in the pod</span>
            <input type="number" min={1} max={65535} required value={port} onChange={(e) => setPort(e.target.value)} list="ap-ports" />
            <datalist id="ap-ports">{ports.map((p) => <option key={p} value={p.replace(/\D.*$/, "")} />)}</datalist>
          </label>
          {access.reason_needed && <label className="field"><span>Why do you need it?</span><input value={reason} required onChange={(e) => setReason(e.target.value)} /></label>}
          <p className="faint small">It closes by itself after the window the administrator set, carries a bounded amount, and is not recorded (it is an HTTP page, not a shell).</p>
          <ErrorBox error={error} />
          <div><Button kind="pri" type="submit" disabled={busy}>{busy ? "Opening…" : "Open the port"}</Button></div>
        </form>
      )}
    </Dialog>
  );
}
