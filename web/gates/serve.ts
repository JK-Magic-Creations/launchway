// The test server of the browser gate, and nothing else: it is never built into the application and never shipped. It serves
// a built application with the headers of security-headers.json, and answers the operations of the contract with the contract's
// own examples (and the contract document itself for getContract, as the real server does). A scenario can make an operation
// answer one of its declared error statuses instead. The server of this repository does not serve the application yet; this
// stands in only for the browser gate, until the composed server can be started by it.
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

/** An answer of the test server: a status, its media type and its body. */
type Reply = { readonly status: number; readonly type: string; readonly body: unknown };

function example(contract: Obj, response: unknown, status: number): Reply {
  let r = response;
  const ref = member(r, "$ref");
  if (typeof ref === "string") {
    r = member(member(member(contract, "components"), "responses"), ref.split("/").pop() ?? "");
  }
  const content = member(r, "content");
  for (const [type, media] of Object.entries(isObj(content) ? content : {})) {
    return { status, type, body: member(media, "example") };
  }
  return { status, type: "", body: undefined };
}

/** A scenario: the status an operation answers instead of its success. */
export type Scenario = Readonly<Record<string, number>>;

function reply(contract: Obj, route: Route, scenario: Scenario): Reply {
  if (route.id === "getContract" && scenario[route.id] === undefined) {
    return { status: 200, type: "application/json", body: contract };
  }
  const responses = member(route.op, "responses");
  const success = Object.keys(isObj(responses) ? responses : {}).find((s) => s.startsWith("2")) ?? "200";
  const status = scenario[route.id] ?? Number(success);
  const declared = member(responses, String(status));
  if (declared === undefined) {
    throw new Error(`the scenario makes ${route.id} answer ${status}, which its contract does not declare`);
  }
  return example(contract, declared, status);
}

function api(contract: Obj, scenario: Scenario, req: IncomingMessage, res: ServerResponse, url: URL): void {
  const route = routes(contract).find((r) => r.method === req.method && r.pattern.test(url.pathname));
  const r =
    route === undefined
      ? example(contract, { $ref: "#/components/responses/NotFound" }, 404)
      : reply(contract, route, scenario);
  const problemId = member(r.body, "request_id");
  res.setHeader("X-Request-Id", typeof problemId === "string" ? problemId : randomUUID());
  const fixed = member(contract, "x-launchway-headers");
  for (const [k, v] of Object.entries(isObj(fixed) ? fixed : {})) {
    res.setHeader(k, String(v));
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

/** A running test server. */
type Running = { readonly url: string; readonly close: () => Promise<void> };

/** serve starts the test server on a free port of the loopback address. */
export async function serve(dist: string, scenario: Scenario = {}): Promise<Running> {
  const contract = parse(readFileSync(contractPath, "utf8")) as Obj;
  const p = policy();
  const server = createServer((req, res) => {
    const url = new URL(req.url ?? "/", "http://localhost");
    if (url.pathname.startsWith("/v1/")) {
      api(contract, scenario, req, res, url);
    } else {
      file(path.resolve(dist), p, res, url);
    }
  });
  await new Promise<void>((resolve) => server.listen(0, "127.0.0.1", resolve));
  const { port } = server.address() as AddressInfo;
  return {
    url: `http://127.0.0.1:${port}`,
    close: () => new Promise<void>((resolve) => server.close(() => resolve())),
  };
}
