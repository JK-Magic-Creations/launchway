// The test server of the browser gate, and nothing else: it is never built into the application and never shipped. It serves
// a built application with the headers of security-headers.json, and answers the operations of the contract with the contract's
// own examples (and the contract document itself for getContract, as the real server does). A scenario can make an operation
// answer one of its declared error statuses instead, with that response's example, or one of the error codes the operation
// declares, with the problem document the server builds for it from the contract's catalogue. The browser gate can change the
// scenario while the server runs, as a real server's answers change with its state. Nothing it answers comes from anywhere but
// the contract: a scenario the contract does not declare for an operation is refused when it is set, and a request without a
// header the operation requires is refused and recorded. The server of this repository does not serve the application yet;
// this stands in only for the browser gate, until the composed server can be started by it.
import { randomUUID } from "node:crypto";
import { readFileSync, statSync } from "node:fs";
import { createServer, type IncomingMessage, type ServerResponse } from "node:http";
import type { AddressInfo } from "node:net";
import path from "node:path";
import { parse } from "yaml";
import { contractPath, webRoot } from "./lib.ts";

type Obj = Readonly<Record<string, unknown>>;

function isObj(v: unknown): v is Obj {
  return typeof v === "object" && v !== null && !Array.isArray(v);
}

function member(o: unknown, key: string): unknown {
  return isObj(o) ? o[key] : undefined;
}

type Policy = {
  readonly contentSecurityPolicy: Readonly<Record<string, readonly string[]>>;
  readonly headers: Readonly<Record<string, string>>;
  readonly cache: Readonly<Record<string, string>>;
};

/** policy reads web/security-headers.json. */
export function policy(): Policy {
  return JSON.parse(readFileSync(path.join(webRoot, "security-headers.json"), "utf8")) as Policy;
}

/** cspHeader is the Content-Security-Policy header of the policy. */
function cspHeader(p: Policy): string {
  return Object.entries(p.contentSecurityPolicy)
    .map(([directive, sources]) => `${directive} ${sources.join(" ")}`)
    .join("; ");
}

const types: Readonly<Record<string, string>> = {
  ".html": "text/html; charset=utf-8",
  ".js": "text/javascript; charset=utf-8",
  ".css": "text/css; charset=utf-8",
  ".svg": "image/svg+xml",
};

type Route = { readonly id: string; readonly method: string; readonly pattern: RegExp; readonly op: Obj };

function routes(contract: Obj): Route[] {
  const out: Route[] = [];
  const paths = member(contract, "paths");
  for (const [p, item] of Object.entries(isObj(paths) ? paths : {})) {
    for (const [method, op] of Object.entries(isObj(item) ? item : {})) {
      const id = member(op, "operationId");
      if (isObj(op) && typeof id === "string") {
        const pattern = new RegExp(`^${p.replace(/\{[^}]+\}/g, "[^/]+")}$`);
        out.push({ id, method: method.toUpperCase(), pattern, op });
      }
    }
  }
  return out;
}

/** An answer of the test server: a status, its media type, its body and its headers. */
type Reply = {
  readonly status: number;
  readonly type: string;
  readonly body: unknown;
  readonly headers: Readonly<Record<string, string>>;
};

function component(contract: Obj, kind: string, v: unknown): unknown {
  const ref = member(v, "$ref");
  return typeof ref === "string" ? member(member(member(contract, "components"), kind), ref.split("/").pop() ?? "") : v;
}

// headers are the headers a response declares that the contract bounds from below: each is sent at its least value (a
// Retry-After of one second), so that the browser sees every header the response carries.
function headers(contract: Obj, response: unknown): Record<string, string> {
  const out: Record<string, string> = {};
  const declared = member(response, "headers");
  for (const [name, h] of Object.entries(isObj(declared) ? declared : {})) {
    const least = member(member(component(contract, "headers", h), "schema"), "minimum");
    if (typeof least === "number") {
      out[name] = String(least);
    }
  }
  return out;
}

function example(contract: Obj, response: unknown, status: number): Reply {
  const r = component(contract, "responses", response);
  const content = member(r, "content");
  for (const [type, media] of Object.entries(isObj(content) ? content : {})) {
    return { status, type, body: member(media, "example"), headers: headers(contract, r) };
  }
  return { status, type: "", body: undefined, headers: headers(contract, r) };
}

/** What a scenario makes an operation answer instead of its success: a declared status, or an error code the operation
 * declares. A list is answered in turn, and the success after it. */
type Answer = number | string;

/** A scenario: what operations answer instead of their success. */
export type Scenario = Readonly<Record<string, Answer | readonly Answer[]>>;

// problem builds the problem document of an error code as the server does: type, title and status from the catalogue, the
// code, and the request id.
function problem(contract: Obj, route: Route, code: string): Reply {
  const spec = member(member(contract, "x-launchway-errors"), code);
  const status = member(spec, "status");
  const codes = member(route.op, "x-launchway-error-codes");
  const declaredByOp = Array.isArray(codes) && codes.includes(code);
  if (!isObj(spec) || typeof status !== "number" || !(declaredByOp || member(spec, "universal") === true)) {
    throw new Error(`the scenario makes ${route.id} answer ${code}, which its contract does not declare`);
  }
  const response = member(member(route.op, "responses"), String(status));
  if (response === undefined) {
    throw new Error(
      `the scenario makes ${route.id} answer ${code}, whose status ${status} its contract does not declare`,
    );
  }
  const body = {
    type: `urn:launchway:problem:${code}`,
    title: member(spec, "title"),
    status,
    code,
    request_id: randomUUID(),
  };
  return {
    status,
    type: "application/problem+json",
    body,
    headers: headers(contract, component(contract, "responses", response)),
  };
}

function success(contract: Obj, route: Route): Reply {
  if (route.id === "getContract") {
    return { status: 200, type: "application/json", body: contract, headers: {} };
  }
  const responses = member(route.op, "responses");
  const status = Object.keys(isObj(responses) ? responses : {}).find((s) => s.startsWith("2")) ?? "200";
  return example(contract, member(responses, status), Number(status));
}

function answer(contract: Obj, route: Route, a: Answer): Reply {
  if (typeof a === "string") {
    return problem(contract, route, a);
  }
  const declared = member(member(route.op, "responses"), String(a));
  if (declared === undefined) {
    throw new Error(`the scenario makes ${route.id} answer ${a}, which its contract does not declare`);
  }
  return example(contract, declared, a);
}

// required are the headers an operation requires, each with the values its schema allows (none listed: any).
function required(contract: Obj, op: Obj): { readonly name: string; readonly values: readonly unknown[] | null }[] {
  const params = member(op, "parameters");
  return (Array.isArray(params) ? params : [])
    .map((p) => component(contract, "parameters", p))
    .filter((p) => member(p, "in") === "header" && member(p, "required") === true)
    .map((p) => {
      const values = member(member(p, "schema"), "enum");
      return { name: String(member(p, "name")), values: Array.isArray(values) ? values : null };
    });
}

/** What the test server answers: the scenario, checked against the contract when it is set. A single answer is given every
 * time; a list is given in turn, and then the success. */
class Answers {
  private left = new Map<string, { readonly list: Answer[]; readonly repeat: boolean }>();

  private readonly contract: Obj;
  private readonly all: readonly Route[];

  constructor(contract: Obj, all: readonly Route[]) {
    this.contract = contract;
    this.all = all;
  }

  set(scenario: Scenario): void {
    const left = new Map<string, { readonly list: Answer[]; readonly repeat: boolean }>();
    for (const [id, a] of Object.entries(scenario)) {
      const route = this.all.find((r) => r.id === id);
      if (route === undefined) {
        throw new Error(`the scenario names ${id}, which the contract does not have`);
      }
      const list: Answer[] = Array.isArray(a) ? [...a] : [a as Answer];
      for (const one of list) {
        answer(this.contract, route, one);
      }
      left.set(id, { list, repeat: !Array.isArray(a) });
    }
    this.left = left;
  }

  next(route: Route): Reply {
    const planned = this.left.get(route.id);
    const a = planned === undefined ? undefined : planned.repeat ? planned.list[0] : planned.list.shift();
    return a === undefined ? success(this.contract, route) : answer(this.contract, route, a);
  }
}

function api(
  contract: Obj,
  all: readonly Route[],
  answers: Answers,
  refused: string[],
  req: IncomingMessage,
  res: ServerResponse,
  url: URL,
): void {
  const route = all.find((r) => r.method === req.method && r.pattern.test(url.pathname));
  let r: Reply;
  if (route === undefined) {
    r = example(contract, { $ref: "#/components/responses/NotFound" }, 404);
  } else {
    const missing = required(contract, route.op).filter(
      (h) =>
        req.headers[h.name.toLowerCase()] === undefined ||
        (h.values !== null && !h.values.includes(req.headers[h.name.toLowerCase()])),
    );
    if (missing.length > 0) {
      refused.push(
        `${route.id} was sent without the header ${missing.map((h) => h.name).join(", ")} as its contract requires it`,
      );
      r = example(contract, { $ref: "#/components/responses/BadRequest" }, 400);
    } else {
      r = answers.next(route);
    }
  }
  const problemId = member(r.body, "request_id");
  res.setHeader("X-Request-Id", typeof problemId === "string" ? problemId : randomUUID());
  const fixed = member(contract, "x-launchway-headers");
  for (const [k, v] of Object.entries(isObj(fixed) ? fixed : {})) {
    res.setHeader(k, String(v));
  }
  for (const [k, v] of Object.entries(r.headers)) {
    res.setHeader(k, v);
  }
  if (r.type !== "") {
    res.setHeader("Content-Type", r.type);
  }
  res.writeHead(r.status);
  res.end(r.type.includes("json") ? JSON.stringify(r.body) : String(r.body ?? ""));
}

function file(dist: string, p: Policy, res: ServerResponse, url: URL): void {
  let rel = decodeURIComponent(url.pathname).replace(/^\/+/, "");
  let full = path.join(dist, rel);
  if (rel === "" || !full.startsWith(dist) || !statSync(full, { throwIfNoEntry: false })?.isFile()) {
    rel = "index.html";
    full = path.join(dist, rel);
  }
  res.setHeader("Content-Security-Policy", cspHeader(p));
  for (const [k, v] of Object.entries(p.headers)) {
    res.setHeader(k, v);
  }
  const cache =
    rel === "index.html" ? p.cache["index.html"] : rel.startsWith("assets/") ? p.cache["assets/"] : p.cache.other;
  res.setHeader("Cache-Control", cache ?? "no-cache");
  res.setHeader("Content-Type", types[path.extname(rel)] ?? "application/octet-stream");
  res.writeHead(200);
  res.end(readFileSync(full));
}

/** A running test server: its address, the scenario to answer from now on, and the requests it refused. */
type Running = {
  readonly url: string;
  readonly answer: (scenario: Scenario) => void;
  readonly refused: readonly string[];
  readonly close: () => Promise<void>;
};

/** serve starts the test server on a free port of the loopback address. A scenario the contract does not declare is refused. */
export async function serve(dist: string, scenario: Scenario = {}): Promise<Running> {
  const contract = parse(readFileSync(contractPath, "utf8")) as Obj;
  const all = routes(contract);
  const answers = new Answers(contract, all);
  answers.set(scenario);
  const refused: string[] = [];
  const p = policy();
  const server = createServer((req, res) => {
    const url = new URL(req.url ?? "/", "http://localhost");
    if (url.pathname.startsWith("/v1/")) {
      api(contract, all, answers, refused, req, res, url);
    } else {
      file(path.resolve(dist), p, res, url);
    }
  });
  await new Promise<void>((resolve) => server.listen(0, "127.0.0.1", resolve));
  const { port } = server.address() as AddressInfo;
  return {
    url: `http://127.0.0.1:${port}`,
    answer: (next) => answers.set(next),
    refused,
    close: () => new Promise<void>((resolve) => server.close(() => resolve())),
  };
}
