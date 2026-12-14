// What the explorer sends: the fields a person fills in for an operation, made from its parameters and its body's schema; the
// request those fields make; the same request as a command; where a refusal's violations belong; and whether this page sends the
// operation at all. Nothing here sends anything: tryIt.ts does.

import { csrf } from "../../access/operatorCall.ts";
import { address, callable, type RawInput } from "../../api/http.ts";
import type { Violation } from "../../api/problem.ts";
import type { Example, Operation, Place, Reference, Schema } from "./reference.ts";

/** A field of the try-it form: a parameter, a member of the body, or the whole body. */
export type Field = {
  /** PLACE:NAME, and body:NAME for a member of the body; body: for the whole body. */
  readonly key: string;
  readonly place: Place | "body";
  readonly name: string;
  readonly required: boolean;
  readonly description: string | null;
  readonly schema: Schema | null;
  /** text is sent as typed (a number or a truth as its type), choice is one of a closed list, json is parsed before it is sent. */
  readonly kind: "text" | "choice" | "json";
  readonly choices: readonly string[];
};

/** What the person typed, by field key. */
export type Values = Readonly<Record<string, string>>;

/** The headers the page sets itself: the header against forged requests, which a change sent with a session carries. */
const ownHeaders = new Set(Object.keys(csrf).map((h) => h.toLowerCase()));
/** A header the client makes new for each request when the field is left empty, so an example never names it. */
const idempotencyHeader = "idempotency-key";

function resolved(ref: Reference, schema: Schema | null): Schema | null {
  return schema === null ? null : ref.resolve(schema);
}

function kindOf(schema: Schema | null): Pick<Field, "kind" | "choices"> {
  if (Array.isArray(schema?.enum)) {
    return { kind: "choice", choices: schema.enum.map((v) => String(v)) };
  }
  if (schema?.type === "boolean") {
    return { kind: "choice", choices: ["true", "false"] };
  }
  if (schema?.type === "object" || schema?.type === "array") {
    return { kind: "json", choices: [] };
  }
  return { kind: "text", choices: [] };
}

function bodyFields(op: Operation, ref: Reference): Field[] {
  if (op.body === null) {
    return [];
  }
  const schema = resolved(ref, op.body.media.schema);
  const props = schema?.properties;
  if (schema?.type === "object" && typeof props === "object" && props !== null) {
    const required = new Set(Array.isArray(schema.required) ? schema.required : []);
    return Object.entries(props as Readonly<Record<string, Schema>>).map(([name, raw]) => {
      const s = resolved(ref, raw);
      return {
        key: `body:${name}`,
        place: "body",
        name,
        required: required.has(name),
        description: typeof s?.description === "string" ? s.description : null,
        schema: s,
        ...kindOf(s),
      };
    });
  }
  if (schema?.type === "object") {
    return [];
  }
  return [
    { key: "body:", place: "body", name: "", required: op.body.required, description: null, schema, ...kindOf(schema) },
  ];
}

/** fieldsOf lists the fields of an operation's form: its parameters, then its body. A cookie is the browser's to send and the
 * header against forged requests is the page's, so neither is a field. */
export function fieldsOf(op: Operation, ref: Reference): Field[] {
  const params: Field[] = op.params
    .filter((p) => p.in !== "cookie" && !(p.in === "header" && ownHeaders.has(p.name.toLowerCase())))
    .map((p) => {
      const s = resolved(ref, p.schema);
      return {
        key: `${p.in}:${p.name}`,
        place: p.in,
        name: p.name,
        required: p.required,
        description: p.description,
        schema: s,
        ...kindOf(s),
      };
    });
  return [...params, ...bodyFields(op, ref)];
}

function asText(v: unknown): string | null {
  if (v === undefined || v === null) {
    return null;
  }
  return typeof v === "object" ? JSON.stringify(v, null, 2) : String(v);
}

function exampleValue(op: Operation, f: Field, example: Example | null, slug: string | null): unknown {
  if (f.place === "body") {
    if (example === null) {
      return undefined;
    }
    return f.name === "" ? example.value : (example.value as Readonly<Record<string, unknown>> | null)?.[f.name];
  }
  if (f.place === "path" && f.name === "organization" && slug !== null) {
    return slug;
  }
  if (f.place === "header" && f.name.toLowerCase() === idempotencyHeader) {
    return undefined;
  }
  return op.params.find((p) => p.in === f.place && p.name === f.name)?.example;
}

/** prefill fills the fields from an example of the body and from the examples of the parameters. The Organization of the
 * address is the one this browser is signed in to, when the page knows its slug. */
export function prefill(op: Operation, fields: readonly Field[], example: Example | null, slug: string | null): Values {
  const out: Record<string, string> = {};
  for (const f of fields) {
    const v = asText(exampleValue(op, f, example, slug));
    if (v !== null) {
      out[f.key] = v;
    }
  }
  return out;
}

type Typed = { readonly value: unknown } | { readonly error: string };

function typed(f: Field, raw: string): Typed {
  if (f.kind === "json") {
    try {
      return { value: JSON.parse(raw) };
    } catch {
      return { error: "This is not JSON." };
    }
  }
  const type = f.schema?.type;
  if ((type === "integer" || type === "number") && /^-?\d+(\.\d+)?$/.test(raw.trim())) {
    return { value: Number(raw) };
  }
  if (type === "boolean" && (raw === "true" || raw === "false")) {
    return { value: raw === "true" };
  }
  return { value: raw };
}

/** What the fields make: the request, its method and the address it goes to (path and query, on the page's origin), and the
 * fields that cannot be sent as typed. The question before a change shows this, and tryIt sends this, so both are one thing. */
export type Built = {
  readonly method: string;
  readonly address: string;
  readonly input: RawInput;
  readonly errors: Readonly<Record<string, string>>;
};

/** isChange says whether the operation may change something: anything but a read. */
export function isChange(op: Operation): boolean {
  return op.method !== "GET";
}

/** A part of the address that the browser or the server would read as a step up or a stay, not as a value: written as dots,
 * escaped or not. */
const dotted = /^(\.|%2e){1,2}$/i;

/** pathRefusal says why a value cannot be one part of the address, or null when it can: any other value is escaped, so a slash,
 * a question mark, a hash or a percent sign in it stays inside its part. */
function pathRefusal(raw: string): string | null {
  if (raw === "") {
    return "Fill this in: it is part of the address.";
  }
  if (dotted.test(raw)) {
    return "This cannot be part of the address: the browser would read it as a step up or a stay, not as a value.";
  }
  return null;
}

/** fitsTemplate says whether an address is the operation's path template with one value in each of its places: no place empty,
 * none a dot step, nothing outside the template. The query is not looked at. */
export function fitsTemplate(template: string, address: string): boolean {
  const path = address.split(/[?#]/, 1)[0] ?? "";
  const pattern = template
    .split(/(\{[^}]+\})/)
    .map((piece) => (piece.startsWith("{") ? "([^/?#]+)" : piece.replace(/[.*+?^${}()|[\]\\]/g, "\\$&")))
    .join("");
  const found = new RegExp(`^${pattern}$`).exec(path);
  return found?.slice(1).every((part) => !dotted.test(part)) === true;
}

/** paramsOf puts the filled parameters in their places; a part of the address that is empty or a dot step is refused. */
function paramsOf(
  fields: readonly Field[],
  values: Values,
  headers: Record<string, string>,
  errors: Record<string, string>,
) {
  const path: Record<string, string> = {};
  const query: Record<string, string> = {};
  const into = { path, query, header: headers, cookie: {} as Record<string, string> };
  for (const f of fields) {
    const raw = values[f.key] ?? "";
    if (f.place === "body") {
      continue;
    }
    const refused = f.place === "path" ? pathRefusal(raw) : null;
    if (refused !== null) {
      errors[f.key] = refused;
    } else if (raw !== "") {
      into[f.place][f.name] = raw;
    }
  }
  return { path, query };
}

/** bodyOf makes the body the filled members hold, or the whole body written as JSON; undefined sends none. */
function bodyOf(op: Operation, fields: readonly Field[], values: Values, errors: Record<string, string>): unknown {
  if (op.body === null) {
    return undefined;
  }
  const members: Record<string, unknown> = {};
  let whole: unknown;
  for (const f of fields.filter((x) => x.place === "body" && (values[x.key] ?? "") !== "")) {
    const t = typed(f, values[f.key] ?? "");
    if ("error" in t) {
      errors[f.key] = t.error;
    } else if (f.name === "") {
      whole = t.value;
    } else {
      members[f.name] = t.value;
    }
  }
  return fields.some((f) => f.place === "body" && f.name === "") ? whole : members;
}

/** build makes the request the fields hold. An empty field is left out, except a part of the address, which is refused. A
 * change sent with a session carries the header against forged requests, as every change the application sends does. */
export function build(op: Operation, fields: readonly Field[], values: Values): Built {
  const headers: Record<string, string> = isChange(op) && op.sender !== "none" ? { ...csrf } : {};
  const errors: Record<string, string> = {};
  const { path, query } = paramsOf(fields, values, headers, errors);
  const body = bodyOf(op, fields, values, errors);
  const input: RawInput = { path, query, headers, ...(body === undefined ? {} : { body }) };
  return { method: op.method, address: address(op.path, input), input, errors };
}

/** fromExample names the fields whose value is still the one the contract's example gave them. */
export function fromExample(fields: readonly Field[], values: Values, example: Values): string[] {
  return fields
    .filter((f) => values[f.key] !== undefined && values[f.key] === example[f.key])
    .map((f) => (f.name === "" ? "body" : f.name));
}

/** quote quotes a word for a POSIX shell: inside single quotes, where only a single quote needs care. */
function quote(s: string): string {
  return `'${s.replaceAll("'", "'\\''")}'`;
}

/** curl writes the request as a command. It carries no credential: the session that sends it from the page is a cookie the page
 * cannot read, and is never written out. */
export function curl(origin: string, built: Built): string {
  const { input } = built;
  const lines = [
    `curl -X ${built.method} ${quote(origin + built.address)}`,
    `  -H ${quote("Accept: application/json, application/problem+json")}`,
  ];
  for (const [name, value] of Object.entries(input.headers ?? {})) {
    if (value !== undefined) {
      lines.push(`  -H ${quote(`${name}: ${value}`)}`);
    }
  }
  if (input.body !== undefined) {
    lines.push(`  -H ${quote("Content-Type: application/json")}`, `  --data ${quote(JSON.stringify(input.body))}`);
  }
  return lines.join(" \\\n");
}

function fieldFor(fields: readonly Field[], pointer: string): Field | undefined {
  if (pointer.startsWith("/")) {
    const member = pointer.split("/")[1] ?? "";
    return fields.find((f) => f.place === "body" && f.name === member && member !== "");
  }
  return fields.find((f) => f.place !== "body" && (pointer === f.name || pointer.startsWith(`${f.name}/`)));
}

/** Violations placed: by field key, and those that name no field of the form. */
type Placed = { readonly byField: Readonly<Record<string, string>>; readonly rest: readonly Violation[] };

/** placeViolations puts each violation of a refusal on the field it names: a parameter by its name, a member of the body by its
 * JSON pointer. A violation inside a member is said with its pointer. */
export function placeViolations(fields: readonly Field[], violations: readonly Violation[]): Placed {
  const byField: Record<string, string> = {};
  const rest: Violation[] = [];
  for (const v of violations) {
    const f = fieldFor(fields, v.pointer);
    if (f === undefined) {
      rest.push(v);
      continue;
    }
    const inside = f.place === "body" && v.pointer !== `/${f.name}`;
    const said = inside ? `${v.pointer} ${v.message}` : v.message;
    byField[f.key] = byField[f.key] === undefined ? said : `${byField[f.key]}; ${said}`;
  }
  return { byField, rest };
}

/** The pages that send an operation that removes something for good, or that ask for its name typed again. The explorer does not
 * make such an operation easier to send than its own page does, so it sends none of them and points to the page. */
const ownPages: Readonly<Record<string, string>> = {
  removeOperatorPasskey: "/operator/account",
  revokeOperatorSession: "/operator/account",
  removeMemberPasskey: "/account",
  revokeMemberSession: "/account",
  beginOrganizationDeletion: "/operator/organizations",
};
/** The operations whose own page asks for the name of what they act on, typed again, before it sends them. */
const typedAgain = new Set(["beginOrganizationDeletion"]);

/** realPage is the address of the page of the application that sends an operation the explorer does not, or null. */
export function realPage(op: Operation): string | null {
  return Object.hasOwn(ownPages, op.id) ? (ownPages[op.id] ?? null) : null;
}

/** whyNot says why the explorer does not send an operation, or null when it does. */
export function whyNot(op: Operation): string | null {
  if (op.stream) {
    return "It is a stream: it keeps the connection open and sends events as they happen. The explorer sends one request and shows one answer.";
  }
  if (op.ceremony) {
    return "It is a step of a passkey ceremony, or it starts or ends this browser's session. The page that runs the ceremony sends it; sent from here, it would change the session the explorer itself uses.";
  }
  if (typedAgain.has(op.id)) {
    return "Its own page sends it only with the name of what it acts on typed again, and the explorer asks for no such name: it is sent from that page.";
  }
  if (op.method === "DELETE") {
    return "It removes something for good. The explorer sends no removal; the page that shows what it removes sends it.";
  }
  if (!callable(op.id)) {
    return "This page was built without it, so it cannot send it. The server offers it; the next build of the page can.";
  }
  if (op.sender === null) {
    return "It needs a credential that is neither the operator's session nor a person's, so the explorer, which sends with the session of this browser, cannot send it.";
  }
  return null;
}
