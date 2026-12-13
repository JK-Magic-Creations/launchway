// What an account page does with passkeys and sessions, for each kind of account: the operator's, and a person's in an
// Organization. The pages are the same; only the operations differ.
import { addMemberPasskey, addOperatorPasskey } from "../../access/ceremony.ts";
import { csrf, memberCall, operatorCall } from "../../access/operatorCall.ts";
import type { Schemas } from "../../api/contract.gen.ts";
import { ApiError } from "../../api/http.ts";
import type { Step } from "../../webauthn/ceremony.ts";

export type Passkey = Schemas["PasskeyInfo"];
export type SessionRow = Schemas["SessionInfo"];

/** The operations behind an account's passkeys and sessions. */
export type AccountOps = {
  readonly passkeys: (signal: AbortSignal) => Promise<readonly Passkey[]>;
  /** add registers another passkey and returns its id when the server says it. */
  readonly add: (step: (s: Step) => void, signal: AbortSignal) => Promise<string | null>;
  readonly remove: (passkey: string, signal: AbortSignal) => Promise<void>;
  readonly sessions: (signal: AbortSignal) => Promise<readonly SessionRow[]>;
  /** end ends one session; one that had ended already counts as ended. */
  readonly end: (session: string, signal: AbortSignal) => Promise<void>;
};

async function endedAlready(work: Promise<unknown>): Promise<void> {
  try {
    await work;
  } catch (err) {
    if (!(err instanceof ApiError && err.kind === "not_found")) {
      throw err;
    }
  }
}

/** The operator's account. */
export const operatorAccount: AccountOps = {
  passkeys: async (signal) => (await operatorCall("listOperatorPasskeys", {}, signal)).data.passkeys,
  add: (step, signal) => addOperatorPasskey(step, signal),
  remove: async (passkey, signal) => {
    await operatorCall("removeOperatorPasskey", { path: { passkey }, headers: csrf }, signal);
  },
  sessions: async (signal) => (await operatorCall("listOperatorSessions", {}, signal)).data.sessions,
  end: (session, signal) =>
    endedAlready(operatorCall("revokeOperatorSession", { path: { session }, headers: csrf }, signal)),
};

/** The account of the person signed in to an Organization. */
export const memberAccount: AccountOps = {
  passkeys: async (signal) => (await memberCall("listMemberPasskeys", {}, signal)).data.passkeys,
  add: async (step, signal) => {
    await addMemberPasskey(step, signal);
    return null;
  },
  remove: async (passkey, signal) => {
    await memberCall("removeMemberPasskey", { path: { passkey }, headers: csrf }, signal);
  },
  sessions: async (signal) => (await memberCall("listMemberSessions", {}, signal)).data.sessions,
  end: (session, signal) =>
    endedAlready(memberCall("revokeMemberSession", { path: { session }, headers: csrf }, signal)),
};
