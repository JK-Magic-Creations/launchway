// The browser's side of a passkey ceremony, and nothing else: options in the contract's JSON form go to the browser's credentials
// API, and its answer comes back in the contract's JSON form. Which server operations start and finish a ceremony is the
// caller's business, so the same two functions serve every kind of account. Every failure becomes a PasskeyError whose reason
// is one of a few plain cases; the browser's own message is never shown, since it can name things the page should not.
import type { Schemas } from "../api/contract.gen.ts";
import { fromBase64url, toBase64url } from "./base64url.ts";

type CreationOptions = Schemas["CreationOptions"];
type RequestOptions = Schemas["RequestOptions"];
type CredentialRef = Schemas["CredentialRef"];
/** What a registration sends to the server. */
export type Registration = Schemas["RegistrationCredential"];
/** What an assertion sends to the server. */
export type Assertion = Schemas["AssertionCredential"];

/** Why a passkey ceremony did not complete. */
type PasskeyFailure =
  | "unsupported"
  | "cancelled"
  | "not_allowed"
  | "timed_out"
  | "no_authenticator"
  | "already_registered"
  | "wrong_address"
  | "bad_options"
  | "bad_answer"
  | "no_user_handle"
  | "failed";

/** PasskeyError is a ceremony that did not complete in the browser. Nothing was sent to the server for it. */
export class PasskeyError extends Error {
  readonly reason: PasskeyFailure;

  constructor(reason: PasskeyFailure) {
    super(`passkey: ${reason}`);
    this.name = "PasskeyError";
    this.reason = reason;
  }
}

const words: Readonly<Record<PasskeyFailure, { readonly title: string; readonly advice: string }>> = {
  unsupported: {
    title: "This browser cannot use passkeys here",
    advice:
      "Passkeys need a browser that supports them and a secure address (https). Open this page in a current browser at the installation's https address.",
  },
  cancelled: {
    title: "The passkey request was stopped",
    advice: "Nothing was changed. Start again when you are ready.",
  },
  not_allowed: {
    title: "The passkey request was closed or refused",
    advice:
      "Nothing was changed. Try again, and confirm with your fingerprint, face, PIN or security key when the browser asks.",
  },
  timed_out: {
    title: "The passkey request timed out",
    advice: "Nothing was changed. Try again, and answer the browser's prompt within a few minutes.",
  },
  no_authenticator: {
    title: "No passkey could answer",
    advice:
      "This device has no authenticator that can verify you with a PIN or biometrics. Use a phone, a security key or another device.",
  },
  already_registered: {
    title: "This authenticator already holds a passkey here",
    advice: "Use it to sign in, or register on another device or security key.",
  },
  wrong_address: {
    title: "This address cannot use the installation's passkeys",
    advice: "Open the installation at the address it was set up with.",
  },
  bad_options: {
    title: "The server's request for a passkey could not be read",
    advice: "Nothing was changed. Load the page again and retry.",
  },
  bad_answer: {
    title: "The authenticator's answer could not be read",
    advice: "Nothing was changed. Try again, or use another authenticator.",
  },
  no_user_handle: {
    title: "This security key did not say whose passkey it holds",
    advice:
      "The installation needs that to check a passkey, and this key left it out. Nothing was changed. Use another passkey, or register this key again.",
  },
  failed: { title: "The passkey request failed", advice: "Nothing was changed. Try again." },
};

/** passkeyWords says a failure in a few words, and what to do next. */
export function passkeyWords(reason: PasskeyFailure): { readonly title: string; readonly advice: string } {
  return words[reason];
}

/** passkeysAvailable says whether this page can run a passkey ceremony at all. */
export function passkeysAvailable(): boolean {
  return (
    window.isSecureContext === true &&
    typeof window.PublicKeyCredential === "function" &&
    typeof navigator.credentials?.create === "function" &&
    typeof navigator.credentials.get === "function"
  );
}

function bytes(text: string): Uint8Array<ArrayBuffer> {
  try {
    return fromBase64url(text);
  } catch {
    throw new PasskeyError("bad_options");
  }
}

function descriptors(refs: readonly CredentialRef[]): PublicKeyCredentialDescriptor[] {
  return refs.map((r) => ({ type: r.type, id: bytes(r.id) }));
}

function creation(o: CreationOptions): PublicKeyCredentialCreationOptions {
  return {
    rp: { id: o.rp.id, name: o.rp.name },
    user: { id: bytes(o.user.id), name: o.user.name, displayName: o.user.displayName },
    challenge: bytes(o.challenge),
    pubKeyCredParams: o.pubKeyCredParams.map((p) => ({ type: p.type, alg: p.alg })),
    timeout: o.timeout,
    excludeCredentials: descriptors(o.excludeCredentials),
    authenticatorSelection: {
      residentKey: o.authenticatorSelection.residentKey,
      requireResidentKey: o.authenticatorSelection.requireResidentKey,
      userVerification: o.authenticatorSelection.userVerification,
    },
    attestation: o.attestation,
  };
}

function request(o: RequestOptions): PublicKeyCredentialRequestOptions {
  return {
    rpId: o.rpId,
    challenge: bytes(o.challenge),
    timeout: o.timeout,
    allowCredentials: descriptors(o.allowCredentials),
    userVerification: o.userVerification,
  };
}

/** failure reads what the browser threw. A refusal that comes at or after the ceremony's time limit is a timeout: browsers
 * report both as NotAllowedError. */
function failure(err: unknown, creating: boolean, startedAt: number, timeout: number): PasskeyError {
  if (err instanceof PasskeyError) {
    return err;
  }
  const name = err instanceof DOMException ? err.name : "";
  switch (name) {
    case "AbortError":
      return new PasskeyError("cancelled");
    case "NotAllowedError":
      return new PasskeyError(Date.now() - startedAt >= timeout ? "timed_out" : "not_allowed");
    case "NotSupportedError":
    case "ConstraintError":
      return new PasskeyError("no_authenticator");
    case "InvalidStateError":
      return new PasskeyError(creating ? "already_registered" : "failed");
    case "SecurityError":
      return new PasskeyError("wrong_address");
    default:
      return new PasskeyError("failed");
  }
}

function isBuffer(v: unknown): v is ArrayBuffer {
  return v instanceof ArrayBuffer;
}

function credentialOf(answer: Credential | null): PublicKeyCredential {
  if (answer === null || answer.type !== "public-key" || !("rawId" in answer) || !isBuffer(answer.rawId)) {
    throw new PasskeyError("bad_answer");
  }
  return answer as PublicKeyCredential;
}

function begin(signal: AbortSignal | undefined): void {
  if (!passkeysAvailable()) {
    throw new PasskeyError("unsupported");
  }
  if (signal?.aborted === true) {
    throw new PasskeyError("cancelled");
  }
}

/** register asks the browser to make a passkey with the server's options and returns the registration to send back. */
export async function register(options: CreationOptions, signal?: AbortSignal): Promise<Registration> {
  begin(signal);
  const publicKey = creation(options);
  const startedAt = Date.now();
  let answer: Credential | null;
  try {
    answer = await navigator.credentials.create(signal === undefined ? { publicKey } : { publicKey, signal });
  } catch (err) {
    throw failure(err, true, startedAt, options.timeout);
  }
  const credential = credentialOf(answer);
  const response = credential.response;
  if (
    !("attestationObject" in response) ||
    !isBuffer(response.attestationObject) ||
    !isBuffer(response.clientDataJSON)
  ) {
    throw new PasskeyError("bad_answer");
  }
  const id = toBase64url(credential.rawId);
  return {
    type: "public-key",
    id,
    rawId: id,
    response: {
      clientDataJSON: toBase64url(response.clientDataJSON),
      attestationObject: toBase64url(response.attestationObject),
    },
  };
}

/** assert asks the browser for a passkey's answer to the server's options and returns the assertion to send back. A passkey
 * that does not say which account it belongs to cannot be checked by the server, so it is refused here. */
export async function assert(options: RequestOptions, signal?: AbortSignal): Promise<Assertion> {
  begin(signal);
  const publicKey = request(options);
  const startedAt = Date.now();
  let answer: Credential | null;
  try {
    answer = await navigator.credentials.get(signal === undefined ? { publicKey } : { publicKey, signal });
  } catch (err) {
    throw failure(err, false, startedAt, options.timeout);
  }
  const credential = credentialOf(answer);
  const r = credential.response;
  if (
    !("authenticatorData" in r && "signature" in r && "userHandle" in r) ||
    !isBuffer(r.authenticatorData) ||
    !isBuffer(r.signature) ||
    !isBuffer(r.clientDataJSON)
  ) {
    throw new PasskeyError("bad_answer");
  }
  if (!isBuffer(r.userHandle)) {
    // The server checks the account a passkey belongs to by the user handle, so an answer without one cannot be checked.
    throw new PasskeyError("no_user_handle");
  }
  const id = toBase64url(credential.rawId);
  return {
    type: "public-key",
    id,
    rawId: id,
    response: {
      clientDataJSON: toBase64url(r.clientDataJSON),
      authenticatorData: toBase64url(r.authenticatorData),
      signature: toBase64url(r.signature),
      userHandle: toBase64url(r.userHandle),
    },
  };
}
