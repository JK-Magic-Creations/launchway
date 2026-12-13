// The operator's session as this page knows it (sessionStore.ts): the answer of getOperatorMe, kept in memory only.
import type { Schemas } from "../api/contract.gen.ts";
import { call } from "../api/http.ts";
import { type Session as AnySession, sessionStore } from "./sessionStore.ts";

/** The operator's session as the server last answered. */
export type Session = AnySession<Schemas["Me"]>;

/** The operator's session. */
export const operatorSession = sessionStore(
  async (signal?: AbortSignal) => (await call("getOperatorMe", {}, signal)).data,
  "launchway.session",
  (me) => me.operator,
);

/** useSession follows the operator's session. */
export const useSession = operatorSession.useSession;
/** readSession asks the server who the operator is. */
export const readSession = operatorSession.read;
/** watchSession rechecks the operator's session when it may have changed elsewhere; it returns what stops the watch. */
export const watchSession = operatorSession.watch;
/** forgetSession forgets what was known of the operator's session. */
export const forgetSession = operatorSession.forget;
