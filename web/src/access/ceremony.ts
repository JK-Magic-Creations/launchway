// A passkey ceremony is three steps: the server starts it and sends options, the browser's authenticator answers, the server
// finishes it. registerWith and assertWith run those steps for any kind of account and report each step as it begins, so a page
// can say what is happening; which operations start and finish is the caller's. The operator's ceremonies follow; another kind
// of account adds its own beside them.
import type { Schemas } from "../api/contract.gen.ts";
import { call } from "../api/http.ts";
import { type Assertion, assert, type Registration, register } from "../webauthn/passkeys.ts";
import { csrf, operatorCall } from "./operatorCall.ts";

/** The step a ceremony is at: the server is starting it, the authenticator is asked, or the server is finishing it. */
export type Step = "starting" | "waiting" | "finishing";

type Started<O, S> = { readonly options: O; readonly state: S };

/** registerWith runs a registration: start, the authenticator makes a passkey, finish. */
async function registerWith<S>(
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
async function assertWith<S>(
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

/** setUpOperator registers a passkey with a code the host printed: the first operator's, or a recovery. The code is sent once
 * and kept nowhere. */
export function setUpOperator(code: string, step: (s: Step) => void, signal?: AbortSignal): Promise<void> {
  return registerWith(
    async () => ({ options: (await call("startOperatorSetup", { body: { code } }, signal)).data, state: null }),
    async (credential) => {
      await call("finishOperatorSetup", { body: { credential } }, signal);
    },
    step,
    signal,
  );
}

/** signInOperator signs in with a passkey the browser lets the operator pick. */
export function signInOperator(step: (s: Step) => void, signal?: AbortSignal): Promise<void> {
  return assertWith(
    async () => ({ options: (await call("startOperatorSignIn", { body: {} }, signal)).data, state: null }),
    async (credential) => {
      await call("finishOperatorSignIn", { body: { credential } }, signal);
    },
    step,
    signal,
  );
}

/** stepUpOperator proves again, with a passkey, that the signed-in operator is at the browser. */
export function stepUpOperator(step: (s: Step) => void, signal?: AbortSignal): Promise<void> {
  return assertWith(
    async () => {
      const { data } = await operatorCall("startOperatorStepUp", { headers: csrf, body: {} }, signal);
      return { options: data.options, state: data.ceremony };
    },
    async (credential, ceremony) => {
      await operatorCall("finishOperatorStepUp", { headers: csrf, body: { ceremony, credential } }, signal);
    },
    step,
    signal,
  );
}

/** addOperatorPasskey registers another passkey for the signed-in operator and returns its id. */
export async function addOperatorPasskey(step: (s: Step) => void, signal?: AbortSignal): Promise<string> {
  let added = "";
  await registerWith(
    async () => {
      const { data } = await operatorCall("startOperatorPasskey", { headers: csrf, body: {} }, signal);
      return { options: data.options, state: data.ceremony };
    },
    async (credential, ceremony) => {
      added = (await operatorCall("finishOperatorPasskey", { headers: csrf, body: { ceremony, credential } }, signal))
        .data.id;
    },
    step,
    signal,
  );
  return added;
}
