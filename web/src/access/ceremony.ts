// The operator's passkey ceremonies, built on the ones of any account in web/src/webauthn/ceremony.ts: which operations start and
// finish each, and with which credentials.
import { call } from "../api/http.ts";
import { assertWith, registerWith, type Step } from "../webauthn/ceremony.ts";
import { csrf, operatorCall } from "./operatorCall.ts";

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
