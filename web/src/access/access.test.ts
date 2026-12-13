import { act, renderHook } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";
import { ApiError } from "../api/http.ts";
import { fakeServer, problem } from "../api/testing.server.ts";
import { fakeAuthenticator } from "../webauthn/testing.passkeys.ts";
import { addOperatorPasskey, type Step, setUpOperator, signInOperator, stepUpOperator } from "./ceremony.ts";
import { csrf, operatorCall } from "./operatorCall.ts";
import { readSession, sessionEnded, signedOut, useSession } from "./session.ts";
import { askStepUp, StepUpDeclined, settleStepUp, useStepUpAsked } from "./stepUp.ts";

const me = {
  operator: "0190a1b2-c3d4-7e5f-8a9b-0c1d2e3f4a60",
  session: "0190a1b2-c3d4-7e5f-8a9b-0c1d2e3f4a61",
  authenticated_at: "2026-01-02T03:04:05Z",
};

const creation = {
  rp: { id: "example.test", name: "Test" },
  user: { id: "AQID", name: "operator", displayName: "Operator" },
  challenge: "3q2-7w",
  pubKeyCredParams: [{ type: "public-key", alg: -7 }],
  timeout: 60000,
  excludeCredentials: [],
  authenticatorSelection: { residentKey: "required", requireResidentKey: true, userVerification: "required" },
  attestation: "none",
};

const requestOptions = {
  challenge: "3q2-7w",
  timeout: 60000,
  rpId: "example.test",
  allowCredentials: [],
  userVerification: "required",
};

const registration = {
  type: "public-key",
  id: "AAECAwQFBgcICQoLDA0ODw",
  rawId: "AAECAwQFBgcICQoLDA0ODw",
  response: { clientDataJSON: "e30", attestationObject: "oA" },
};

const assertion = {
  type: "public-key",
  id: "AAECAwQFBgcICQoLDA0ODw",
  rawId: "AAECAwQFBgcICQoLDA0ODw",
  response: { clientDataJSON: "e30", authenticatorData: "oA", signature: "MEQ", userHandle: "AQID" },
};

const ceremony = "0190a1b2-c3d4-7e5f-8a9b-0c1d2e3f4a62";

async function rejection(p: Promise<unknown>): Promise<unknown> {
  return p.then(
    () => null,
    (e: unknown) => e,
  );
}

describe("the session", () => {
  it("is signed in when the server names the caller, and ended when it stops accepting the session", async () => {
    const { result } = renderHook(() => useSession());
    expect(result.current.state).toBe("unknown");
    fakeServer({ "GET /v1/access/me": { status: 200, body: me } });
    await act(() => readSession());
    expect(result.current).toEqual({ state: "signed-in", me });
    fakeServer({ "GET /v1/access/me": problem(401, "unauthenticated") });
    await act(() => readSession());
    expect(result.current).toEqual({ state: "signed-out", why: "ended" });
  });

  it("is signed out, not ended, when this page never had a session", async () => {
    signedOut();
    fakeServer({ "GET /v1/access/me": problem(401, "unauthenticated") });
    expect(await readSession()).toEqual({ state: "signed-out", why: "not_yet" });
  });

  it("keeps any other failure to be shown, since it says nothing of the session", async () => {
    fakeServer({ "GET /v1/access/me": problem(503, "unavailable") });
    const s = await readSession();
    expect(s.state).toBe("failed");
  });

  it("passes on a stop of the caller, and changes nothing for an answer that came after it", async () => {
    signedOut();
    const before = new AbortController();
    before.abort();
    vi.stubGlobal("fetch", () => Promise.reject(new DOMException("stopped", "AbortError")));
    expect(await rejection(readSession(before.signal))).toBeInstanceOf(DOMException);
    const during = new AbortController();
    vi.stubGlobal("fetch", () => {
      during.abort();
      return Promise.resolve(new Response(null, { status: 401 }));
    });
    expect(await rejection(readSession(during.signal))).toBeInstanceOf(ApiError);
    const { result } = renderHook(() => useSession());
    expect(result.current).toEqual({ state: "signed-out", why: "signed_out" });
  });

  it("records an end and a sign-out", () => {
    sessionEnded();
    const { result } = renderHook(() => useSession());
    expect(result.current).toEqual({ state: "signed-out", why: "ended" });
    act(() => signedOut());
    expect(result.current).toEqual({ state: "signed-out", why: "signed_out" });
  });
});

describe("step-up", () => {
  it("is asked once for every waiting request, and answers them all", async () => {
    const { result } = renderHook(() => useStepUpAsked());
    expect(result.current).toBe(false);
    let first: Promise<void> = Promise.resolve();
    let second: Promise<void> = Promise.resolve();
    act(() => {
      first = askStepUp();
      second = askStepUp(new AbortController().signal);
    });
    expect(result.current).toBe(true);
    act(() => settleStepUp(true));
    await expect(first).resolves.toBeUndefined();
    await expect(second).resolves.toBeUndefined();
    expect(result.current).toBe(false);
  });

  it("declines when the operator closes it, and ignores an answer nobody waits for", async () => {
    const asked = askStepUp();
    settleStepUp(false);
    expect(await rejection(asked)).toBeInstanceOf(StepUpDeclined);
    settleStepUp(true);
  });

  it("lets a caller stop waiting, before or while it waits", async () => {
    const stopped = new AbortController();
    stopped.abort();
    expect(await rejection(askStepUp(stopped.signal))).toBeInstanceOf(StepUpDeclined);
    const later = new AbortController();
    const waiting = askStepUp(later.signal);
    later.abort();
    expect(await rejection(waiting)).toBeInstanceOf(StepUpDeclined);
    settleStepUp(false);
  });
});

describe("operatorCall", () => {
  it("sends the call and returns its answer", async () => {
    const sent = fakeServer({ "GET /v1/access/me": { status: 200, body: me } });
    expect((await operatorCall("getOperatorMe", {})).data).toEqual(me);
    expect(sent).toHaveLength(1);
  });

  it("ends the page's session when the server refuses it", async () => {
    signedOut();
    fakeServer({ "GET /v1/access/passkeys": problem(401, "unauthenticated") });
    const { result } = renderHook(() => useSession());
    await act(async () => {
      await rejection(operatorCall("listOperatorPasskeys", {}));
    });
    expect(result.current).toEqual({ state: "signed-out", why: "ended" });
  });

  it("asks for a step-up when the operation needs one, then sends it once more", async () => {
    const sent = fakeServer({
      "DELETE /v1/access/passkeys/p1": [problem(401, "step_up_required"), { status: 204 }],
    });
    const { result } = renderHook(() => useStepUpAsked());
    let done: Promise<unknown> = Promise.resolve();
    await act(async () => {
      done = operatorCall("removeOperatorPasskey", { path: { passkey: "p1" }, headers: csrf });
      await new Promise((r) => setTimeout(r, 0));
    });
    expect(result.current).toBe(true);
    act(() => settleStepUp(true));
    expect(await done).toEqual({ data: undefined, requestId: "req-ok" });
    expect(sent.map((s) => s.route)).toEqual(["DELETE /v1/access/passkeys/p1", "DELETE /v1/access/passkeys/p1"]);
    expect(sent[0]?.headers.get("X-Launchway-CSRF")).toBe("1");
  });

  it("does not ask twice: a second step_up_required is the answer, and the session stands", async () => {
    signedOut();
    fakeServer({ "DELETE /v1/access/passkeys/p1": problem(401, "step_up_required") });
    const done = operatorCall("removeOperatorPasskey", { path: { passkey: "p1" }, headers: csrf });
    await new Promise((r) => setTimeout(r, 0));
    settleStepUp(true);
    const err = await rejection(done);
    expect(err).toBeInstanceOf(ApiError);
    expect((err as ApiError).code).toBe("step_up_required");
    const { result } = renderHook(() => useSession());
    expect(result.current).toEqual({ state: "signed-out", why: "signed_out" });
  });

  it("sends nothing more when the operator declines the step-up", async () => {
    const sent = fakeServer({ "DELETE /v1/access/passkeys/p1": problem(401, "step_up_required") });
    const done = operatorCall("removeOperatorPasskey", { path: { passkey: "p1" }, headers: csrf });
    await new Promise((r) => setTimeout(r, 0));
    settleStepUp(false);
    expect(await rejection(done)).toBeInstanceOf(StepUpDeclined);
    expect(sent).toHaveLength(1);
  });
});

describe("the operator's ceremonies", () => {
  it("set up with a host code: start with the code, the authenticator makes a passkey, finish", async () => {
    fakeAuthenticator();
    const sent = fakeServer({
      "POST /v1/access/setup/start": { status: 200, body: creation },
      "POST /v1/access/setup/finish": { status: 204 },
    });
    const steps: Step[] = [];
    await setUpOperator("lwc_code", (s) => steps.push(s));
    expect(steps).toEqual(["starting", "waiting", "finishing"]);
    expect(sent.map((s) => [s.route, s.body])).toEqual([
      ["POST /v1/access/setup/start", { code: "lwc_code" }],
      ["POST /v1/access/setup/finish", { credential: registration }],
    ]);
  });

  it("sign in: no name asked, the browser offers the passkeys", async () => {
    fakeAuthenticator();
    const sent = fakeServer({
      "POST /v1/access/sign-in/start": { status: 200, body: requestOptions },
      "POST /v1/access/sign-in/finish": { status: 204 },
    });
    await signInOperator(() => undefined);
    expect(sent.map((s) => s.body)).toEqual([{}, { credential: assertion }]);
  });

  it("step up: the ceremony id goes back with the assertion, with the CSRF header", async () => {
    fakeAuthenticator();
    const sent = fakeServer({
      "POST /v1/access/step-up/start": { status: 200, body: { ceremony, options: requestOptions } },
      "POST /v1/access/step-up/finish": { status: 204 },
    });
    await stepUpOperator(() => undefined);
    expect(sent[1]?.body).toEqual({ ceremony, credential: assertion });
    expect(sent.every((s) => s.headers.get("X-Launchway-CSRF") === "1")).toBe(true);
  });

  it("add a passkey: returns the id the server gave it", async () => {
    fakeAuthenticator();
    const sent = fakeServer({
      "POST /v1/access/passkeys/start": { status: 200, body: { ceremony, options: creation } },
      "POST /v1/access/passkeys/finish": { status: 201, body: { id: "p2" } },
    });
    expect(await addOperatorPasskey(() => undefined)).toBe("p2");
    expect(sent[1]?.body).toEqual({ ceremony, credential: registration });
  });

  it("stop at the step that failed, and send nothing after it", async () => {
    fakeAuthenticator();
    const sent = fakeServer({ "POST /v1/access/setup/start": problem(401, "unauthenticated") });
    const steps: Step[] = [];
    const err = await rejection(setUpOperator("wrong", (s) => steps.push(s)));
    expect((err as ApiError).kind).toBe("unauthenticated");
    expect(steps).toEqual(["starting"]);
    expect(sent).toHaveLength(1);
  });
});
