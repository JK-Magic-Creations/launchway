import { describe, expect, it, vi } from "vitest";
import { ApiError, addressOf, call, callable, exchange } from "./http.ts";
import { fakeServer } from "./testing.server.ts";

type Sent = { url: string; init: RequestInit };

function answer(
  status: number,
  body: unknown,
  headers: Record<string, string> = {},
): (url: string, init: RequestInit) => Promise<Response> {
  return () =>
    Promise.resolve(new Response(typeof body === "string" ? body : JSON.stringify(body), { status, headers }));
}

function server(reply: (url: string, init: RequestInit) => Promise<Response>): Sent[] {
  const sent: Sent[] = [];
  vi.stubGlobal("fetch", (url: string, init: RequestInit) => {
    sent.push({ url, init });
    return reply(url, init);
  });
  return sent;
}

function problem(status: number, code: string, extra: Record<string, unknown> = {}) {
  return answer(
    status,
    { type: `urn:launchway:problem:${code}`, title: code, status, code, request_id: "req-problem", ...extra },
    { "Content-Type": "application/problem+json", "X-Request-Id": "req-header" },
  );
}

async function failure(p: Promise<unknown>): Promise<ApiError> {
  const err = await p.then(
    () => null,
    (e: unknown) => e,
  );
  if (!(err instanceof ApiError)) {
    throw new Error(`expected an ApiError, got ${String(err)}`);
  }
  return err;
}

describe("address", () => {
  it.each(["", ".", ".."])("refuses the path value %j, which a browser would read as another address", (value) => {
    expect(() =>
      addressOf("gitGetCommit", { path: { organization: "acme", repository: "payments", commit: value } }),
    ).toThrow(/cannot be empty/);
  });

  it("escapes a value that holds dots and slashes", () => {
    expect(
      addressOf("gitGetCommit", { path: { organization: "acme", repository: "payments", commit: "a/../b" } }),
    ).toBe("/v1/organizations/acme/git/repositories/payments/commits/a%2F..%2Fb");
  });

  it("throws before any request is sent", async () => {
    const sent = server(answer(200, {}));
    await expect(
      call("gitGetCommit", { path: { organization: "acme", repository: "payments", commit: ".." }, query: {} }),
    ).rejects.toThrow(/cannot be empty/);
    expect(sent).toHaveLength(0);
  });
});

describe("call", () => {
  it("sends a read to the page's own origin with its cookies, never cached, never redirected", async () => {
    const sent = server(answer(200, { status: "ok" }, { "X-Request-Id": "req-1" }));
    await expect(call("getHealth", {})).resolves.toEqual({ data: { status: "ok" }, requestId: "req-1" });
    expect(sent).toHaveLength(1);
    const [{ url, init }] = sent as [Sent];
    expect(url).toBe("/v1/health");
    expect(init).toMatchObject({
      method: "GET",
      credentials: "same-origin",
      mode: "same-origin",
      redirect: "error",
      cache: "no-store",
    });
    const headers = init.headers as Headers;
    expect(headers.get("Accept")).toBe("application/json, application/problem+json");
    expect(headers.has("Idempotency-Key")).toBe(false);
    expect(init.body).toBeUndefined();
  });

  it("fills the path parameters, escaped, and sends a body with an idempotency key", async () => {
    const sent = server(answer(200, { message: "hi", organization: "a b", principal: "p" }));
    await call("echo", { path: { organization: "a b" }, headers: {}, body: { message: "hi" } });
    const [{ url, init }] = sent as [Sent];
    expect(url).toBe("/v1/organizations/a%20b/echo");
    expect(init.method).toBe("POST");
    expect(init.body).toBe('{"message":"hi"}');
    const headers = init.headers as Headers;
    expect(headers.get("Content-Type")).toBe("application/json");
    expect(headers.get("Idempotency-Key")).toMatch(/^[0-9a-f-]{36}$/);
  });

  it("keeps an idempotency key the caller chose", async () => {
    const sent = server(answer(200, { message: "hi", organization: "acme", principal: "p" }));
    await call("echo", {
      path: { organization: "acme" },
      headers: { "Idempotency-Key": "chosen-key" },
      body: { message: "hi" },
    });
    const [{ init }] = sent as [Sent];
    expect((init.headers as Headers).get("Idempotency-Key")).toBe("chosen-key");
  });

  it.each([
    [400, "invalid"],
    [401, "unauthenticated"],
    [403, "forbidden"],
    [404, "not_found"],
    [408, "timeout"],
    [409, "conflict"],
    [410, "not_found"],
    [422, "unprocessable"],
    [429, "rate_limited"],
    [500, "failed"],
    [503, "unavailable"],
    [504, "timeout"],
  ] as const)("reads an answer of %i as %s, with the problem's request id", async (status, kind) => {
    server(problem(status, "x", { detail: "what happened" }));
    const err = await failure(call("getReadiness", {}));
    expect(err).toMatchObject({ kind, status, code: "x", detail: "what happened", requestId: "req-problem" });
    expect(err.message).toBe(`${kind} (${status})`);
  });

  it("reads the violations and when to try again", async () => {
    server(
      answer(
        429,
        {
          type: "t",
          title: "t",
          status: 429,
          code: "rate_limited",
          request_id: "r",
          violations: [{ pointer: "/m", message: "long" }],
        },
        { "Content-Type": "application/problem+json", "Retry-After": "7" },
      ),
    );
    const err = await failure(call("getReadiness", {}));
    expect(err.violations).toEqual([{ pointer: "/m", message: "long" }]);
    expect(err.retryAfter).toBe(7);
  });

  it("keeps the header's request id when the answer is not a problem document", async () => {
    server(
      answer(502, "<html>bad gateway</html>", {
        "Content-Type": "text/html",
        "X-Request-Id": "req-h",
        "Retry-After": "soon",
      }),
    );
    const err = await failure(call("getReadiness", {}));
    expect(err).toMatchObject({
      kind: "failed",
      status: 502,
      code: null,
      detail: null,
      requestId: "req-h",
      retryAfter: null,
    });
  });

  it("reads a problem body that is not JSON as no problem", async () => {
    server(answer(503, "not json", { "Content-Type": "application/problem+json" }));
    const err = await failure(call("getReadiness", {}));
    expect(err).toMatchObject({ kind: "unavailable", code: null, requestId: null });
  });

  it("refuses a success whose body is not JSON", async () => {
    server(answer(200, "not json", { "X-Request-Id": "req-2" }));
    const err = await failure(call("getHealth", {}));
    expect(err).toMatchObject({ kind: "failed", status: 200, requestId: "req-2" });
  });

  it("says the server did not answer when the request could not be made", async () => {
    server(() => Promise.reject(new TypeError("Failed to fetch")));
    const err = await failure(call("getHealth", {}));
    expect(err).toMatchObject({ kind: "no_answer", status: null, requestId: null, violations: [], retryAfter: null });
  });

  it("says the server took too long when the time limit ran out", async () => {
    server(() => Promise.reject(new DOMException("timed out", "TimeoutError")));
    expect((await failure(call("getHealth", {}))).kind).toBe("timeout");
  });

  it("passes on the caller's own stop", async () => {
    const stop = new AbortController();
    stop.abort();
    const reason = new DOMException("stopped", "AbortError");
    server(() => Promise.reject(reason));
    await expect(call("getHealth", {}, stop.signal)).rejects.toBe(reason);
  });
});

describe("exchange", () => {
  it("sends an operation as call does and gives the whole answer: status, headers, text and request id", async () => {
    const sent = server(answer(200, { id: "x" }, { "Content-Type": "application/json", "X-Request-Id": "req-3" }));
    const got = await exchange("echo", {
      path: { organization: "acme" },
      query: { left: undefined },
      headers: { "X-Launchway-CSRF": "1" },
      body: { message: "hi" },
    });
    const [{ url, init }] = sent as [Sent];
    expect(url).toBe("/v1/organizations/acme/echo");
    expect(init).toMatchObject({ method: "POST", credentials: "same-origin", redirect: "error", cache: "no-store" });
    expect((init.headers as Headers).get("X-Launchway-CSRF")).toBe("1");
    expect((init.headers as Headers).get("Idempotency-Key")).toMatch(/^[0-9a-f-]{36}$/);
    expect(got).toMatchObject({ status: 200, ok: true, text: '{"id":"x"}', requestId: "req-3", problem: null });
    expect(got.headers).toContainEqual(["x-request-id", "req-3"]);
  });

  it("reads an answer of another success status as not the operation's success", async () => {
    server(answer(201, { status: "ok" }));
    const got = await exchange("getHealth", {});
    expect(got).toMatchObject({ status: 201, ok: false, requestId: null, problem: { kind: "failed", status: 201 } });
  });

  it("reads a refusal into the same ApiError call throws, with its violations", async () => {
    server(problem(422, "unprocessable", { violations: [{ pointer: "/name", message: "is too long" }], detail: "no" }));
    const got = await exchange("getHealth", {});
    expect(got.ok).toBe(false);
    expect(got.problem).toMatchObject({
      kind: "unprocessable",
      status: 422,
      code: "unprocessable",
      requestId: "req-problem",
      violations: [{ pointer: "/name", message: "is too long" }],
    });
    expect(got.text).toContain('"code":"unprocessable"');
  });

  it("says the server did not answer when the request could not be made", async () => {
    server(() => Promise.reject(new TypeError("Failed to fetch")));
    const err = await failure(exchange("getHealth", {}));
    expect(err.kind).toBe("no_answer");
  });
});

describe("addressOf", () => {
  it("is the address exchange sends to", async () => {
    const input = { path: { organization: "a/b" }, headers: { "X-Launchway-CSRF": "1" }, body: { message: "hi" } };
    expect(addressOf("echo", input)).toBe("/v1/organizations/a%2Fb/echo");
    const sent = fakeServer({ "POST /v1/organizations/a%2Fb/echo": { status: 200, body: {} } });
    await exchange("echo", input);
    expect(sent.map((s) => s.route)).toEqual([`POST ${addressOf("echo", input)}`]);
  });
});

describe("callable", () => {
  it("knows the operations this build can send as one request, and no other", () => {
    expect(callable("getHealth")).toBe(true);
    expect(callable("watch")).toBe(false);
    expect(callable("notAnOperation")).toBe(false);
    expect(callable("toString")).toBe(false);
  });
});
