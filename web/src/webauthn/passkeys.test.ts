import { afterEach, describe, expect, it, vi } from "vitest";
import type { Schemas } from "../api/contract.gen.ts";
import { assert, PasskeyError, passkeysAvailable, passkeyWords, register } from "./passkeys.ts";
import { fakeAuthenticator, refuse } from "./testing.passkeys.ts";

const creation: Schemas["CreationOptions"] = {
  rp: { id: "example.test", name: "Test" },
  user: { id: "AQID", name: "operator", displayName: "Operator" },
  challenge: "3q2-7w",
  pubKeyCredParams: [{ type: "public-key", alg: -7 }],
  timeout: 60000,
  excludeCredentials: [{ type: "public-key", id: "BAU" }],
  authenticatorSelection: { residentKey: "required", requireResidentKey: true, userVerification: "required" },
  attestation: "none",
};

const requestOptions: Schemas["RequestOptions"] = {
  challenge: "3q2-7w",
  timeout: 60000,
  rpId: "example.test",
  allowCredentials: [],
  userVerification: "required",
};

async function failureOf(p: Promise<unknown>): Promise<PasskeyError> {
  const err = await p.then(
    () => null,
    (e: unknown) => e,
  );
  if (!(err instanceof PasskeyError)) {
    throw new Error(`expected a PasskeyError, got ${String(err)}`);
  }
  return err;
}

afterEach(() => {
  vi.useRealTimers();
});

describe("passkeysAvailable", () => {
  it("needs the credentials API and a secure page", () => {
    expect(passkeysAvailable()).toBe(false);
    fakeAuthenticator();
    expect(passkeysAvailable()).toBe(true);
    vi.stubGlobal("isSecureContext", false);
    expect(passkeysAvailable()).toBe(false);
  });
});

describe("register", () => {
  it("gives the browser the options as bytes and returns the registration in strict base64url", async () => {
    const auth = fakeAuthenticator();
    const signal = new AbortController().signal;
    const r = await register(creation, signal);
    expect(r).toEqual({
      type: "public-key",
      id: "AAECAwQFBgcICQoLDA0ODw",
      rawId: "AAECAwQFBgcICQoLDA0ODw",
      response: { clientDataJSON: "e30", attestationObject: "oA" },
    });
    const sent = auth.created[0];
    expect(sent?.signal).toBe(signal);
    const pk = sent?.publicKey;
    expect([...new Uint8Array(pk?.challenge as ArrayBuffer)]).toEqual([0xde, 0xad, 0xbe, 0xef]);
    expect([...new Uint8Array(pk?.user.id as ArrayBuffer)]).toEqual([1, 2, 3]);
    expect([...new Uint8Array(pk?.excludeCredentials?.[0]?.id as ArrayBuffer)]).toEqual([4, 5]);
    expect(pk?.rp).toEqual({ id: "example.test", name: "Test" });
    expect(pk?.authenticatorSelection).toEqual(creation.authenticatorSelection);
    expect(pk?.attestation).toBe("none");
  });

  it("sends no signal when it has none", async () => {
    const auth = fakeAuthenticator();
    await register(creation);
    expect(auth.created[0]?.signal).toBeUndefined();
  });

  it("refuses options that are not strict base64url, before asking the browser", async () => {
    const auth = fakeAuthenticator();
    expect((await failureOf(register({ ...creation, challenge: "3q2+7w" }))).reason).toBe("bad_options");
    expect(auth.created).toHaveLength(0);
  });

  it("says when the browser cannot use passkeys", async () => {
    expect((await failureOf(register(creation))).reason).toBe("unsupported");
  });

  it("stops before asking when the caller already stopped", async () => {
    const auth = fakeAuthenticator();
    const stop = new AbortController();
    stop.abort();
    expect((await failureOf(register(creation, stop.signal))).reason).toBe("cancelled");
    expect(auth.created).toHaveLength(0);
  });

  it.each([
    ["AbortError", "cancelled"],
    ["NotAllowedError", "not_allowed"],
    ["NotSupportedError", "no_authenticator"],
    ["ConstraintError", "no_authenticator"],
    ["InvalidStateError", "already_registered"],
    ["SecurityError", "wrong_address"],
    ["UnknownError", "failed"],
  ])("reads %s as %s", async (name, reason) => {
    fakeAuthenticator({ create: refuse(name) });
    expect((await failureOf(register(creation))).reason).toBe(reason);
  });

  it("reads a refusal at the time limit as a timeout", async () => {
    vi.useFakeTimers({ toFake: ["Date"] });
    fakeAuthenticator({
      create: () => {
        vi.setSystemTime(Date.now() + creation.timeout);
        return Promise.reject(new DOMException("late", "NotAllowedError"));
      },
    });
    expect((await failureOf(register(creation))).reason).toBe("timed_out");
  });

  it("reads anything thrown that is not the browser's as a failure", async () => {
    fakeAuthenticator({ create: () => Promise.reject(new TypeError("odd")) });
    expect((await failureOf(register(creation))).reason).toBe("failed");
  });

  it.each([
    ["no credential", () => Promise.resolve(null)],
    ["a credential of another type", () => Promise.resolve({ type: "password", id: "x" })],
    [
      "an answer without an attestation",
      () =>
        Promise.resolve({
          type: "public-key",
          rawId: new ArrayBuffer(1),
          response: { clientDataJSON: new ArrayBuffer(1) },
        }),
    ],
  ])("refuses %s", async (_, create) => {
    fakeAuthenticator({ create });
    expect((await failureOf(register(creation))).reason).toBe("bad_answer");
  });
});

describe("assert", () => {
  it("gives the browser the options as bytes and returns the assertion in strict base64url", async () => {
    const auth = fakeAuthenticator();
    const r = await assert({ ...requestOptions, allowCredentials: [{ type: "public-key", id: "BAU" }] });
    expect(r).toEqual({
      type: "public-key",
      id: "AAECAwQFBgcICQoLDA0ODw",
      rawId: "AAECAwQFBgcICQoLDA0ODw",
      response: { clientDataJSON: "e30", authenticatorData: "oA", signature: "MEQ", userHandle: "AQID" },
    });
    const pk = auth.got[0]?.publicKey;
    expect(pk?.rpId).toBe("example.test");
    expect(pk?.userVerification).toBe("required");
    expect([...new Uint8Array(pk?.allowCredentials?.[0]?.id as ArrayBuffer)]).toEqual([4, 5]);
    expect(auth.got[0]?.signal).toBeUndefined();
  });

  it("passes the caller's signal", async () => {
    const auth = fakeAuthenticator();
    const signal = new AbortController().signal;
    await assert(requestOptions, signal);
    expect(auth.got[0]?.signal).toBe(signal);
  });

  it("refuses a passkey that does not name its account, which the server cannot check, and says so", async () => {
    fakeAuthenticator({ userHandle: null });
    expect((await failureOf(assert(requestOptions))).reason).toBe("no_user_handle");
  });

  it("refuses an answer of the wrong shape", async () => {
    fakeAuthenticator({
      get: () => Promise.resolve({ type: "public-key", rawId: new ArrayBuffer(1), response: {} }),
    });
    expect((await failureOf(assert(requestOptions))).reason).toBe("bad_answer");
  });

  it("reads InvalidStateError as a failure, not as a passkey already registered", async () => {
    fakeAuthenticator({ get: refuse("InvalidStateError") });
    expect((await failureOf(assert(requestOptions))).reason).toBe("failed");
  });

  it("says when the browser cannot use passkeys", async () => {
    expect((await failureOf(assert(requestOptions))).reason).toBe("unsupported");
  });
});

describe("passkeyWords", () => {
  it.each([
    "unsupported",
    "cancelled",
    "not_allowed",
    "timed_out",
    "no_authenticator",
    "already_registered",
    "wrong_address",
    "bad_options",
    "bad_answer",
    "failed",
  ] as const)("says what %s means and what to do", (reason) => {
    const w = passkeyWords(reason);
    expect(w.title.length).toBeGreaterThan(10);
    expect(w.advice.length).toBeGreaterThan(10);
  });
});
