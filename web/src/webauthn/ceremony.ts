// A passkey ceremony is three steps: the server starts it and sends options, the browser's authenticator answers, the server
// finishes it. registerWith and assertWith run those steps for any kind of account and report each step as it begins, so a page
// can say what is happening. Which operations start and finish a ceremony, and as whom, is the caller's: the operator's
// ceremonies are in web/src/access/ceremony.ts, and another kind of account adds its own beside them.
import type { Schemas } from "../api/contract.gen.ts";
import { type Assertion, assert, type Registration, register } from "./passkeys.ts";

/** The step a ceremony is at: the server is starting it, the authenticator is asked, or the server is finishing it. */
export type Step = "starting" | "waiting" | "finishing";

/** What the start of a ceremony gives: the options for the browser, and what the finish needs to name the ceremony. */
type Started<O, S> = { readonly options: O; readonly state: S };

/** registerWith runs a registration: start, the authenticator makes a passkey, finish. */
export async function registerWith<S>(
  start: () => Promise<Started<Schemas["CreationOptions"], S>>,
  finish: (credential: Registration, state: S) => Promise<void>,
  step: (s: Step) => void,
  signal?: AbortSignal,
): Promise<void> {
  step("starting");
  const { options, state } = await start();
  step("waiting");
  const credential = await register(options, signal);
  step("finishing");
  await finish(credential, state);
}

/** assertWith runs an assertion: start, the authenticator answers with a passkey, finish. */
export async function assertWith<S>(
  start: () => Promise<Started<Schemas["RequestOptions"], S>>,
  finish: (credential: Assertion, state: S) => Promise<void>,
  step: (s: Step) => void,
  signal?: AbortSignal,
): Promise<void> {
  step("starting");
  const { options, state } = await start();
  step("waiting");
  const credential = await assert(options, signal);
  step("finishing");
  await finish(credential, state);
}
