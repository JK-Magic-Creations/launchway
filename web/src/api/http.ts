// The one way the application talks to the server. An operation is called by its id in the contract; its method, address,
// parameters and time limit come from the generated contract module, so no address is written by hand. Every request goes to
// the page's own origin with its cookies, never follows a redirect and is never cached. An answer that is not the operation's
// success is read as a problem document and thrown as an ApiError that carries its kind and the request id.
import { type Operations, operations } from "./contract.gen.ts";
import { readProblem, type Violation } from "./problem.ts";

type OperationId = keyof Operations;

/** The operations answered with one JSON document (or nothing); a stream is opened another way. */
export type CallableId = {
  [K in OperationId]: (typeof operations)[K]["answer"] extends "stream" ? never : K;
}[OperationId];

type Empty = Record<string, never>;
/** Nothing more to send: unlike Empty, it leaves room for the parameters beside it. */
type NoBody = Record<never, never>;
type Part = "path" | "query" | "headers";

/** What a call of K sends: the parameters the operation declares, and its body when it takes one. */
export type Input<K extends OperationId> = {
  readonly [P in Part as Operations[K][P] extends Empty ? never : P]: Operations[K][P];
} & (Operations[K]["body"] extends undefined ? NoBody : { readonly body: Operations[K]["body"] });

/** An answer: the document, and the id the server gave the request. */
export type Answer<T> = { readonly data: T; readonly requestId: string | null };

/** How a call failed. Each kind is shown differently. */
export type ErrorKind =
  | "invalid"
  | "unauthenticated"
  | "forbidden"
  | "not_found"
  | "conflict"
  | "unprocessable"
  | "rate_limited"
  | "unavailable"
  | "timeout"
  | "failed"
  | "no_answer";

const kinds: Readonly<Record<number, ErrorKind>> = {
  400: "invalid",
  401: "unauthenticated",
  403: "forbidden",
  404: "not_found",
  408: "timeout",
  409: "conflict",
  410: "not_found",
  422: "unprocessable",
  429: "rate_limited",
  503: "unavailable",
  504: "timeout",
};

type ErrorFields = {
  readonly kind: ErrorKind;
  readonly status: number | null;
  readonly code: string | null;
  readonly detail: string | null;
  readonly requestId: string | null;
  readonly violations: readonly Violation[];
  readonly retryAfter: number | null;
};

/** ApiError is a call that did not succeed: the server's problem document when it sent one, and always the request id it gave. */
export class ApiError extends Error {
  readonly kind: ErrorKind;
  readonly status: number | null;
  readonly code: string | null;
  readonly detail: string | null;
  readonly requestId: string | null;
  readonly violations: readonly Violation[];
  readonly retryAfter: number | null;

  constructor(fields: ErrorFields) {
    super(`${fields.kind}${fields.status === null ? "" : ` (${fields.status})`}`);
    this.name = "ApiError";
    this.kind = fields.kind;
    this.status = fields.status;
    this.code = fields.code;
    this.detail = fields.detail;
    this.requestId = fields.requestId;
    this.violations = fields.violations;
    this.retryAfter = fields.retryAfter;
  }
}

function seconds(header: string | null): number | null {
  if (header === null || !/^\d+$/.test(header)) {
    return null;
  }
  return Number(header);
}

async function failure(res: Response, requestId: string | null): Promise<ApiError> {
  const isProblem = (res.headers.get("Content-Type") ?? "").startsWith("application/problem+json");
  const problem = isProblem ? readProblem(await res.json().catch(() => null)) : null;
  return new ApiError({
    kind: kinds[res.status] ?? "failed",
    status: res.status,
    code: problem?.code ?? null,
    detail: problem?.detail ?? null,
    requestId: problem?.request_id ?? requestId,
    violations: problem?.violations ?? [],
    retryAfter: seconds(res.headers.get("Retry-After")),
  });
}

function noAnswer(kind: "no_answer" | "timeout"): ApiError {
  return new ApiError({
    kind,
    status: null,
    code: null,
    detail: null,
    requestId: null,
    violations: [],
    retryAfter: null,
  });
}

type RawInput = {
  readonly path?: Readonly<Record<string, string | number>>;
  readonly query?: Readonly<Record<string, string | number | boolean | undefined>>;
  readonly headers?: Readonly<Record<string, string | undefined>>;
  readonly body?: unknown;
};

function address(path: string, input: RawInput): string {
  let url = path;
  for (const [name, value] of Object.entries(input.path ?? {})) {
    url = url.replace(`{${name}}`, encodeURIComponent(String(value)));
  }
  const query = new URLSearchParams();
  for (const [name, value] of Object.entries(input.query ?? {})) {
    if (value !== undefined) {
      query.set(name, String(value));
    }
  }
  const search = query.toString();
  return search === "" ? url : `${url}?${search}`;
}

/** The margin over the operation's own time limit before the client stops waiting: the server answers first. */
const graceMs = 2000;

type Spec = (typeof operations)[OperationId];

/** request makes what fetch is given: the page's own origin with its cookies, no redirect, no cache, the contract's time limit. */
function request(spec: Spec, input: RawInput, signal: AbortSignal | undefined): RequestInit {
  const headers = new Headers({ Accept: "application/json, application/problem+json" });
  for (const [name, value] of Object.entries(input.headers ?? {})) {
    if (value !== undefined) {
      headers.set(name, value);
    }
  }
  if (spec.idempotency !== "none" && !headers.has("Idempotency-Key")) {
    headers.set("Idempotency-Key", crypto.randomUUID());
  }
  const limit = AbortSignal.timeout(spec.timeoutMs + graceMs);
  const init: RequestInit = {
    method: spec.method,
    headers,
    credentials: "same-origin",
    mode: "same-origin",
    redirect: "error",
    cache: "no-store",
    signal: signal === undefined ? limit : AbortSignal.any([signal, limit]),
  };
  if (input.body !== undefined) {
    headers.set("Content-Type", "application/json");
    init.body = JSON.stringify(input.body);
  }
  return init;
}

/** document reads the success answer of an operation. */
async function document(spec: Spec, res: Response, requestId: string | null): Promise<Answer<unknown>> {
  // A contract may declare an answer with no document (204); the operations of this contract all send one today.
  const answer: string = spec.answer;
  if (answer === "none") {
    return { data: undefined, requestId };
  }
  try {
    return { data: await res.json(), requestId };
  } catch {
    throw new ApiError({
      kind: "failed",
      status: res.status,
      code: null,
      detail: "The answer was not the JSON document the contract describes.",
      requestId,
      violations: [],
      retryAfter: null,
    });
  }
}

async function send(id: OperationId, input: RawInput, signal?: AbortSignal): Promise<Answer<unknown>> {
  const spec = operations[id];
  let res: Response;
  try {
    res = await fetch(address(spec.path, input), request(spec, input, signal));
  } catch (err) {
    if (signal?.aborted === true) {
      throw err;
    }
    throw noAnswer(err instanceof DOMException && err.name === "TimeoutError" ? "timeout" : "no_answer");
  }
  const requestId = res.headers.get("X-Request-Id");
  if (res.status !== spec.status) {
    throw await failure(res, requestId);
  }
  return document(spec, res, requestId);
}

/** call sends the operation id with its input and returns its answer, or throws an ApiError. */
export async function call<K extends CallableId>(
  id: K,
  input: Input<K>,
  signal?: AbortSignal,
): Promise<Answer<Operations[K]["result"]>> {
  const answer = await send(id, input, signal);
  // The server answers each operation with its contract's document; the generated type is that document.
  return answer as Answer<Operations[K]["result"]>;
}
