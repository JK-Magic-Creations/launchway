// The passkey ceremonies of the operator and of a person, built on the ones of any account in web/src/webauthn/ceremony.ts: which
// operations start and finish each, and with which credentials.
import { call } from "../api/http.ts";
import { assertWith, registerWith, type Step } from "../webauthn/ceremony.ts";
import { csrf, memberCall, operatorCall } from "./operatorCall.ts";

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

/** acceptInvitation registers the passkey of the person who accepts an invitation, as its link carries it after #, and signs
 * them in as the member it makes. The invitation is sent once, in the body, and kept nowhere. */
export function acceptInvitation(invitation: string, step: (s: Step) => void, signal?: AbortSignal): Promise<void> {
  return registerWith(
    async () => ({ options: (await call("startInvitation", { body: { invitation } }, signal)).data, state: null }),
    async (credential) => {
      await call("finishInvitation", { body: { credential } }, signal);
    },
    step,
    signal,
  );
}

/** acceptWithPasskey accepts an invitation with a passkey the person has already, as from another Organization here, and signs them in as
 * the member it makes. */
export function acceptWithPasskey(invitation: string, step: (s: Step) => void, signal?: AbortSignal): Promise<void> {
  return assertWith(
    async () => ({
      options: (await call("startInvitationWithPasskey", { body: { invitation } }, signal)).data,
      state: null,
    }),
    async (credential) => {
      await call("finishInvitationWithPasskey", { body: { credential } }, signal);
    },
    step,
    signal,
  );
}

/** signInMember signs a person in to the Organization with the slug, with a passkey the browser lets them pick. */
export function signInMember(organization: string, step: (s: Step) => void, signal?: AbortSignal): Promise<void> {
  return assertWith(
    async () => ({ options: (await call("startMemberSignIn", { body: { organization } }, signal)).data, state: null }),
    async (credential) => {
      await call("finishMemberSignIn", { body: { credential } }, signal);
    },
    step,
    signal,
  );
}

/** recoverMember registers a person's new passkey with a recovery code the host printed for their member; every passkey and
 * session they had ends. The code is sent once and kept nowhere. */
export function recoverMember(code: string, step: (s: Step) => void, signal?: AbortSignal): Promise<void> {
  return registerWith(
    async () => ({ options: (await call("startMemberRecovery", { body: { code } }, signal)).data, state: null }),
    async (credential) => {
      await call("finishMemberRecovery", { body: { credential } }, signal);
    },
    step,
    signal,
  );
}

/** stepUpMember proves again, with a passkey, that the signed-in person is at the browser. */
export function stepUpMember(step: (s: Step) => void, signal?: AbortSignal): Promise<void> {
  return assertWith(
    async () => {
      const { data } = await memberCall("startMemberStepUp", { headers: csrf, body: {} }, signal);
      return { options: data.options, state: data.ceremony };
    },
    async (credential, ceremony) => {
      await memberCall("finishMemberStepUp", { headers: csrf, body: { ceremony, credential } }, signal);
    },
    step,
    signal,
  );
}

/** addMemberPasskey registers another passkey for the signed-in person. */
export function addMemberPasskey(step: (s: Step) => void, signal?: AbortSignal): Promise<void> {
  return registerWith(
    async () => {
      const { data } = await memberCall("startMemberPasskey", { headers: csrf, body: {} }, signal);
      return { options: data.options, state: data.ceremony };
    },
    async (credential, ceremony) => {
      await memberCall("finishMemberPasskey", { headers: csrf, body: { ceremony, credential } }, signal);
    },
    step,
    signal,
  );
}
