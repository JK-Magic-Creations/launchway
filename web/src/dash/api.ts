import { call } from "../api";
import { organizeApi, type HomeAnswer } from "../organizeApi";
import type { Context } from "./contract";
import { toQuery } from "./context";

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

/** The server's Home answer for a context: needs, Flights in the air, finished Flights, Projects and the rows that need a look
 * that are not a Flight, all narrowed by the viewing on the server. */
export const home = (ctx: Context, background: boolean): Promise<HomeAnswer> => {
  const q = toQuery(ctx).toString();
  return once("home:" + q, () => organizeApi.home(q, background), background ? 500 : 3000);
};

/** A read several widgets may share: asked again for a live notice it shares only a call made a moment ago. */
export const shared = <T,>(key: string, ask: () => Promise<T>, background: boolean): Promise<T> => once(key, ask, background ? 500 : 3000);

/** A read of an endpoint that takes the context (see toQuery): shared by every widget that asks for the same thing. */
export const read = <T,>(path: string, ctx: Context, background: boolean, extra: Record<string, string | number | undefined> = {}): Promise<T> => {
  const url = `${path}?${toQuery(ctx, extra)}`;
  return shared(url, () => call<T>("GET", url, undefined, { background }), background);
};
