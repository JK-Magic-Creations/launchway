import { useEffect, useRef, useSyncExternalStore } from "react";

// The live channel of Home: small change notices from GET /api/v1/stream?notices=1. One connection serves every widget
// on the page. A notice says that something changed (a Flight, a Clearance, a Launch), and each widget fetches again only
// if it reads that kind of thing. When the channel cannot be had (an old server, a proxy that cuts it, too many open
// tabs) the state is "down" and callers read now and then instead, as they did before.

export type Topic = "run" | "clearance" | "launch";
export interface Notice { topic: Topic; run_id: string; project: string; state?: string; waiting?: number }
export type LiveState = "connecting" | "live" | "down";

const URL_NOTICES = "/api/v1/stream?notices=1";
const FAILS_BEFORE_DOWN = 3;
const BACKOFF = [1000, 2000, 5000, 10000, 30000];

type Source = { addEventListener: (t: string, f: (e: MessageEvent) => void) => void; close: () => void; onopen: (() => void) | null; onerror: (() => void) | null };

const listeners = new Set<(n: Notice) => void>();
const stateListeners = new Set<() => void>();
const opens = new Set<() => void>();
let state: LiveState = "connecting";
let source: Source | null = null;
let timer: number | undefined;
let fails = 0;
// Tests replace how a connection is made.
let make: (url: string) => Source | null = (url) => (typeof EventSource === "undefined" ? null : (new EventSource(url) as unknown as Source));

function setState(s: LiveState) {
  if (s === state) return;
  state = s;
  stateListeners.forEach((f) => f());
}

function connect() {
  window.clearTimeout(timer);
  const es = make(URL_NOTICES);
  if (!es) { setState("down"); return; }
  source = es;
  es.onopen = () => {
    fails = 0;
    setState("live");
    opens.forEach((f) => f()); // whatever changed while there was no channel
  };
  es.addEventListener("notice", (e) => {
    try { const n = JSON.parse(e.data) as Notice; listeners.forEach((f) => f(n)); } catch { /* malformed: ignored */ }
  });
  es.onerror = () => {
    // The browser would retry a dropped channel by itself, but not one the server refused (too many open): this does both, slowly.
    es.close();
    if (source === es) source = null;
    fails++;
    if (fails >= FAILS_BEFORE_DOWN) setState("down");
    if (listeners.size > 0) timer = window.setTimeout(connect, BACKOFF[Math.min(fails - 1, BACKOFF.length - 1)] + Math.random() * 500);
  };
}

function acquire() {
  if (!source && timer === undefined && state !== "live") { fails = 0; setState("connecting"); connect(); }
}
function release() {
  if (listeners.size > 0 || opens.size > 0) return;
  window.clearTimeout(timer); timer = undefined;
  source?.close(); source = null;
  fails = 0; state = "connecting";
}

/** Calls fn for each notice, until the returned function is called. */
export function onNotice(fn: (n: Notice) => void, onOpen?: () => void): () => void {
  listeners.add(fn);
  if (onOpen) opens.add(onOpen);
  acquire();
  return () => { listeners.delete(fn); if (onOpen) opens.delete(onOpen); release(); };
}

export function useLiveState(): LiveState {
  return useSyncExternalStore((f) => { stateListeners.add(f); return () => { stateListeners.delete(f); }; }, () => state, () => "down" as LiveState);
}

/** Runs `reload` when a notice of one of the topics arrives (several together run it once), and when the channel opens. */
export function useNotices(topics: Topic[], reload: () => void): LiveState {
  const live = useLiveState();
  const ref = useRef(reload);
  useEffect(() => { ref.current = reload; });
  const key = topics.join(",");
  useEffect(() => {
    if (!key) return;
    let t: number | undefined;
    const run = () => { window.clearTimeout(t); t = window.setTimeout(() => ref.current(), 250); };
    let seen = false; // the first opening is the page's own first read
    const off = onNotice((n) => { if (key.split(",").includes(n.topic)) run(); }, () => { if (seen) run(); seen = true; });
    return () => { window.clearTimeout(t); off(); };
  }, [key]);
  return live;
}

/** Keeps something up to date: fetches again when a notice of the topics arrives, and, only while the live channel is not
 * to be had, every `every` ms. */
export function useLivePoll(topics: Topic[], reload: () => void, every: number): LiveState {
  const live = useNotices(topics, reload);
  const ref = useRef(reload);
  useEffect(() => { ref.current = reload; });
  useEffect(() => {
    if (live !== "down" || topics.length === 0) return;
    const t = window.setInterval(() => ref.current(), every);
    return () => window.clearInterval(t);
  }, [live, every, topics.length]);
  return live;
}

/** For tests: replace how a connection is made, and forget what is open. */
export function resetLiveForTests(m?: (url: string) => Source | null) {
  window.clearTimeout(timer); timer = undefined; source?.close(); source = null;
  listeners.clear(); opens.clear(); fails = 0; state = "connecting";
  make = m ?? ((url) => (typeof EventSource === "undefined" ? null : (new EventSource(url) as unknown as Source)));
}
