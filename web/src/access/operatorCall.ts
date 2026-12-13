// The calls of a signed-in account: the operator's (operatorCall) and the person's in an Organization (memberCall). Each is the
// client's call, with three answers handled the same way everywhere. A read the server refuses means the session ended: the frame
// sends the browser to sign in, and back afterwards. A change the server refuses may instead have come from an address the server
// does not take changes from (it answers both the same way), so the session is asked again: still signed in means the change was
// refused from here, which is said, and the session stays. An operation that needs a recent passkey asks for one and is sent once
// more.
import { type Operations, operations } from "../api/contract.gen.ts";
import { type Answer, ApiError, type CallableId, call, type Input } from "../api/http.ts";
import type { Who } from "../app/define.ts";
import { memberSession } from "./memberSession.ts";
import { operatorSession } from "./session.ts";
import type { SessionStore } from "./sessionStore.ts";
import { askStepUp } from "./stepUp.ts";

/** RefusedHere is a change the server refused while the session is good: the page is open at an address other than the one
 * the installation takes changes from. */
export class RefusedHere extends Error {
  constructor() {
    super("the change was refused from this address");
    this.name = "RefusedHere";
  }
}

/** The header the server requires on a change sent with a session cookie, as the contract declares it. */
export const csrf = { "X-Launchway-CSRF": "1" } as const;

function refusedSession(err: unknown): boolean {
  return err instanceof ApiError && err.kind === "unauthenticated" && err.code !== "step_up_required";
}

function needsStepUp(err: unknown): boolean {
  return err instanceof ApiError && err.code === "step_up_required";
}

async function callAs<K extends CallableId>(
  who: Who,
  session: SessionStore<unknown>,
  id: K,
  input: Input<K>,
  signal?: AbortSignal,
): Promise<Answer<Operations[K]["result"]>> {
  try {
    try {
      return await call(id, input, signal);
    } catch (err) {
      if (!needsStepUp(err)) {
        throw err;
      }
      await askStepUp(signal, who);
      return await call(id, input, signal);
    }
  } catch (err) {
    if (!refusedSession(err)) {
      throw err;
    }
    if (operations[id].method === "GET") {
      session.ended();
      throw err;
    }
    const now = await session.read(signal);
    throw now.state === "signed-in" ? new RefusedHere() : err;
  }
}

/** operatorCall sends an operation as the signed-in operator. */
export function operatorCall<K extends CallableId>(
  id: K,
  input: Input<K>,
  signal?: AbortSignal,
): Promise<Answer<Operations[K]["result"]>> {
  return callAs("operator", operatorSession, id, input, signal);
}

/** memberCall sends an operation as the person signed in to an Organization. */
export function memberCall<K extends CallableId>(
  id: K,
  input: Input<K>,
  signal?: AbortSignal,
): Promise<Answer<Operations[K]["result"]>> {
  return callAs("member", memberSession, id, input, signal);
}
