// The test server of the browser gate, and nothing else: it is never built into the application and never shipped. It serves
// a built application with the headers of security-headers.json, and answers the operations of the contract with the contract's
// own examples (and the contract document itself for getContract, as the real server does). A scenario can make an operation
// answer one of its declared error statuses instead, with that response's example, or one of the error codes the operation
// declares, with the problem document the server builds for it from the contract's catalog. The browser gate can change the
// scenario while the server runs, as a real server's answers change with its state. Nothing it answers comes from anywhere but
// the contract: a scenario the contract does not declare for an operation is refused when it is set. A request is checked as
// the server checks it, and one the server would refuse is refused and recorded: a change that needs a session must come
// from the page's own origin with the header against forged requests (the server answers 401, as it does for an ended
// session), and its path, headers, cookies and body must be what the operation declares (400). The browser gate runs where
// there is no database, so it cannot start the server of this repository; this keeps to the server's rules for the files
// (cmd/server/web.go): an unknown path gets the page only when the browser is opening a page, never under /v1 or /assets/ and
// never for a name with an extension, and everything else that is missing is a 404. The server's own tests check it against the
// same headers file.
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
  ".woff2": "font/woff2",
};

type Route = {
  readonly id: string;
  readonly method: string;
  readonly pattern: RegExp;
  readonly names: readonly string[];
  readonly op: Obj;
};

function routes(contract: Obj): Route[] {
  const out: Route[] = [];
  const paths = member(contract, "paths");
  for (const [p, item] of Object.entries(isObj(paths) ? paths : {})) {
    for (const [method, op] of Object.entries(isObj(item) ? item : {})) {
      const id = member(op, "operationId");
      if (isObj(op) && typeof id === "string") {
        const pattern = new RegExp(`^${p.replace(/\{[^}]+\}/g, "([^/]+)")}$`);
        const names = [...p.matchAll(/\{([^}]+)\}/g)].map((m) => m[1] ?? "");
        out.push({ id, method: method.toUpperCase(), pattern, names, op });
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

// example is the answer a response declares: its example, or, when it names several, the one named (by default "default").
// A name the response does not declare is refused, as an undeclared answer is.
function example(contract: Obj, response: unknown, status: number, name = "default"): Reply {
  const r = component(contract, "responses", response);
  const content = member(r, "content");
  for (const [type, media] of Object.entries(isObj(content) ? content : {})) {
    const named = member(media, "examples");
    if (!isObj(named)) {
      if (name !== "default") {
        throw new Error(`the scenario names the example ${name}, which a response with one example does not have`);
      }
      return { status, type, body: member(media, "example"), headers: headers(contract, r) };
    }
    const chosen = member(named, name);
    if (!isObj(chosen)) {
      throw new Error(`the scenario names the example ${name}, which its contract does not declare`);
    }
    return { status, type, body: member(chosen, "value"), headers: headers(contract, r) };
  }
  return { status, type: "", body: undefined, headers: headers(contract, r) };
}

/** What a scenario makes an operation answer instead of its usual success: a declared status, an error code the operation
 * declares, or another example its success declares by name. A list is answered in turn, and the success after it. */
type Answer = number | string | { readonly example: string };

/** A scenario: what operations answer instead of their success. */
export type Scenario = Readonly<Record<string, Answer | readonly Answer[]>>;

// problem builds the problem document of an error code as the server does: type, title and status from the catalog, the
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
  return { ...refusal(contract, code), headers: headers(contract, component(contract, "responses", response)) };
}

// refusal is the problem document the server sends when it refuses a request before the operation runs, with a universal
// code, whether or not the operation lists the status.
function refusal(contract: Obj, code: string): Reply {
  const spec = member(member(contract, "x-launchway-errors"), code);
  const status = Number(member(spec, "status"));
  const body = {
    type: `urn:launchway:problem:${code}`,
    title: member(spec, "title"),
    status,
    code,
    request_id: randomUUID(),
  };
  return { status, type: "application/problem+json", body, headers: {} };
}

function success(contract: Obj, route: Route, name = "default"): Reply {
  if (route.id === "getContract") {
    return { status: 200, type: "application/json", body: contract, headers: {} };
  }
  const responses = member(route.op, "responses");
  const status = Object.keys(isObj(responses) ? responses : {}).find((s) => s.startsWith("2")) ?? "200";
  return example(contract, member(responses, status), Number(status), name);
}

function answer(contract: Obj, route: Route, a: Answer): Reply {
  if (typeof a === "string") {
    return problem(contract, route, a);
  }
  if (typeof a === "object") {
    return success(contract, route, a.example);
  }
  const declared = member(member(route.op, "responses"), String(a));
  if (declared === undefined) {
    throw new Error(`the scenario makes ${route.id} answer ${a}, which its contract does not declare`);
  }
  return example(contract, declared, a);
}

// parameters are an operation's parameters, each read from its component.
function parameters(contract: Obj, op: Obj): Obj[] {
  const params = member(op, "parameters");
  return (Array.isArray(params) ? params : []).map((p) => component(contract, "parameters", p)).filter(isObj);
}

const uuid = /^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/i;

function typeOf(v: unknown): string {
  if (v === null) {
    return "null";
  }
  if (Array.isArray(v)) {
    return "array";
  }
  if (typeof v === "number") {
    return Number.isInteger(v) ? "integer" : "number";
  }
  return typeof v;
}

function typeFits(declared: unknown, v: unknown): boolean {
  const kinds = Array.isArray(declared) ? declared : [declared];
  const actual = typeOf(v);
  return kinds.some((k) => k === actual || (k === "number" && actual === "integer"));
}

function checkString(schema: Obj, v: string, at: string, out: string[]): void {
  const min = member(schema, "minLength");
  const max = member(schema, "maxLength");
  const pattern = member(schema, "pattern");
  if (typeof min === "number" && v.length < min) {
    out.push(`${at} is shorter than ${min}`);
  }
  if (typeof max === "number" && v.length > max) {
    out.push(`${at} is longer than ${max}`);
  }
  if (typeof pattern === "string" && !new RegExp(pattern, "u").test(v)) {
    out.push(`${at} does not match ${pattern}`);
  }
  if (member(schema, "format") === "uuid" && !uuid.test(v)) {
    out.push(`${at} is not a UUID`);
  }
}

function checkNumber(schema: Obj, v: number, at: string, out: string[]): void {
  const min = member(schema, "minimum");
  const max = member(schema, "maximum");
  if (typeof min === "number" && v < min) {
    out.push(`${at} is less than ${min}`);
  }
  if (typeof max === "number" && v > max) {
    out.push(`${at} is more than ${max}`);
  }
}

function checkArray(contract: Obj, schema: Obj, v: readonly unknown[], at: string, out: string[]): void {
  const min = member(schema, "minItems");
  const max = member(schema, "maxItems");
  if (typeof min === "number" && v.length < min) {
    out.push(`${at} has fewer than ${min} items`);
  }
  if (typeof max === "number" && v.length > max) {
    out.push(`${at} has more than ${max} items`);
  }
  v.forEach((item, i) => {
    check(contract, member(schema, "items"), item, `${at}/${i}`, out);
  });
}

function checkObject(contract: Obj, schema: Obj, v: Obj, at: string, out: string[]): void {
  const props = member(schema, "properties");
  const known = isObj(props) ? props : {};
  const needed = member(schema, "required");
  for (const name of Array.isArray(needed) ? needed : []) {
    if (!(String(name) in v)) {
      out.push(`${at}/${String(name)} is missing`);
    }
  }
  const extra = member(schema, "additionalProperties");
  for (const [name, value] of Object.entries(v)) {
    if (name in known) {
      check(contract, known[name], value, `${at}/${name}`, out);
    } else if (extra === false) {
      out.push(`${at}/${name} is not a member the contract declares`);
    } else if (isObj(extra)) {
      check(contract, extra, value, `${at}/${name}`, out);
    }
  }
}

/** check finds where a value breaks its schema, with the keywords the contract uses; a format other than uuid is not
 * checked, as nothing in the page depends on it. */
function check(contract: Obj, raw: unknown, v: unknown, at: string, out: string[]): void {
  const schema = component(contract, "schemas", raw);
  if (!isObj(schema)) {
    return;
  }
  const declared = member(schema, "type");
  if (declared !== undefined && !typeFits(declared, v)) {
    out.push(`${at} is ${typeOf(v)}, not ${JSON.stringify(declared)}`);
    return;
  }
  const allowed = member(schema, "enum");
  if (Array.isArray(allowed) && !allowed.includes(v)) {
    out.push(`${at} is not one of ${JSON.stringify(allowed)}`);
  }
  if (typeof v === "string") {
    checkString(schema, v, at, out);
  } else if (typeof v === "number") {
    checkNumber(schema, v, at, out);
  } else if (Array.isArray(v)) {
    checkArray(contract, schema, v, at, out);
  } else if (isObj(v)) {
    checkObject(contract, schema, v, at, out);
  }
}

function cookies(req: IncomingMessage): Map<string, string> {
  const out = new Map<string, string>();
  for (const pair of (req.headers.cookie ?? "").split(";")) {
    const i = pair.indexOf("=");
    if (i > 0) {
      out.set(pair.slice(0, i).trim(), pair.slice(i + 1).trim());
    }
  }
  return out;
}

/** The parts of a request the stand-in checks. */
type Sent = { readonly req: IncomingMessage; readonly url: URL; readonly body: string };

// forged finds why the server would refuse a change that needs a session as forged: it must come from the installation's
// own origin, by the browser's account too when it gives one, with the header against forged requests.
function forged(route: Route, sent: Sent): string | null {
  const safe = ["GET", "HEAD", "OPTIONS"].includes(route.method);
  if (safe || member(route.op, "x-launchway-auth") !== "required") {
    return null;
  }
  const own = `http://${sent.req.headers.host ?? ""}`;
  const site = sent.req.headers["sec-fetch-site"];
  if (sent.req.headers.origin !== own) {
    return `came from the origin ${String(sent.req.headers.origin)}, not ${own}`;
  }
  if (site !== undefined && site !== "same-origin") {
    return `was sent by the browser as ${String(site)}, not same-origin`;
  }
  if (sent.req.headers["x-launchway-csrf"] !== "1") {
    return "was sent without the header X-Launchway-CSRF: 1";
  }
  return null;
}

// paramValue is what a request carries for a parameter, or undefined.
function paramValue(route: Route, p: Obj, sent: Sent): string | undefined {
  const name = String(member(p, "name"));
  switch (member(p, "in")) {
    case "header": {
      const h = sent.req.headers[name.toLowerCase()];
      return Array.isArray(h) ? h.join(",") : h;
    }
    case "cookie":
      return cookies(sent.req).get(name);
    case "query":
      return sent.url.searchParams.get(name) ?? undefined;
    default: {
      const i = route.names.indexOf(name);
      const v = route.pattern.exec(sent.url.pathname)?.[i + 1];
      return i < 0 || v === undefined ? undefined : decodeURIComponent(v);
    }
  }
}

// badQuery finds a query parameter the operation does not declare, or one sent more than once: the server refuses both.
function badQuery(declared: readonly Obj[], sent: Sent, out: string[]): void {
  const names = declared.filter((p) => member(p, "in") === "query").map((p) => String(member(p, "name")));
  for (const name of new Set(sent.url.searchParams.keys())) {
    if (!names.includes(name)) {
      out.push(`the query parameter ${name} is not one the operation declares`);
    } else if (sent.url.searchParams.getAll(name).length > 1) {
      out.push(`the query parameter ${name} is sent more than once`);
    }
  }
}

// typed reads a parameter's text as its schema's type: an integer only in plain decimal digits, as the server reads it.
function typed(schema: unknown, v: string): unknown {
  if (member(schema, "type") !== "integer") {
    return v;
  }
  return /^-?[0-9]+$/.test(v) ? Number(v) : v;
}

// badParameters finds where a request's parameters break what its operation declares.
function badParameters(contract: Obj, route: Route, sent: Sent, out: string[]): void {
  const declared = parameters(contract, route.op);
  badQuery(declared, sent, out);
  for (const p of declared) {
    const where = `the ${String(member(p, "in"))} parameter ${String(member(p, "name"))}`;
    const v = paramValue(route, p, sent);
    if (v === undefined) {
      if (member(p, "required") === true) {
        out.push(`${where} is missing`);
      }
      continue;
    }
    const schema = component(contract, "schemas", member(p, "schema"));
    check(contract, schema, typed(schema, v), where, out);
  }
}

// badBody finds where a request's body breaks what its operation declares.
function badBody(contract: Obj, route: Route, sent: Sent, out: string[]): void {
  const declared = member(route.op, "requestBody");
  const body = member(member(declared, "content"), "application/json");
  if (body === undefined || sent.body === "") {
    if (body === undefined && sent.body !== "") {
      out.push("a body was sent to an operation that takes none");
    }
    if (body !== undefined && member(declared, "required") === true) {
      out.push("the body is missing");
    }
    return;
  }
  if (!String(sent.req.headers["content-type"] ?? "").startsWith("application/json")) {
    out.push("the body is not sent as application/json");
  }
  try {
    check(contract, member(body, "schema"), JSON.parse(sent.body), "the body", out);
  } catch {
    out.push("the body is not JSON");
  }
}

// malformed finds where a request breaks what its operation declares: its parameters and its body.
function malformed(contract: Obj, route: Route, sent: Sent): string[] {
  const out: string[] = [];
  badParameters(contract, route, sent, out);
  badBody(contract, route, sent, out);
  return out;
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

// answerFor checks a request as the server does, then answers it from the scenario.
function answerFor(contract: Obj, all: readonly Route[], answers: Answers, refused: string[], sent: Sent): Reply {
  const route = all.find((r) => r.method === sent.req.method && r.pattern.test(sent.url.pathname));
  if (route === undefined) {
    return example(contract, { $ref: "#/components/responses/NotFound" }, 404);
  }
  const why = forged(route, sent);
  if (why !== null) {
    refused.push(`${route.id} ${why}, which the server refuses as forged`);
    return refusal(contract, "unauthenticated");
  }
  const wrong = malformed(contract, route, sent);
  if (wrong.length > 0) {
    refused.push(`${route.id} was sent as its contract does not allow: ${wrong.join("; ")}`);
    return refusal(contract, "invalid_request");
  }
  return answers.next(route);
}

function read(req: IncomingMessage): Promise<string> {
  return new Promise((resolve, reject) => {
    const chunks: Buffer[] = [];
    req.on("data", (c: Buffer) => chunks.push(c));
    req.on("end", () => resolve(Buffer.concat(chunks).toString("utf8")));
    req.on("error", reject);
  });
}

async function api(
  contract: Obj,
  all: readonly Route[],
  answers: Answers,
  refused: string[],
  req: IncomingMessage,
  res: ServerResponse,
  url: URL,
): Promise<void> {
  const r = answerFor(contract, all, answers, refused, { req, url, body: await read(req) });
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

/** navigation says the browser is opening a page, as the server judges it. */
function navigation(req: IncomingMessage): boolean {
  const mode = req.headers["sec-fetch-mode"];
  if (typeof mode === "string" && mode !== "") {
    return mode === "navigate";
  }
  return (req.headers.accept ?? "").split(",").some((t) => t.split(";")[0]?.trim() === "text/html");
}

function file(dist: string, p: Policy, req: IncomingMessage, res: ServerResponse, url: URL): void {
  res.setHeader("Content-Security-Policy", cspHeader(p));
  for (const [k, v] of Object.entries(p.headers)) {
    res.setHeader(k, v);
  }
  let rel = url.pathname.replace(/^\//, "");
  let full = path.join(dist, rel);
  const found =
    rel !== "" &&
    path.normalize(rel) === rel &&
    full.startsWith(dist + path.sep) &&
    statSync(full, { throwIfNoEntry: false })?.isFile();
  if (!found) {
    const fallback =
      rel === "" ||
      (navigation(req) &&
        rel !== "v1" &&
        !rel.startsWith("v1/") &&
        rel !== "assets" &&
        !rel.startsWith("assets/") &&
        path.extname(rel) === "");
    if (!fallback) {
      res.setHeader("Cache-Control", "no-store");
      res.setHeader("Content-Type", "text/plain; charset=utf-8");
      res.writeHead(404);
      res.end("Not Found\n");
      return;
    }
    rel = "index.html";
    full = path.join(dist, rel);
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
      api(contract, all, answers, refused, req, res, url).catch((err: unknown) => {
        refused.push(`the test server failed: ${String(err)}`);
        res.writeHead(500);
        res.end();
      });
    } else {
      file(path.resolve(dist), p, req, res, url);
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
