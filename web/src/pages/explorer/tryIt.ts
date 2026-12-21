// Try it: the explorer sends an operation with the session of this browser, the operator's or a person's, under the same rules as
// every call of the application (asSession): a passkey asked for when the server asks, an ended session noticed, a change refused
// from this address said so. It keeps the server's whole answer to show, whatever it was.
import { asSession } from "../../access/operatorCall.ts";
import { addressOf, callable, type Exchange, exchange } from "../../api/http.ts";
import type { Operation } from "./reference.ts";
import { type Built, fitsTemplate, isChange, whyNot } from "./request.ts";

/** What a try gave: the last answer of the server, if it answered, and why the try did not succeed, if it did not. */
export type Outcome = { readonly exchange: Exchange | null; readonly error: unknown };

/** tryIt sends the request the form built, the one the question before a change showed. A refusal, a passkey check that was
 * closed and a request the server did not answer are outcomes to show; only the page's own stop is thrown, and a request that is
 * not what was shown, or not this operation, throws before anything is sent. */
export async function tryIt(op: Operation, built: Built, signal: AbortSignal): Promise<Outcome> {
  const id = op.id;
  if (whyNot(op) !== null || !callable(id)) {
    throw new Error(`the explorer does not send ${id}`);
  }
  if (Object.keys(built.errors).length > 0) {
    throw new Error(`the request for ${id} cannot be sent as it is filled in`);
  }
  const input = built.input;
  // A value the address cannot be made from (an empty one, "." or "..") is not the address of the operation either.
  const made = (() => {
    try {
      return addressOf(id, input);
    } catch {
      return null;
    }
  })();
  if (built.method !== op.method || built.address !== made || !fitsTemplate(op.path, built.address)) {
    throw new Error(`${built.method} ${built.address} is not the address of ${id}`);
  }
  let last: Exchange | null = null;
  const attempt = async () => {
    last = await exchange(id, input, signal);
    if (last.problem !== null) {
      throw last.problem;
    }
  };
  try {
    if (op.sender === "operator" || op.sender === "member") {
      await asSession(op.sender, !isChange(op), attempt, signal);
    } else {
      await attempt();
    }
    return { exchange: last, error: null };
  } catch (err) {
    if (signal.aborted) {
      throw err;
    }
    return { exchange: last, error: err };
  }
}
