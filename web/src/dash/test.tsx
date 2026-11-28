import { me } from "../test/fixtures";
import type { Context } from "./contract";

/** A context for a test: Home, everything the person can see, thirty days. */
export const ctxFor = (over: Partial<Context> = {}): Context => ({ level: "home", viewing: "all", period: 30, viewer: me({ admin: true }), now: 100_000, ...over });
