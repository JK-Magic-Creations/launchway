import { useEffect, useState } from "react";
import { announce } from "../../kit/announce";
import { onLink } from "../../router";

// A small message at the foot of Home after a one-click action: what happened, a link to it, and, where an undo is safe,
// a button for it. It goes away by itself; the screen reader hears the same sentence.

export interface Toast { text: string; href?: string; undo?: { label: string; run: () => Promise<unknown> } }
let current: Toast | null = null;
const listeners = new Set<() => void>();

export function showToast(t: Toast): void {
  current = t;
  announce(t.text);
  listeners.forEach((f) => f());
}

export function Toasts() {
  const [toast, setToast] = useState<Toast | null>(current);
  const [failed, setFailed] = useState("");
  useEffect(() => {
    const f = () => { setToast(current); setFailed(""); };
    listeners.add(f);
    return () => { listeners.delete(f); };
  }, []);
  useEffect(() => {
    if (!toast) return;
    const t = window.setTimeout(() => { if (current === toast) { current = null; setToast(null); } }, 12000);
    return () => window.clearTimeout(t);
  }, [toast]);
  if (!toast) return null;
  const close = () => { current = null; setToast(null); };
  return (
    <div className="htoast" role="group" aria-label="Last action">
      <span>{toast.text}</span>
      {toast.href && <a href={toast.href} onClick={onLink}>Open</a>}
      {toast.undo && <button type="button" className="btn btn-sm" onClick={() => toast.undo!.run().then(() => { announce("Undone."); close(); }, () => setFailed("It could not be undone."))}>{toast.undo.label}</button>}
      {failed && <span role="alert">{failed}</span>}
      <button type="button" className="btn btn-sm" aria-label="Dismiss" onClick={close}>×</button>
    </div>
  );
}
