import { useEffect, useRef, useState } from "react";

// The live channel of Home: small change notices from GET /api/v1/stream?notices=1, one connection for the whole page.
// A notice says that something changed (a Flight, a Clearance, a Launch); each reader fetches again only if it reads
// that kind of thing. When the channel cannot be had (an old server, a proxy that cuts it, too many open tabs) the
// state is "down" and readers read now and then instead, as they did before.

export type Topic = "run" | "clearance" | "launch";
export interface Notice { topic: Topic; run_id: string; project: string; state?: string; waiting?: number }
export type LiveState = "connecting" | "live" | "down";
type Src = { addEventListener: (t: string, f: (e: MessageEvent) => void) => void; close: () => void; onopen: (() => void) | null; onerror: (() => void) | null };

const subs = new Set<(n?: Notice) => void>(); // a notice, or undefined when the channel (re)opened or its state changed
let state: LiveState = "connecting";
let src: Src | null = null;
let timer: number | undefined;
let fails = 0;
let make: (url: string) => Src | null = (url) => (typeof EventSource === "undefined" ? null : (new EventSource(url) as unknown as Src));

const tell = (n?: Notice) => subs.forEach((f) => f(n));
const to = (s: LiveState) => { if (s !== state) { state = s; tell(); } };

function connect() {
  const es = make("/api/v1/stream?notices=1");
  if (!es) return to("down");
  src = es;
  es.onopen = () => { fails = 0; state = "live"; tell(); };
  es.addEventListener("notice", (e) => { try { tell(JSON.parse(e.data) as Notice); } catch { /* malformed: ignored */ } });
  es.onerror = () => {
    // The browser retries a dropped channel by itself but not one the server refused; this does both, slowly (1 s up to 30 s).
    es.close(); src = null;
    if (++fails >= 3) to("down");
    if (subs.size) timer = window.setTimeout(connect, Math.min(1000 * 2 ** (fails - 1), 30000) + Math.random() * 500);
  };
}

/** Keeps something up to date: fetches again when a notice of one of the topics arrives (several together, once) and when
 * the channel reopens after a break; every `every` ms only while the channel is not to be had. */
export function useLivePoll(topics: Topic[], reload: () => void, every: number): LiveState {
  const [live, setLive] = useState(state);
  const ref = useRef(reload);
  useEffect(() => { ref.current = reload; });
  const key = topics.join(",");
  useEffect(() => {
    if (!key) return;
    let t: number | undefined, first = state !== "live"; // a first opening is the page's own first read
    const f = (n?: Notice) => {
      setLive(state);
      if (n ? key.includes(n.topic) : state === "live" && !first) { window.clearTimeout(t); t = window.setTimeout(() => ref.current(), 250); }
      if (!n && state === "live") first = false;
    };
    subs.add(f);
    if (!src && timer === undefined && state !== "live") { fails = 0; to("connecting"); connect(); }
    return () => {
      window.clearTimeout(t); subs.delete(f);
      if (!subs.size) { window.clearTimeout(timer); timer = undefined; src?.close(); src = null; fails = 0; state = "connecting"; }
    };
  }, [key]);
  useEffect(() => {
    if (live !== "down" || !key) return;
    const t = window.setInterval(() => ref.current(), every);
    return () => window.clearInterval(t);
  }, [live, every, key]);
  return key ? live : "down";
}

/** For tests: forget what is open, and replace how a connection is made. */
export function resetLiveForTests(m?: (url: string) => Src | null) {
  window.clearTimeout(timer); timer = undefined; src?.close(); src = null; subs.clear(); fails = 0; state = "connecting";
  make = m ?? ((url) => (typeof EventSource === "undefined" ? null : (new EventSource(url) as unknown as Src)));
}
