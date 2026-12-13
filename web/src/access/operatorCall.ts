// The calls of a signed-in operator. Each is the client's call, with two answers handled the same way everywhere: a session the
// server no longer accepts ends the page's session (the frame then sends the browser to sign in, and back afterwards), and an
// operation that needs a recent passkey asks for one and is sent once more.
import type { Operations } from "../api/contract.gen.ts";
import { type Answer, ApiError, type CallableId, call, type Input } from "../api/http.ts";
import { sessionEnded } from "./session.ts";
import { askStepUp } from "./stepUp.ts";

/** The header the server requires on a change sent with the session cookie, as the contract declares it. */
export const csrf = { "X-Launchway-CSRF": "1" } as const;

function refusedSession(err: unknown): boolean {
  return err instanceof ApiError && err.kind === "unauthenticated" && err.code !== "step_up_required";
}

function needsStepUp(err: unknown): boolean {
  return err instanceof ApiError && err.code === "step_up_required";
}

/** operatorCall sends an operation as the signed-in operator. */
export async function operatorCall<K extends CallableId>(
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
      await askStepUp(signal);
      return await call(id, input, signal);
    }
  } catch (err) {
    if (refusedSession(err)) {
      sessionEnded();
    }
    throw err;
  }
}
