import { useEffect, useRef, useState } from "react";

// The live channel of Home: small change notices from GET /api/v1/stream?notices=1, one connection for the whole page, kept
// in homeLiveCore.ts, which loads after the first screen so the first download does not grow. Until it has loaded a reader
// reads as it did before.

export type Topic = "run" | "clearance" | "launch";
export type LiveState = "connecting" | "live" | "down";

/** Keeps something up to date: fetches again when a notice of one of the topics arrives (several together, once) and when
 * the channel reopens after a break; every `every` ms only while the channel is not to be had. */
export function useLivePoll(topics: Topic[], reload: () => void, every: number): LiveState {
  const [live, setLive] = useState<LiveState>("connecting");
  const ref = useRef(reload);
  useEffect(() => { ref.current = reload; });
  const key = topics.join(",");
  useEffect(() => {
    if (!key) return;
    let off: (() => void) | undefined, dead = false;
    import("./homeLiveCore").then((m) => { if (!dead) off = m.watch(key, () => ref.current(), setLive); }, () => { if (!dead) setLive("down"); });
    return () => { dead = true; off?.(); };
  }, [key]);
  useEffect(() => {
    if (live !== "down" || !key) return;
    const t = window.setInterval(() => ref.current(), every);
    return () => window.clearInterval(t);
  }, [live, every, key]);
  return key ? live : "down";
}
