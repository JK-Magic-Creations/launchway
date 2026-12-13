// For tests only: a fake of the server behind fetch. Each route ("METHOD /path") answers its replies in turn, the last one
// again once they run out; a route with none fails the test. What was sent is recorded.
import { vi } from "vitest";

/** An answer of the fake server. */
export type Reply = { readonly status: number; readonly body?: unknown; readonly retryAfter?: number };

/** A request the fake server received. */
type Sent = { readonly route: string; readonly headers: Headers; readonly body: unknown };

/** problem is a problem document of the code, the way the server builds one, with a request id. */
export function problem(status: number, code: string, retryAfter?: number): Reply {
  const body = { type: `urn:launchway:problem:${code}`, title: code, status, code, request_id: `req-${code}` };
  return retryAfter === undefined ? { status, body } : { status, body, retryAfter };
}

function response(r: Reply): Response {
  const headers = new Headers({ "X-Request-Id": "req-ok" });
  if (r.retryAfter !== undefined) {
    headers.set("Retry-After", String(r.retryAfter));
  }
  if (r.body === undefined) {
    return new Response(null, { status: r.status, headers });
  }
  headers.set("Content-Type", r.status >= 400 ? "application/problem+json" : "application/json");
  return new Response(JSON.stringify(r.body), { status: r.status, headers });
}

/** fakeServer puts the fake in place of fetch and returns what it receives. */
export function fakeServer(routes: Readonly<Record<string, Reply | readonly Reply[]>>): Sent[] {
  const sent: Sent[] = [];
  const left = new Map(Object.entries(routes).map(([k, v]) => [k, Array.isArray(v) ? [...v] : [v as Reply]]));
  vi.stubGlobal("fetch", (url: string, init: RequestInit) => {
    const route = `${init.method ?? "GET"} ${url}`;
    sent.push({
      route,
      headers: new Headers(init.headers),
      body: typeof init.body === "string" ? JSON.parse(init.body) : undefined,
    });
    const replies = left.get(route);
    const next = replies === undefined ? undefined : replies.length > 1 ? replies.shift() : replies[0];
    if (next === undefined) {
      return Promise.reject(new Error(`the fake server has no answer for ${route}`));
    }
    return Promise.resolve(response(next));
  });
  return sent;
}
