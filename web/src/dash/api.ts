import { call } from "../api";
import { organizeApi, type HomeAnswer } from "../organizeApi";
import type { Context } from "./contract";
import { toQuery } from "./context";
import { once, shared } from "./once";
export { once, forget, whenForgotten, shared } from "./once";

// One read for several widgets: a second widget asking for the same thing within three seconds shares the first's call.
// An action that changes something forgets them, so the next read asks the server; whoever else shows the same data
// (the sentence under the title of Home) is told, and reads again.

/** The server's Home answer for a context: needs, Flights in the air, finished Flights, Projects and the rows that need a look
 * that are not a Flight, all narrowed by the viewing on the server. */
export const home = (ctx: Context, background: boolean): Promise<HomeAnswer> => {
  const q = toQuery(ctx).toString();
  return once("home:" + q, () => organizeApi.home(q, background), background ? 500 : 3000);
};

/** A read of an endpoint that takes the context (see toQuery): shared by every widget that asks for the same thing. */
export const read = <T,>(path: string, ctx: Context, background: boolean, extra: Record<string, string | number | undefined> = {}): Promise<T> => {
  const url = `${path}?${toQuery(ctx, extra)}`;
  return shared(url, () => call<T>("GET", url, undefined, { background }), background);
};

