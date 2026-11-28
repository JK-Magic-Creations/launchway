// The terminal emulator itself. This is the only file that imports xterm.js (about 300 kB), and it is loaded only when a session opens,
// so nothing of it is in the first load or in the page that offers the button.
import { FitAddon } from "@xterm/addon-fit";
import { Terminal } from "@xterm/xterm";
import "@xterm/xterm/css/xterm.css";
import { useEffect, useLayoutEffect, useRef } from "react";

export interface TermHandle { write: (data: Uint8Array | string) => void; focus: () => void }

const css = (name: string, fallback: string) => {
  try { return getComputedStyle(document.documentElement).getPropertyValue(name).trim() || fallback; } catch { return fallback; }
};

/** A terminal that reports what is typed and its size, and takes bytes to show. Nothing is typed into it when readOnly. */
export default function XTerm({ readOnly, label, onData, onResize, onReady }: {
  readOnly: boolean; label: string; onData: (s: string) => void; onResize: (cols: number, rows: number) => void; onReady: (h: TermHandle) => void;
}) {
  const box = useRef<HTMLDivElement>(null);
  const cb = useRef({ onData, onResize, onReady });
  useLayoutEffect(() => { cb.current = { onData, onResize, onReady }; });
  useEffect(() => {
    const el = box.current;
    if (!el) return;
    const term = new Terminal({
      // A program in the pod may write a link (OSC 8). Nothing it writes is ever followed: no link handler acts, and no link add-on is loaded.
      linkHandler: { activate: () => undefined, allowNonHttpProtocols: false },
      cursorBlink: !readOnly, disableStdin: readOnly, scrollback: 3000, fontSize: 14, screenReaderMode: true,
      fontFamily: css("--mono", "ui-monospace, SFMono-Regular, Menlo, Consolas, monospace"),
      theme: { background: css("--sheet", "#111418"), foreground: css("--text", "#e8eaed") },
    });
    const fit = new FitAddon();
    term.loadAddon(fit);
    term.open(el);
    const refit = () => { try { fit.fit(); } catch { /* not laid out yet */ } };
    refit();
    const d1 = term.onData((s) => cb.current.onData(s));
    const d2 = term.onResize((e) => cb.current.onResize(e.cols, e.rows));
    const obs = typeof ResizeObserver === "undefined" ? null : new ResizeObserver(refit);
    obs?.observe(el);
    cb.current.onReady({ write: (data) => term.write(data), focus: () => term.focus() });
    cb.current.onResize(term.cols, term.rows);
    if (!readOnly) term.focus();
    return () => { obs?.disconnect(); d1.dispose(); d2.dispose(); term.dispose(); };
  }, [readOnly]);
  return <div className="ap-term" role="group" aria-label={label} ref={box} />;
}
