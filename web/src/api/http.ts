// The one way the application talks to the server. An operation is called by its id in the contract; its method, address,
// parameters and time limit come from the generated contract module, so no address is written by hand. Every request goes to
// the page's own origin with its cookies, never follows a redirect and is never cached. An answer that is not the operation's
// success is read as a problem document and thrown as an ApiError that carries its kind and the request id.
import { type Operations, operations } from "./contract.gen.ts";
import { readProblem, type Violation } from "./problem.ts";

type OperationId = keyof Operations;

/** The operations answered with one JSON document (or nothing); a stream is opened another way, and a file is fetched by its address. */
export type CallableId = {
  [K in OperationId]: (typeof operations)[K]["answer"] extends "stream" | "bytes" ? never : K;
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

/** settled says whether the server has decided a change: it succeeded or was refused for good. A change that was not answered, that
 * the server could not take or that it is still working on may have been made, so it is sent again under the same Idempotency-Key. */
export function settled(err: unknown): boolean {
  if (!(err instanceof ApiError) || err.status === null) {
    return false;
  }
  return err.status < 500 && err.status !== 408 && err.status !== 409 && err.status !== 429;
}

function seconds(header: string | null): number | null {
  if (header === null || !/^\d+$/.test(header)) {
    return null;
  }
  return Number(header);
}

function parsed(text: string): unknown {
  try {
    return JSON.parse(text);
  } catch {
    return null;
  }
}

/** refusal reads an answer that is not the operation's success: the problem document when it is one, and the request id. */
function refusal(status: number, headers: Headers, text: string, requestId: string | null): ApiError {
  const isProblem = (headers.get("Content-Type") ?? "").startsWith("application/problem+json");
  const problem = isProblem ? readProblem(parsed(text)) : null;
  return new ApiError({
    kind: kinds[status] ?? "failed",
    status,
    code: problem?.code ?? null,
    detail: problem?.detail ?? null,
    requestId: problem?.request_id ?? requestId,
    violations: problem?.violations ?? [],
    retryAfter: seconds(headers.get("Retry-After")),
  });
}

async function failure(res: Response, requestId: string | null): Promise<ApiError> {
  return refusal(res.status, res.headers, await res.text().catch(() => ""), requestId);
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

/** What a request carries besides its method and address, which come from the contract. */
export type RawInput = {
  readonly path?: Readonly<Record<string, string | number>>;
  readonly query?: Readonly<Record<string, string | number | boolean | undefined>>;
  readonly headers?: Readonly<Record<string, string | undefined>>;
  readonly body?: unknown;
};

/** address is an operation's address with the request's path parameters, escaped, and its query. A path value that is empty, "." or ".."
 * is refused: escaping leaves dots as they are, and a browser reads such a segment as another address. */
export function address(path: string, input: RawInput): string {
  let url = path;
  for (const [name, value] of Object.entries(input.path ?? {})) {
    const text = String(value);
    if (text === "" || text === "." || text === "..") {
      throw new RangeError(`the path parameter ${name} cannot be empty, "." or ".."`);
    }
    url = url.replace(`{${name}}`, encodeURIComponent(text));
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
    if (value !== undefined && value !== "") {
      headers.set(name, value);
    }
  }
  // A caller that names the header and gives it empty sends none: an operation that keeps nothing refuses a key.
  if (spec.idempotency !== "none" && !("Idempotency-Key" in (input.headers ?? {}))) {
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
  if (input.body instanceof Uint8Array) {
    // An operation that takes a file: its bytes as they are, their digest in a header the caller sets.
    headers.set("Content-Type", "application/octet-stream");
    init.body = input.body as Uint8Array<ArrayBuffer>;
  } else if (input.body !== undefined) {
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

/** fetched sends the operation and returns the server's answer, or throws the ApiError of a request that was not answered. */
async function fetched(spec: Spec, input: RawInput, signal: AbortSignal | undefined): Promise<Response> {
  // An address that cannot be made is a mistake of the caller, thrown as it is, not an answer that did not come.
  const url = address(spec.path, input);
  try {
    return await fetch(url, request(spec, input, signal));
  } catch (err) {
    if (signal?.aborted === true) {
      throw err;
    }
    throw noAnswer(err instanceof DOMException && err.name === "TimeoutError" ? "timeout" : "no_answer");
  }
}

/** succeeded says whether a status is one the contract gives for success: some operations answer one document under two, as a
 * change made now or made by an earlier request like this one. */
function succeeded(spec: Spec, status: number): boolean {
  const also: readonly number[] = "also" in spec ? spec.also : [];
  return status === spec.status || also.includes(status);
}

async function send(id: OperationId, input: RawInput, signal?: AbortSignal): Promise<Answer<unknown>> {
  const spec = operations[id];
  const res = await fetched(spec, input, signal);
  const requestId = res.headers.get("X-Request-Id");
  if (!succeeded(spec, res.status)) {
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

/** The whole answer to a request, as the server sent it: what a page that shows the exchange itself reads. */
export type Exchange = {
  readonly status: number;
  /** Whether the status is the operation's success in the contract. */
  readonly ok: boolean;
  /** The headers the browser lets the page read, by lower-case name. */
  readonly headers: readonly (readonly [string, string])[];
  readonly text: string;
  readonly requestId: string | null;
  /** The refusal read as call reads it, when the status is not the operation's success. */
  readonly problem: ApiError | null;
};

/** exchange sends an operation as call does, to the same origin with the same rules, and returns the answer whatever its status.
 * Only a request the server did not answer throws. */
export async function exchange(id: CallableId, input: RawInput, signal?: AbortSignal): Promise<Exchange> {
  const spec = operations[id];
  const res = await fetched(spec, input, signal);
  const text = await res.text();
  const requestId = res.headers.get("X-Request-Id");
  const ok = succeeded(spec, res.status);
  return {
    status: res.status,
    ok,
    headers: [...res.headers.entries()].map(([name, value]) => [name.toLowerCase(), value] as const),
    text,
    requestId,
    problem: ok ? null : refusal(res.status, res.headers, text, requestId),
  };
}

/** addressOf is the address exchange sends an operation to with this input: the path of the contract this page was built from,
 * with the input's parameters. */
export function addressOf(id: CallableId, input: RawInput): string {
  return address(operations[id].path, input);
}

/** callable says whether this build of the page has a client for an operation id that it can send as one request: an id of the
 * contract it was built from, not a stream. */
export function callable(id: string): id is CallableId {
  return (
    Object.hasOwn(operations, id) &&
    operations[id as OperationId].answer !== "stream" &&
    operations[id as OperationId].answer !== "bytes"
  );
}
