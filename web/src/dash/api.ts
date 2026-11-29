import { organizeApi, type HomeAnswer } from "../organizeApi";

// One read for several widgets: a second widget asking for the same thing within three seconds shares the first's call.
// An action that changes something forgets them, so the next read asks the server; whoever else shows the same data
// (the sentence under the title of Home) is told, and reads again.

const recent = new Map<string, { at: number; p: Promise<unknown> }>();
const told = new Set<() => void>();

/** A read that is repeated because something changed (a live notice, a poll) shares only a call made a moment ago by the others
 * reading for the same notice (`maxAge` 500 ms), never an older one, which may predate the change. */
export function once<T>(key: string, ask: () => Promise<T>, maxAge = 3000): Promise<T> {
  const hit = recent.get(key);
  if (hit && Date.now() - hit.at < maxAge) return hit.p as Promise<T>;
  const p = ask();
  recent.set(key, { at: Date.now(), p });
  p.catch(() => recent.delete(key));
  return p;
}

export function forget(): void { recent.clear(); told.forEach((f) => f()); }
/** Calls `f` whenever answers are forgotten. Returns the way to stop. */
export function whenForgotten(f: () => void): () => void { told.add(f); return () => { told.delete(f); }; }

/** The server's Home answer for a view: "mine" is the person's own work; "team" and "all" everything they can see. */
export const home = (view: "mine" | "all", background: boolean): Promise<HomeAnswer> => once("home:" + view, () => organizeApi.home(view, background), background ? 500 : 3000);

/** A read several widgets may share: asked again for a live notice it shares only a call made a moment ago. */
export const shared = <T,>(key: string, ask: () => Promise<T>, background: boolean): Promise<T> => once(key, ask, background ? 500 : 3000);
