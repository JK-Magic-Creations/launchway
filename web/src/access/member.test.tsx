import { act, fireEvent, render, renderHook, screen, waitFor, within } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";
import { ApiError } from "../api/http.ts";
import { fakeServer, problem } from "../api/testing.server.ts";
import { App } from "../app/App.tsx";
import { useAction } from "../app/useAction.ts";
import { memberMe, memberStepUp } from "../pages/testing.member.ts";
import { creation, me, requestOptions } from "../pages/testing.operator.ts";
import type { Step } from "../webauthn/ceremony.ts";
import { fakeAuthenticator } from "../webauthn/testing.passkeys.ts";
import { acceptInvitation, addMemberPasskey, recoverMember, signInMember, stepUpMember } from "./ceremony.ts";
import { memberSession, membersAddress, useOrganizationSlug } from "./memberSession.ts";
import { csrf, memberCall, RefusedHere } from "./operatorCall.ts";
import { askStepUp, StepUpDeclined, settleStepUp, useStepUpFor } from "./stepUp.ts";
import { useCeremony } from "./useCeremony.ts";

async function rejection(p: Promise<unknown>): Promise<unknown> {
  return p.then(
    () => null,
    (e: unknown) => e,
  );
}

describe("the person's session", () => {
  it("is the member the server names, kept apart from the operator's", async () => {
    fakeServer({ "GET /v1/access/member/me": { status: 200, body: memberMe } });
    expect(await memberSession.read()).toEqual({ state: "signed-in", me: memberMe });
    fakeServer({ "GET /v1/access/member/me": problem(401, "unauthenticated") });
    expect(await memberSession.read()).toEqual({ state: "signed-out", why: "ended" });
  });

  it("keeps the newer answer when an older question about the session is answered late", async () => {
    fakeServer({ "GET /v1/access/member/me": { status: 200, body: memberMe } });
    await memberSession.read();
    let answer: (r: Response) => void = () => undefined;
    vi.stubGlobal("fetch", () => new Promise<Response>((resolve) => (answer = resolve)));
    const late = memberSession.recheck();
    memberSession.signedOut();
    answer(new Response(JSON.stringify(memberMe), { headers: { "Content-Type": "application/json" } }));
    await late;
    expect(memberSession.now()).toEqual({ state: "signed-out", why: "signed_out" });
  });

  it("names the slug of its Organization the moment it is signed in, and only while signed in", async () => {
    fakeServer({ "GET /v1/access/member/me": { status: 200, body: memberMe } });
    const { result } = renderHook(() => useOrganizationSlug());
    expect(result.current).toBeNull();
    await act(async () => {
      await memberSession.read();
    });
    expect(result.current).toBe("acme");
    act(() => memberSession.signedOut());
    expect(result.current).toBeNull();
  });

  it("leads to the members of the Organization, or Home when there is none", () => {
    expect(membersAddress("acme")).toBe("/o/acme/members");
    expect(membersAddress(null)).toBe("/");
  });
});

describe("memberCall", () => {
  it("asks the person's passkey, not the operator's, when an operation needs a recent one", async () => {
    const sent = fakeServer({
      "DELETE /v1/access/member/passkeys/p1": [problem(401, "step_up_required"), { status: 204 }],
    });
    const { result } = renderHook(() => useStepUpFor());
    let done: Promise<unknown> = Promise.resolve();
    await act(async () => {
      done = memberCall("removeMemberPasskey", { path: { passkey: "p1" }, headers: csrf });
      await new Promise((r) => setTimeout(r, 0));
    });
    expect(result.current).toBe("member");
    act(() => settleStepUp(true));
    await done;
    expect(sent).toHaveLength(2);
    expect(result.current).toBeNull();
  });

  it("says a refused change was refused from this address while the person's session stands", async () => {
    fakeServer({
      "DELETE /v1/access/member/sessions/s2": problem(401, "unauthenticated"),
      "GET /v1/access/member/me": { status: 200, body: memberMe },
    });
    const err = await rejection(memberCall("revokeMemberSession", { path: { session: "s2" }, headers: csrf }));
    expect(err).toBeInstanceOf(RefusedHere);
  });

  it("ends the person's session, and only theirs, when a read is refused", async () => {
    fakeServer({ "GET /v1/access/member/me": { status: 200, body: memberMe } });
    await memberSession.read();
    fakeServer({ "GET /v1/access/member/passkeys": problem(401, "unauthenticated") });
    expect(await rejection(memberCall("listMemberPasskeys", {}))).toBeInstanceOf(ApiError);
    expect(memberSession.now()).toEqual({ state: "signed-out", why: "ended" });
  });
});

describe("a change of whose session it is", () => {
  it("is said to the other pages, as a sign-in or sign-out is", async () => {
    const posted = vi.spyOn(BroadcastChannel.prototype, "postMessage");
    fakeServer({ "GET /v1/access/member/me": { status: 200, body: memberMe } });
    await memberSession.read();
    posted.mockClear();
    await memberSession.read();
    expect(posted).not.toHaveBeenCalled();
    fakeServer({
      "GET /v1/access/member/me": {
        status: 200,
        body: { ...memberMe, organization: "0190a1b2-c3d4-7e5f-8a9b-0c1d2e3f4a91" },
      },
    });
    await memberSession.read();
    expect(posted).toHaveBeenCalledWith("changed");
  });
});

describe("step-up for each kind of account", () => {
  it("never shares a waiting step-up between the operator and a person", async () => {
    const { result } = renderHook(() => useStepUpFor());
    let operator: Promise<void> = Promise.resolve();
    let person: Promise<void> = Promise.resolve();
    act(() => {
      operator = askStepUp(undefined, "operator");
      person = askStepUp(undefined, "member");
    });
    expect(result.current).toBe("operator");
    await act(async () => {
      settleStepUp(true);
      await operator;
    });
    expect(result.current).toBe("member");
    act(() => settleStepUp(false));
    expect(await rejection(person)).toBeInstanceOf(StepUpDeclined);
  });

  it("counts a confirmation only for whose passkey was used", async () => {
    const operator = askStepUp(undefined, "operator");
    settleStepUp(true);
    await operator;
    const { result } = renderHook(() => useStepUpFor());
    let member: Promise<void> = Promise.resolve();
    act(() => {
      member = askStepUp(undefined, "member");
    });
    expect(result.current).toBe("member");
    act(() => settleStepUp(false));
    expect(await rejection(member)).toBeInstanceOf(StepUpDeclined);
  });
});

describe("the person's ceremonies", () => {
  it("accept an invitation: start with it, the authenticator makes a passkey, finish", async () => {
    fakeAuthenticator();
    const sent = fakeServer({
      "POST /v1/access/invitations/start": { status: 200, body: creation },
      "POST /v1/access/invitations/finish": { status: 204 },
    });
    const steps: Step[] = [];
    await acceptInvitation("lwi_x", (s) => steps.push(s));
    expect(steps).toEqual(["starting", "waiting", "finishing"]);
    expect(sent.map((s) => [s.route, s.body])).toEqual([
      ["POST /v1/access/invitations/start", { invitation: "lwi_x" }],
      ["POST /v1/access/invitations/finish", { credential: expect.objectContaining({ type: "public-key" }) }],
    ]);
  });

  it("sign in to the Organization with the slug", async () => {
    fakeAuthenticator();
    const sent = fakeServer({
      "POST /v1/access/member/sign-in/start": { status: 200, body: requestOptions },
      "POST /v1/access/member/sign-in/finish": { status: 204 },
    });
    await signInMember("acme", () => undefined);
    expect(sent[0]?.body).toEqual({ organization: "acme" });
    expect(sent[1]?.route).toBe("POST /v1/access/member/sign-in/finish");
  });

  it("recover with a code from the host", async () => {
    fakeAuthenticator();
    const sent = fakeServer({
      "POST /v1/access/member/recovery/start": { status: 200, body: creation },
      "POST /v1/access/member/recovery/finish": { status: 204 },
    });
    await recoverMember("lwc_x", () => undefined);
    expect(sent.map((s) => s.route)).toEqual([
      "POST /v1/access/member/recovery/start",
      "POST /v1/access/member/recovery/finish",
    ]);
    expect(sent[0]?.body).toEqual({ code: "lwc_x" });
  });

  it("step up, and add a passkey, with the session's header and the ceremony's id", async () => {
    fakeAuthenticator();
    const sent = fakeServer({
      ...memberStepUp,
      "POST /v1/access/member/passkeys/start": {
        status: 200,
        body: { ceremony: "0190a1b2-c3d4-7e5f-8a9b-0c1d2e3f4a62", options: creation },
      },
      "POST /v1/access/member/passkeys/finish": { status: 204 },
    });
    await stepUpMember(() => undefined);
    await addMemberPasskey(() => undefined);
    expect(sent.map((s) => s.route)).toEqual([
      "POST /v1/access/member/step-up/start",
      "POST /v1/access/member/step-up/finish",
      "POST /v1/access/member/passkeys/start",
      "POST /v1/access/member/passkeys/finish",
    ]);
    expect(sent.every((s) => s.headers.get("X-Launchway-CSRF") === "1")).toBe(true);
    expect(sent[1]?.body).toEqual(expect.objectContaining({ ceremony: "0190a1b2-c3d4-7e5f-8a9b-0c1d2e3f4a62" }));
  });
});

describe("the step-up dialog for a person", () => {
  it("uses the person's passkey, then sends the change once more", async () => {
    window.history.replaceState(null, "", "/account");
    fakeAuthenticator();
    const sent = fakeServer({
      "GET /v1/access/me": problem(401, "unauthenticated"),
      "GET /v1/access/member/me": { status: 200, body: memberMe },
      ...memberStepUp,
      "DELETE /v1/access/member/passkeys/p2": [problem(401, "step_up_required"), { status: 204 }],
      "GET /v1/access/member/passkeys": {
        status: 200,
        body: {
          passkeys: [
            {
              id: "p1",
              algorithm: -7,
              aaguid: "0",
              backup_eligible: true,
              backed_up: true,
              created_at: me.authenticated_at,
            },
            {
              id: "p2",
              algorithm: -7,
              aaguid: "0",
              backup_eligible: false,
              backed_up: false,
              created_at: me.authenticated_at,
            },
          ],
        },
      },
      "GET /v1/access/member/sessions": { status: 200, body: { sessions: [] } },
    });
    render(<App />);
    const [, second] = await screen.findAllByRole("button", { name: /^Remove the passkey added/ });
    fireEvent.click(second as HTMLElement);
    fireEvent.click(screen.getByRole("button", { name: "Remove this passkey" }));
    const dialog = await screen.findByRole("dialog", { name: "Confirm it is you" });
    fireEvent.click(within(dialog).getByRole("button", { name: "Use your passkey" }));
    expect(await screen.findByText("The passkey is removed. It no longer signs in.")).toBeTruthy();
    expect(sent.map((s) => s.route).filter((r) => r.includes("step-up") || r.startsWith("DELETE"))).toEqual([
      "DELETE /v1/access/member/passkeys/p2",
      "POST /v1/access/member/step-up/start",
      "POST /v1/access/member/step-up/finish",
      "DELETE /v1/access/member/passkeys/p2",
    ]);
  });

  it("is declined when the person's session ends while it waits", async () => {
    fakeServer({ "GET /v1/access/member/me": { status: 200, body: memberMe } });
    await memberSession.read();
    render(<App />);
    let asked: Promise<void> = Promise.resolve();
    act(() => {
      asked = askStepUp(undefined, "member");
    });
    act(() => memberSession.ended());
    expect(await rejection(asked)).toBeInstanceOf(StepUpDeclined);
  });
});

describe("a person's page", () => {
  it("sends a browser with no person's session to sign in to an Organization, and back afterwards", async () => {
    window.history.replaceState(null, "", "/o/acme/members");
    fakeServer({
      "GET /v1/access/me": { status: 200, body: me },
      "GET /v1/access/member/me": problem(401, "unauthenticated"),
    });
    render(<App />);
    await waitFor(() => expect(window.location.pathname).toBe("/organization/sign-in"));
    expect(new URLSearchParams(window.location.search).get("next")).toBe("/o/acme/members");
  });

  it("says when the session could not be checked, and checks again on request", async () => {
    window.history.replaceState(null, "", "/account");
    fakeServer({
      "GET /v1/access/me": problem(401, "unauthenticated"),
      "GET /v1/access/member/me": problem(503, "unavailable"),
    });
    render(<App />);
    expect(await screen.findByRole("heading", { name: "Your session could not be checked" })).toBeTruthy();
    fakeServer({
      "GET /v1/access/member/me": { status: 200, body: memberMe },
      "GET /v1/access/member/passkeys": { status: 200, body: { passkeys: [] } },
      "GET /v1/access/member/sessions": { status: 200, body: { sessions: [] } },
    });
    fireEvent.click(screen.getByRole("button", { name: "Try again" }));
    expect(await screen.findByRole("heading", { level: 1, name: "Your account" })).toBeTruthy();
  });
});

describe("useCeremony", () => {
  it("reports each step, says it ended, and keeps the step a refusal came at", async () => {
    const { result } = renderHook(() => useCeremony());
    let ended = false;
    await act(async () => {
      ended = await result.current.run(async (step) => {
        step("starting");
      });
    });
    expect(ended).toBe(true);
    await act(async () => {
      ended = await result.current.run(async (step) => {
        step("waiting");
        step("finishing");
        throw new Error("refused");
      });
    });
    expect(ended).toBe(false);
    expect(result.current.stopped).toEqual({ error: new Error("refused"), at: "finishing" });
    act(() => result.current.clear());
    expect(result.current.stopped).toBeNull();
  });

  it("forgets a ceremony the page's leaving stopped", async () => {
    const { result, unmount } = renderHook(() => useCeremony());
    let release: () => void = () => undefined;
    let finished: Promise<boolean> = Promise.resolve(true);
    act(() => {
      finished = result.current.run(
        (_, signal) =>
          new Promise<void>((_, reject) => {
            release = () => reject(new Error("late"));
            signal.addEventListener("abort", () => undefined);
          }),
      );
    });
    unmount();
    release();
    expect(await finished).toBe(false);
  });
});

describe("useAction", () => {
  it("is busy while it runs, keeps why it failed, and forgets it on request", async () => {
    const { result } = renderHook(() => useAction());
    let finish: () => void = () => undefined;
    let running: Promise<void> = Promise.resolve();
    act(() => {
      running = result.current.run(
        () =>
          new Promise<void>((r) => {
            finish = r;
          }),
      );
    });
    expect(result.current.busy).toBe(true);
    await act(async () => {
      finish();
      await running;
    });
    expect(result.current.busy).toBe(false);
    await act(() =>
      result.current.run(() => {
        throw new Error("no");
      }),
    );
    expect(result.current.error).toEqual(new Error("no"));
    act(() => result.current.clear());
    expect(result.current.error).toBeNull();
  });

  it("forgets work the page's leaving stopped", async () => {
    const { result, unmount } = renderHook(() => useAction());
    let fail: () => void = () => undefined;
    let running: Promise<void> = Promise.resolve();
    act(() => {
      running = result.current.run(
        () =>
          new Promise<void>((_, reject) => {
            fail = () => reject(new Error("late"));
          }),
      );
    });
    unmount();
    fail();
    await running;
    expect(result.current.error).toBeNull();
  });
});
