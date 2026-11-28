import { lazy, Suspense, useCallback, useEffect, useRef, useState } from "react";
import { accessApi, b64, minutes, unb64, type AccessView, type OutFrame, type SessionOut } from "../../accessApi";
import { ErrorBox } from "../../components/ui";
import { Dialog } from "../../kit/Dialog";
import { Button } from "../../kit/layout";
import { DivLoading } from "../../kit/bits";
import { useNow } from "../../live";
import type { LNode } from "../../launchApi";
import type { TermHandle } from "./XTerm";

// xterm.js comes in its own chunk, when a session has opened.
const XTerm = lazy(() => import("./XTerm"));

type Mode = "shell" | "debug";

/** Opens a terminal in a pod. It asks the little the server needs (which container, why on production, a debug image), says what is
 * kept and for how long it lasts, and then shows the session. Closing the dialog ends the session. */
export default function TerminalDialog({ run, dep, pod, access, environment, onClose }: { run: string; dep: string; pod: LNode; access: AccessView; environment: string; onClose: () => void }) {
  const containers = (pod.containers ?? []).filter((c) => !c.init);
  const [container, setContainer] = useState(containers[0]?.name ?? "");
  const [mode, setMode] = useState<Mode>("shell");
  const [image, setImage] = useState("");
  const [reason, setReason] = useState("");
  const [watch, setWatch] = useState(false);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<unknown>(null);
  const [session, setSession] = useState<SessionOut | null>(null);
  const readOnly = mode === "shell" && (!!access.shell_read_only || watch);
  const needReason = access.reason_needed;
  const open = async (e: React.FormEvent) => {
    e.preventDefault();
    setBusy(true); setError(null);
    try {
      const out = await accessApi.open(run, dep, {
        kind: mode === "debug" ? "debug" : "exec", pod: pod.name, container: container || undefined, tty: true, cols: 80, rows: 24,
        reason: reason.trim() || undefined, read_only: mode === "shell" ? readOnly || undefined : undefined, image: mode === "debug" ? image.trim() : undefined,
      });
      setSession(out);
    } catch (err) { setError(err); setBusy(false); }
  };
  return (
    <Dialog label={`Terminal in ${pod.name}`} onClose={onClose} className="ap-modal">
      <div className="pj-head"><h2>Terminal in <span className="mono">{pod.name}</span></h2><Button sm onClick={onClose}>{session ? "End the session" : "Cancel"}</Button></div>
      {!session ? (
        <form className="ap-form" onSubmit={open}>
          <p className="faint small">{environment}{access.production ? " is a production environment, so this needs a grant that names it and a reason, which is kept in the audit log." : ""}</p>
          {containers.length > 1 && (
            <label className="field"><span>Container</span><select value={container} onChange={(e) => setContainer(e.target.value)}>{containers.map((c) => <option key={c.name} value={c.name}>{c.name}</option>)}</select></label>
          )}
          {access.debug && (
            <fieldset className="field"><legend>What to open</legend>
              <label><input type="radio" name="mode" checked={mode === "shell"} onChange={() => setMode("shell")} /> A shell in the container</label>{" "}
              <label><input type="radio" name="mode" checked={mode === "debug"} onChange={() => { setMode("debug"); setWatch(false); }} /> A debug container next to it (for an image with no shell)</label>
            </fieldset>
          )}
          {mode === "debug" && <label className="field"><span>Debug image</span><input value={image} required onChange={(e) => setImage(e.target.value)} placeholder="registry.example.com/tools@sha256:…" /></label>}
          {needReason && <label className="field"><span>Why do you need it?</span><input value={reason} required onChange={(e) => setReason(e.target.value)} placeholder="for example: checking the stuck queue in incident 4821" /></label>}
          {mode === "shell" && access.shell_read_only
            ? <p className="faint small">Your grant lets you watch only: you will see the terminal and cannot type in it.</p>
            : mode === "shell" && <label><input type="checkbox" checked={watch} onChange={(e) => setWatch(e.target.checked)} /> Watch only: send nothing I type</label>}
          <p className="faint small" role="note">
            {access.record ? "This session is recorded: what the terminal shows (not what you type) is kept and an administrator can read it. " : ""}
            It ends after {minutes(access.idle_seconds)} without typing, or after {minutes(access.max_seconds)}. Who opened it, in which pod and why is in the audit log.
          </p>
          <ErrorBox error={error} />
          <div><Button kind="pri" type="submit" disabled={busy || (mode === "debug" && !image.trim())}>{busy ? "Opening…" : readOnly ? "Open to watch" : "Open the terminal"}</Button></div>
        </form>
      ) : (
        <Session session={session} readOnly={session.read_only} idle={access.idle_seconds} pod={pod.name} />
      )}
    </Dialog>
  );
}

/** One open session: the output arrives as server-sent frames, what is typed goes back in order, and the notice says what is kept and when it ends. */
export function Session({ session, readOnly, idle, pod }: { session: SessionOut; readOnly: boolean; idle: number; pod: string }) {
  const term = useRef<TermHandle | null>(null);
  const pending = useRef<Uint8Array[]>([]);
  const queue = useRef<Promise<unknown>>(Promise.resolve());
  const closed = useRef(false);
  const [state, setState] = useState<"connecting" | "live" | "ended">("connecting");
  const [why, setWhy] = useState("");
  const now = useNow(1000, true);
  const sid = session.id;
  const closing = useRef<number | undefined>(undefined);

  const show = useCallback((bytes: Uint8Array | string) => { if (term.current) term.current.write(bytes); else if (typeof bytes !== "string") pending.current.push(bytes); }, []);
  useEffect(() => {
    window.clearTimeout(closing.current); // a re-run of this effect (StrictMode) is not a person leaving
    const es = new EventSource(accessApi.streamUrl(sid));
    es.onopen = () => setState("live");
    es.addEventListener("frame", (e) => {
      try {
        const f = JSON.parse((e as MessageEvent).data) as OutFrame;
        if (f.o) show(unb64(f.o));
        if (f.e) show(`\r\n\x1b[2m${f.e}\x1b[0m\r\n`);
        if (f.x !== undefined) show(`\r\n\x1b[2mThe process ended with code ${f.x}.\x1b[0m\r\n`);
      } catch { /* a frame that cannot be read is dropped */ }
    });
    es.addEventListener("end", (e) => {
      closed.current = true; es.close(); setState("ended");
      try { setWhy((JSON.parse((e as MessageEvent).data) as { error?: string }).error ?? ""); } catch { /* no reason */ }
    });
    es.onerror = () => { if (!closed.current) { es.close(); closed.current = true; setState("ended"); setWhy("The connection to the server was lost."); } };
    return () => {
      closed.current = true; es.close();
      closing.current = window.setTimeout(() => { void accessApi.close(sid).catch(() => undefined); }, 250); // leaving ends the session
    };
  }, [sid, show]);

  const send = useCallback((frame: { i?: string; r?: [number, number] }) => {
    if (closed.current) return;
    queue.current = queue.current.then(() => accessApi.input(sid, frame)).catch(() => undefined);
  }, [sid]);
  const ready = useCallback((h: TermHandle) => { term.current = h; for (const b of pending.current.splice(0)) h.write(b); }, []);
  const left = Math.max(0, Math.round((session.expires_at - now) / 1000));
  return (
    <div className="ap-form">
      <p className="ap-term-bar" role="status">
        <b>{state === "live" ? "Connected" : state === "connecting" ? "Connecting…" : "Ended"}</b>
        {readOnly && <span className="chip">Watch only: nothing you type is sent</span>}
        {session.recorded && <span className="chip">Recorded</span>}
        <span className="faint small">{state === "ended" ? (why || "The session is over.") : `Ends in ${Math.floor(left / 60)}m ${String(left % 60).padStart(2, "0")}s at the latest, or after ${minutes(idle)} without typing.`}</span>
      </p>
      <Suspense fallback={<DivLoading>Loading the terminal…</DivLoading>}>
        <XTerm readOnly={readOnly} label={`Terminal in ${pod}`} onData={(s) => { if (!readOnly) send({ i: b64(s) }); }} onResize={(c, r) => send({ r: [c, r] })} onReady={ready} />
      </Suspense>
    </div>
  );
}
