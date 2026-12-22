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

function needsStepUp(err: unknown): err is ApiError {
  return err instanceof ApiError && err.code === "step_up_required";
}

/** The server's words for a change that a provider's word does not open say that it is "not enough", or to add a passkey first. */
const passkeyOnly = (refusal: ApiError): string | null =>
  refusal.detail !== null && /not enough|add (one|a passkey) first/i.test(refusal.detail) ? refusal.detail : null;

const sessionOf: Readonly<Record<Who, SessionStore<unknown>>> = { operator: operatorSession, member: memberSession };

/** asSession sends a request with the session of who, operator or person, with the three answers handled as for every call:
 * a passkey asked for and the request sent once more, a refused read that ends the session, and a refused change said to be
 * refused from this address while the session is still good. attempt sends the request and throws its refusal as an ApiError. */
export async function asSession<T>(
  who: Who,
  read: boolean,
  attempt: () => Promise<T>,
  signal?: AbortSignal,
): Promise<T> {
  const session = sessionOf[who];
  try {
    try {
      return await attempt();
    } catch (err) {
      if (!needsStepUp(err)) {
        throw err;
      }
      await askStepUp(signal, who, passkeyOnly(err));
      return await attempt();
    }
  } catch (err) {
    if (!refusedSession(err)) {
      throw err;
    }
    if (read) {
      session.ended();
      throw err;
    }
    const now = await session.read(signal);
    throw now.state === "signed-in" ? new RefusedHere() : err;
  }
}

function callAs<K extends CallableId>(
  who: Who,
  id: K,
  input: Input<K>,
  signal?: AbortSignal,
): Promise<Answer<Operations[K]["result"]>> {
  return asSession(who, operations[id].method === "GET", () => call(id, input, signal), signal);
}

/** operatorCall sends an operation as the signed-in operator. */
export function operatorCall<K extends CallableId>(
  id: K,
  input: Input<K>,
  signal?: AbortSignal,
): Promise<Answer<Operations[K]["result"]>> {
  return callAs("operator", id, input, signal);
}

/** memberCall sends an operation as the person signed in to an Organization. */
export function memberCall<K extends CallableId>(
  id: K,
  input: Input<K>,
  signal?: AbortSignal,
): Promise<Answer<Operations[K]["result"]>> {
  return callAs("member", id, input, signal);
}
