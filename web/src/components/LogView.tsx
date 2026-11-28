import { useEffect, useLayoutEffect, useRef, useState, type ReactNode } from "react";
import type { LogLine } from "../api";
import { useNow } from "../live";
import "../estimate.css";

// A small ANSI SGR renderer: colors, bright colors, bold, dim, underline.
const FG: Record<number, string> = {
  30: "a-k", 31: "a-r", 32: "a-g", 33: "a-y", 34: "a-b", 35: "a-m", 36: "a-c", 37: "a-w",
  90: "a-K", 91: "a-R", 92: "a-G", 93: "a-Y", 94: "a-B", 95: "a-M", 96: "a-C", 97: "a-W",
};

function renderAnsi(text: string): ReactNode {
  // eslint-disable-next-line no-control-regex
  const re = /\x1b\[([0-9;]*)m/g;
  if (!text.includes("\x1b[")) return text;
  const out: ReactNode[] = [];
  let last = 0;
  let cls: string[] = [];
  let m: RegExpExecArray | null;
  let i = 0;
  while ((m = re.exec(text))) {
    if (m.index > last) out.push(<span key={i++} className={cls.join(" ")}>{text.slice(last, m.index)}</span>);
    last = re.lastIndex;
    const codes = m[1] === "" ? [0] : m[1].split(";").map(Number);
    for (const c of codes) {
      if (c === 0) cls = [];
      else if (c === 1) cls = [...cls.filter((x) => x !== "a-bold"), "a-bold"];
      else if (c === 2) cls = [...cls, "a-dim"];
      else if (c === 4) cls = [...cls, "a-u"];
      else if (c === 39) cls = cls.filter((x) => !x.startsWith("a-") || x === "a-bold" || x === "a-dim" || x === "a-u");
      else if (FG[c]) cls = [...cls.filter((x) => !(x in INV)), FG[c]];
    }
  }
  if (last < text.length) out.push(<span key={i++} className={cls.join(" ")}>{text.slice(last)}</span>);
  return out;
}
const INV: Record<string, true> = Object.fromEntries(Object.values(FG).map((v) => [v, true]));

// How many lines are drawn at once: the newest ones. Earlier lines are one click away, in steps, so a log of
// hundreds of thousands of lines stays fast to scroll and to update.
const WINDOW = 1500;
const STEP = 3000;
// A step that has printed nothing for this long is said to be quiet, so silence is visibly silence.
const QUIET_MS = 10_000;

/** The lines the address names: #L120 is one line, #L120-L140 a range. A link to a log line opens the same lines highlighted. */
function lineRange(hash: string): [number, number] | null {
  const m = /^#L(\d+)(?:-L?(\d+))?$/.exec(hash);
  if (!m) return null;
  const a = Number(m[1]), b = m[2] ? Number(m[2]) : a;
  return [Math.min(a, b), Math.max(a, b)];
}

/** LogView shows a step's output. New lines are appended without drawing the rest again; the view follows
 * the end until the person scrolls up (then it stays put and offers "Jump to latest"). While the step runs it
 * says "live" and when it last printed. Screen readers get a summary every ten seconds, not each line. */
export function LogView({ lines, live, empty, dropped = 0, now: nowProp, toolbar }: { lines: LogLine[]; live: boolean; empty: string; dropped?: number; now?: number; toolbar?: boolean }) {
  const [ts, setTs] = useState(false);
  const [wrap, setWrap] = useState(false);
  const [raw, setRaw] = useState(false);
  const [find, setFind] = useState("");
  const [closed, setClosed] = useState<Set<number>>(() => new Set());
  const [hitAt, setHitAt] = useState(0);
  const box = useRef<HTMLDivElement>(null);
  const [follow, setFollow] = useState(true);
  const [window_, setWindow] = useState(WINDOW);
  const clock = useNow(1000, live && nowProp === undefined);
  const now = nowProp ?? clock;
  const [spoken, setSpoken] = useState("");
  const [hash, setHash] = useState(() => location.hash);
  const range = lineRange(hash);
  useEffect(() => {
    const on = () => setHash(location.hash);
    window.addEventListener("hashchange", on);
    return () => window.removeEventListener("hashchange", on);
  }, []);
  // A linked line is scrolled into view and the log stops following the end.
  useEffect(() => {
    if (!range) return;
    box.current?.querySelector(`[data-seq="${range[0]}"]`)?.scrollIntoView?.({ block: "center" });
     
  }, [hash, lines.length > 0]); // eslint-disable-line react-hooks/exhaustive-deps
  // Choosing a line number links to it; with Shift it extends the range from the line before.
  const pick = (e: React.MouseEvent, seq: number) => {
    e.preventDefault();
    const from = e.shiftKey && range ? range[0] : seq;
    const next = from === seq ? `#L${seq}` : `#L${Math.min(from, seq)}-L${Math.max(from, seq)}`;
    history.replaceState(null, "", location.pathname + location.search + next);
    setHash(next);
  };

  useLayoutEffect(() => {
    if (follow && !range && box.current) box.current.scrollTop = box.current.scrollHeight;
  }, [lines, follow, range]);

  useEffect(() => { setFollow(true); setWindow(WINDOW); }, [empty]);

  // A summary for assistive technology, at most every ten seconds.
  const count = useRef(0);
  useEffect(() => { count.current = lines.length; });
  useEffect(() => {
    if (!live) return;
    const say = () => setSpoken(`Live. ${count.current.toLocaleString()} lines so far.`);
    say();
    const t = setInterval(say, 10_000);
    return () => clearInterval(t);
  }, [live]);

  const onScroll = () => {
    const el = box.current;
    if (!el) return;
    setFollow(el.scrollHeight - el.scrollTop - el.clientHeight < 24);
  };

  // A linked line older than the lines drawn widens the window to take it in.
  const linkedAt = range ? lines.findIndex((l) => l.seq >= range[0]) : -1;
  const drawn = Math.max(window_, linkedAt >= 0 ? lines.length - linkedAt + 40 : 0);
  const hidden = Math.max(0, lines.length - drawn);
  const shown = hidden ? lines.slice(hidden) : lines;
  const lastAt = lines.length ? lines[lines.length - 1].at : 0;
  const quiet = live && lastAt > 0 && now - lastAt > QUIET_MS;
  const silence = lastAt > 0 ? Math.max(0, Math.floor((now - lastAt) / 1000)) : 0;

  const needle = find.trim().toLowerCase();
  const hits = needle ? lines.filter((l) => l.text.toLowerCase().includes(needle)).map((l) => l.seq) : [];
  const hitSet = new Set(hits);
  const jump = (to: number) => {
    if (!hits.length) return;
    const i = (to + hits.length) % hits.length;
    setHitAt(i); setFollow(false);
    const at = lines.findIndex((l) => l.seq === hits[i]);
    setWindow((w) => Math.max(w, lines.length - at + 40)); // a match above the lines drawn brings them in
    window.setTimeout(() => box.current?.querySelector(`[data-seq="${hits[i]}"]`)?.scrollIntoView?.({ block: "center" }), 30);
  };
  // A folded group (::group:: ... ::endgroup::) hides the lines inside it until it is opened.
  const view: { l: LogLine; head: boolean; hidden: boolean }[] = [];
  let open = -1;
  for (const l of shown) {
    const head = !raw && l.text.startsWith("::group::");
    const end = !raw && l.text.startsWith("::endgroup::");
    if (end) { open = -1; continue; }
    view.push({ l, head, hidden: open >= 0 && closed.has(open) });
    if (head) open = l.seq;
  }
  const flip = (seq: number) => setClosed((c) => { const n = new Set(c); if (n.has(seq)) n.delete(seq); else n.add(seq); return n; });
  const when = (at: number) => new Date(at).toLocaleTimeString([], { hour12: false });
  return (
    <div className="logwrap">
      {toolbar && (
        <div className="logbar" role="toolbar" aria-label="Log tools">
          <input type="search" aria-label="Find in the lines loaded" placeholder="Find in the lines loaded" value={find} onChange={(e) => { setFind(e.target.value); setHitAt(0); }}
            onKeyDown={(e) => { if (e.key === "Enter") jump(hitAt + (e.shiftKey ? -1 : 1)); }} />
          {needle && <><span className="faint small" role="status">{hits.length} {hits.length === 1 ? "match" : "matches"} in the lines loaded</span>
            <button type="button" className="btn btn-sm" onClick={() => jump(hitAt - 1)} disabled={!hits.length}>Previous</button>
            <button type="button" className="btn btn-sm" onClick={() => jump(hitAt + 1)} disabled={!hits.length}>Next</button></>}
          <button type="button" className="btn btn-sm" aria-pressed={ts} onClick={() => setTs(!ts)}>Timestamps</button>
          <button type="button" className="btn btn-sm" aria-pressed={wrap} onClick={() => setWrap(!wrap)}>Wrap</button>
          <button type="button" className="btn btn-sm" aria-pressed={follow} onClick={() => setFollow(!follow)}>Follow</button>
          <button type="button" className="btn btn-sm" aria-pressed={raw} onClick={() => setRaw(!raw)}>Raw</button>
          <button type="button" className="btn btn-sm" disabled={!range} title={range ? "Copy the address of the chosen line" : "Choose a line number first"}
            onClick={() => { void navigator.clipboard?.writeText(location.origin + location.pathname + location.search + hash).catch(() => undefined); }}>Copy link to line</button>
        </div>
      )}
      <div className={"log" + (wrap ? " wrap" : "")} ref={box} onScroll={onScroll} role="log" aria-live="off" aria-label="Output">
        {dropped > 0 && (
          <p className="log-note">{dropped.toLocaleString()} earlier lines are not kept in this view to keep the page fast; all of them are in the full log, which the API and the command line serve.</p>
        )}
        {hidden > 0 && (
          <button type="button" className="log-more" onClick={() => setWindow((w) => w + STEP)}>
            Show {Math.min(hidden, STEP).toLocaleString()} earlier lines ({hidden.toLocaleString()} not drawn)
          </button>
        )}
        {shown.length === 0 && <div className="log-empty">{empty}</div>}
        {view.filter((v) => !v.hidden).map(({ l, head }) => (
          <div key={l.seq} data-seq={l.seq} id={`L${l.seq}`} className={`ll ll-${l.stream}` + (range && l.seq >= range[0] && l.seq <= range[1] ? " ll-linked" : "") + (hitSet.has(l.seq) ? " ll-hit" : "")}>
            <a className="ln" tabIndex={-1} href={`#L${l.seq}`} onClick={(e) => pick(e, l.seq)} aria-label={`Link to line ${l.seq}`}>{l.seq}</a>
            {head && <button type="button" className="fold" aria-expanded={!closed.has(l.seq)} aria-label={`${closed.has(l.seq) ? "Open" : "Fold"} ${l.text.slice(9)}`} onClick={() => flip(l.seq)}>{closed.has(l.seq) ? "▸" : "▾"}</button>}
            {ts && <span className="lts">{when(l.at)}</span>}
            <span className="lt">{raw ? l.text.replace(/\x1b\[[0-9;]*m/g, "") /* eslint-disable-line no-control-regex */ : head ? l.text.slice(9) : renderAnsi(l.text)}</span>
          </div>
        ))}
        {live && (
          <div className={"log-status" + (quiet ? " quiet" : "")}>
            <span className="dot" aria-hidden="true" />
            <span>{quiet ? "live, but quiet" : "live"}</span>
            {lastAt > 0 && <span>{silence < 2 ? "last output just now" : `last output ${silence < 60 ? `${silence}s` : `${Math.floor(silence / 60)}m ${silence % 60}s`} ago`}</span>}
            {!follow && <span className="log-paused">paused while you read; new lines keep arriving</span>}
          </div>
        )}
      </div>
      <p className="visually-hidden" role="status">{live ? spoken : ""}</p>
      {!follow && lines.length > 0 && (
        <button type="button" className="log-follow" onClick={() => setFollow(true)}>Jump to latest ↓</button>
      )}
    </div>
  );
}
