import { describe, expect, it } from "vitest";
import { RefusedHere } from "../../access/operatorCall.ts";
import { operatorSession } from "../../access/session.ts";
import { StepUpDeclined, settleStepUp } from "../../access/stepUp.ts";
import { ApiError, address, type RawInput } from "../../api/http.ts";
import { fakeServer, problem } from "../../api/testing.server.ts";
import { type Operation, readReference } from "./reference.ts";
import { type Built, build, fieldsOf } from "./request.ts";
import { served } from "./testing.contract.ts";
import { tryIt } from "./tryIt.ts";

const ref = readReference(served());

function op(id: string): Operation {
  const found = ref.operations.find((o) => o.id === id);
  if (found === undefined) {
    throw new Error(`the contract has no ${id}`);
  }
  return found;
}

/** sent is a request made from what the form holds, as the page makes it. */
function prepared(o: Operation, input: RawInput): Built {
  return { method: o.method, address: address(o.path, input), input, errors: {} };
}

const me = { operator: "o", session: "s", authenticated_at: "2026-01-01T00:00:00Z" };
const tick = () => new Promise((r) => setTimeout(r, 0));

describe("tryIt", () => {
  it("sends a read and gives back the whole answer", async () => {
    fakeServer({ "GET /v1/health": { status: 200, body: { status: "ok" } } });
    const got = await tryIt(op("getHealth"), prepared(op("getHealth"), {}), new AbortController().signal);
    expect(got.error).toBeNull();
    expect(got.exchange).toMatchObject({ status: 200, ok: true, requestId: "req-ok" });
  });

  it("gives back a refusal with its answer, read as the problem it is", async () => {
    fakeServer({ "GET /v1/operator/organizations": problem(403, "forbidden") });
    const got = await tryIt(
      op("listOrganizations"),
      prepared(op("listOrganizations"), {}),
      new AbortController().signal,
    );
    expect(got.exchange?.status).toBe(403);
    expect(got.error).toBeInstanceOf(ApiError);
    expect((got.error as ApiError).code).toBe("forbidden");
  });

  it("asks for the passkey when the server asks, and sends once more", async () => {
    const sent = fakeServer({
      "POST /v1/operator/organizations": [problem(401, "step_up_required"), { status: 201, body: { id: "x" } }],
    });
    const going = tryIt(
      op("createOrganization"),
      prepared(op("createOrganization"), {
        headers: { "X-Launchway-CSRF": "1" },
        body: { name: "Acme", slug: "acme", key: "web-key-1" },
      }),
      new AbortController().signal,
    );
    await tick();
    settleStepUp(true);
    const got = await going;
    expect(sent.map((s) => s.route)).toEqual(["POST /v1/operator/organizations", "POST /v1/operator/organizations"]);
    expect(got.error).toBeNull();
    expect(got.exchange?.status).toBe(201);
  });

  it("keeps the server's answer when the passkey check is closed", async () => {
    fakeServer({ "POST /v1/operator/organizations": problem(401, "step_up_required") });
    const going = tryIt(
      op("createOrganization"),
      prepared(op("createOrganization"), { body: {} }),
      new AbortController().signal,
    );
    await tick();
    settleStepUp(false);
    const got = await going;
    expect(got.error).toBeInstanceOf(StepUpDeclined);
    expect(got.exchange?.status).toBe(401);
  });

  it("says a change refused while the session is good was refused from this address", async () => {
    fakeServer({
      "POST /v1/operator/organizations": problem(401, "unauthenticated"),
      "GET /v1/access/me": { status: 200, body: me },
    });
    const o = op("createOrganization");
    const got = await tryIt(o, prepared(o, { body: {} }), new AbortController().signal);
    expect(got.error).toBeInstanceOf(RefusedHere);
    expect(got.exchange?.status).toBe(401);
  });

  it("ends the session the server refused on a read", async () => {
    fakeServer({ "GET /v1/access/me": [{ status: 200, body: me }, problem(401, "unauthenticated")] });
    await operatorSession.read();
    const got = await tryIt(op("getOperatorMe"), prepared(op("getOperatorMe"), {}), new AbortController().signal);
    expect((got.error as ApiError).kind).toBe("unauthenticated");
    expect(operatorSession.now()).toEqual({ state: "signed-out", why: "ended" });
  });

  it("gives back no answer when the server did not answer", async () => {
    fakeServer({});
    const got = await tryIt(op("getHealth"), prepared(op("getHealth"), {}), new AbortController().signal);
    expect(got.exchange).toBeNull();
    expect((got.error as ApiError).kind).toBe("no_answer");
  });

  it("passes on the page's own stop", async () => {
    fakeServer({});
    const stop = new AbortController();
    stop.abort();
    await expect(tryIt(op("getHealth"), prepared(op("getHealth"), {}), stop.signal)).rejects.toThrow();
  });

  it("refuses an operation that sets this browser's session, though it is no stream, and sends nothing", async () => {
    const was = fakeServer({ "POST /v1/access/sign-out": { status: 200, body: {} } });
    const o = op("signOutOperator");
    await expect(
      tryIt(o, prepared(o, { headers: { "X-Launchway-CSRF": "1" } }), new AbortController().signal),
    ).rejects.toThrow(/does not send signOutOperator/);
    expect(was).toEqual([]);
  });

  it("refuses an address that is not the one the values make, or not the operation's template, and sends nothing", async () => {
    const was = fakeServer({});
    const o = op("echo");
    const made = build(o, fieldsOf(o, ref), { "path:organization": "acme", "body:message": "hi" });
    const moved = { ...made, address: "/v1/organizations/globex/echo" };
    await expect(tryIt(o, moved, new AbortController().signal)).rejects.toThrow(/not the address/);
    const climbed = {
      ...made,
      input: { ...made.input, path: { organization: ".." } },
      address: "/v1/organizations/../echo",
    };
    await expect(tryIt(o, climbed, new AbortController().signal)).rejects.toThrow(/not the address/);
    const refused = build(o, fieldsOf(o, ref), { "path:organization": "..", "body:message": "hi" });
    await expect(tryIt(o, refused, new AbortController().signal)).rejects.toThrow(/cannot be sent/);
    expect(was).toEqual([]);
  });

  it("refuses an operation the page does not send", async () => {
    await expect(tryIt(op("watch"), prepared(op("watch"), {}), new AbortController().signal)).rejects.toThrow(
      /does not send watch/,
    );
  });
});
