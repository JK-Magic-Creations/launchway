// Renders src/api/contract.gen.ts, which is committed, from the contract, api/openapi.yaml: the types of its schemas, and for every operation its
// method, path, parameters, body, answer and time limit. The client calls an operation by its id and nothing else, so no
// address is written by hand anywhere in the application. A construct of the contract this program does not know stops it:
// it never guesses a type.
import { cpSync, existsSync, mkdirSync, readFileSync, writeFileSync } from "node:fs";
import path from "node:path";
import { parse } from "yaml";
import { biome, contractPath, scratch, webRoot } from "./lib.ts";

type Json = null | boolean | number | string | Json[] | { [key: string]: Json };
type Obj = { [key: string]: Json };

export const generatedPath = path.join(webRoot, "src", "api", "contract.gen.ts");

function isObj(v: Json | undefined): v is Obj {
  return typeof v === "object" && v !== null && !Array.isArray(v);
}

function obj(v: Json | undefined, where: string): Obj {
  if (!isObj(v)) {
    throw new Error(`contract: ${where} is not an object`);
  }
  return v;
}

function str(v: Json | undefined, where: string): string {
  if (typeof v !== "string") {
    throw new Error(`contract: ${where} is not a string`);
  }
  return v;
}

function doc(text: Json | undefined, indent: string): string {
  if (typeof text !== "string" || text.trim() === "") {
    return "";
  }
  const lines = text.trim().replaceAll("*/", "*\\/").split("\n");
  return `${indent}/** ${lines.join(`\n${indent} * `)} */\n`;
}

const knownSchemaKeys = new Set([
  "type",
  "description",
  "properties",
  "required",
  "additionalProperties",
  "items",
  "enum",
  "format",
  "minimum",
  "maximum",
  "minLength",
  "maxLength",
  "pattern",
  "example",
  "$ref",
  "x-launchway-open",
  "minItems",
  "maxItems",
  "writeOnly",
]);

function refName(ref: string, where: string): string {
  const prefix = "#/components/schemas/";
  if (!ref.startsWith(prefix)) {
    throw new Error(`contract: ${where} refers to ${ref}, which is not a schema of the contract`);
  }
  return ref.slice(prefix.length);
}

// typeOf turns one schema into a TypeScript type.
function typeOf(schema: Obj, where: string, indent: string): string {
  for (const key of Object.keys(schema)) {
    if (!knownSchemaKeys.has(key)) {
      throw new Error(`contract: ${where} uses ${key}, which the generator does not know`);
    }
  }
  if (typeof schema.$ref === "string") {
    return `Schemas[${JSON.stringify(refName(schema.$ref, where))}]`;
  }
  if (Array.isArray(schema.enum)) {
    return schema.enum.map((v) => JSON.stringify(v)).join(" | ");
  }
  switch (schema.type) {
    case "string":
      return "string";
    case "integer":
    case "number":
      return "number";
    case "boolean":
      return "boolean";
    case "array":
      return `readonly (${typeOf(obj(schema.items, `${where}.items`), `${where}.items`, indent)})[]`;
    case "object":
      return objectType(schema, where, indent);
    default:
      throw new Error(
        `contract: ${where} has the type ${JSON.stringify(schema.type ?? null)}, which the generator does not know`,
      );
  }
}

function objectType(schema: Obj, where: string, indent: string): string {
  const props = schema.properties === undefined ? {} : obj(schema.properties, `${where}.properties`);
  const required = new Set(
    Array.isArray(schema.required) ? schema.required.map((r) => str(r, `${where}.required`)) : [],
  );
  const names = Object.keys(props);
  if (names.length === 0) {
    if (schema["x-launchway-open"] === undefined && schema.additionalProperties === false) {
      return "Record<string, never>";
    }
    return "Readonly<Record<string, unknown>>";
  }
  if (schema.additionalProperties !== false) {
    throw new Error(`contract: ${where} is an object with properties that does not set additionalProperties: false`);
  }
  const inner = `${indent}  `;
  const fields = names.map((name) => {
    const prop = obj(props[name], `${where}.${name}`);
    const optional = required.has(name) ? "" : "?";
    return `${doc(prop.description, inner)}${inner}readonly ${JSON.stringify(name)}${optional}: ${typeOf(prop, `${where}.${name}`, inner)};\n`;
  });
  return `{\n${fields.join("")}${indent}}`;
}

type Param = {
  name: string;
  where: "path" | "query" | "header";
  required: boolean;
  type: string;
  description: Json | undefined;
};

function parameters(op: Obj, components: Obj, where: string): Param[] {
  const list = Array.isArray(op.parameters) ? op.parameters : [];
  const shared = isObj(components.parameters) ? components.parameters : {};
  return list.flatMap((raw, i) => {
    let p = obj(raw, `${where}.parameters[${i}]`);
    if (typeof p.$ref === "string") {
      const prefix = "#/components/parameters/";
      if (!p.$ref.startsWith(prefix)) {
        throw new Error(`contract: ${where} refers to ${p.$ref}, which is not a parameter of the contract`);
      }
      p = obj(shared[p.$ref.slice(prefix.length)], p.$ref);
    }
    const name = str(p.name, `${where}.parameters[${i}].name`);
    const at = str(p.in, `${where}.${name}.in`);
    // A cookie is the browser's to send: the page can neither read nor set the server's cookies, so a call has no cookie input.
    if (at === "cookie") {
      return [];
    }
    if (at !== "path" && at !== "query" && at !== "header") {
      throw new Error(`contract: ${where} has a parameter in ${at}, which the generator does not know`);
    }
    return {
      name,
      where: at,
      required: p.required === true,
      type: typeOf(obj(p.schema, `${where}.${name}.schema`), `${where}.${name}`, "      "),
      description: p.description,
    } satisfies Param;
  });
}

function paramGroup(params: Param[], where: Param["where"]): string {
  const own = params.filter((p) => p.where === where);
  if (own.length === 0) {
    return "Record<string, never>";
  }
  const fields = own.map(
    (p) =>
      `${doc(p.description, "      ")}      readonly ${JSON.stringify(p.name)}${p.required ? "" : "?"}: ${p.type};\n`,
  );
  return `{\n${fields.join("")}    }`;
}

// refuseWriteOnly stops at a value an answer would carry although the contract says it is only ever sent (writeOnly): the generated
// type would promise the page a secret. It looks through the schemas an answer refers to.
function refuseWriteOnly(schema: Obj, schemas: Obj, where: string, seen: ReadonlySet<string> = new Set()): void {
  if (schema.writeOnly === true) {
    throw new Error(`contract: ${where} is writeOnly and is in an answer`);
  }
  if (typeof schema.$ref === "string") {
    const name = refName(schema.$ref, where);
    if (!seen.has(name)) {
      refuseWriteOnly(obj(schemas[name], `components.schemas.${name}`), schemas, name, new Set([...seen, name]));
    }
  }
  if (isObj(schema.items)) {
    refuseWriteOnly(schema.items, schemas, `${where}.items`, seen);
  }
  for (const [name, prop] of Object.entries(isObj(schema.properties) ? schema.properties : {})) {
    refuseWriteOnly(obj(prop, `${where}.${name}`), schemas, `${where}.${name}`, seen);
  }
}

type Answer = { status: number; kind: "json" | "stream" | "bytes" | "none"; type: string; also?: number[] };

/** The other successful statuses that answer the same JSON document as the first, as a change that is new or was made before
 * answers 201 or 200. */
function alsoSame(responses: Obj, first: number, where: string): number[] {
  const documentOf = (status: number): string => {
    const content = obj(responses[String(status)], `${where}.responses.${status}`).content;
    return isObj(content) && isObj(content["application/json"])
      ? JSON.stringify(content["application/json"].schema)
      : "";
  };
  const wanted = documentOf(first);
  return Object.keys(responses)
    .map(Number)
    .filter((s) => s > first && s < 300 && wanted !== "" && documentOf(s) === wanted);
}

function answer(op: Obj, schemas: Obj, where: string): Answer {
  const responses = obj(op.responses, `${where}.responses`);
  const ok = Object.keys(responses)
    .map(Number)
    .filter((s) => s >= 200 && s < 300)
    .sort((a, b) => a - b)[0];
  if (ok === undefined) {
    throw new Error(`contract: ${where} declares no successful answer`);
  }
  const response = obj(responses[String(ok)], `${where}.responses.${ok}`);
  if (response.content === undefined) {
    return { status: ok, kind: "none", type: "undefined" };
  }
  const content = obj(response.content, `${where}.responses.${ok}.content`);
  if (isObj(content["application/json"])) {
    const schema = obj(content["application/json"].schema, `${where}.responses.${ok}.schema`);
    refuseWriteOnly(schema, schemas, `${where}.responses.${ok}`);
    const also = alsoSame(responses, ok, where);
    return {
      status: ok,
      kind: "json",
      type: typeOf(schema, `${where}.responses.${ok}`, "    "),
      ...(also.length === 0 ? {} : { also }),
    };
  }
  if (isObj(content["text/event-stream"])) {
    return { status: ok, kind: "stream", type: "string" };
  }
  if (isObj(content["application/octet-stream"]) || isObj(content["text/plain"])) {
    // A file (x-launchway-answer: bytes): the page saves or shows it by its address, and no call of the typed client reads it.
    return { status: ok, kind: "bytes", type: "Uint8Array" };
  }
  throw new Error(`contract: ${where} answers ${Object.keys(content).join(", ")}, which the generator does not know`);
}

function body(op: Obj, where: string): string {
  if (op.requestBody === undefined) {
    return "undefined";
  }
  const content = obj(obj(op.requestBody, `${where}.requestBody`).content, `${where}.requestBody.content`);
  if (isObj(content["application/octet-stream"])) {
    // The bytes of an object (x-launchway-body: bytes): a Station's route, not one the application calls.
    return "Uint8Array";
  }
  const json = obj(
    content["application/json"],
    `${where}.requestBody: only application/json and application/octet-stream are known`,
  );
  return typeOf(obj(json.schema, `${where}.requestBody.schema`), `${where}.requestBody`, "    ");
}

const methods = ["get", "put", "post", "delete", "patch"] as const;

const statusLines = (ans: Answer): string =>
  `    status: ${ans.status},\n${ans.also === undefined ? "" : `    also: ${JSON.stringify(ans.also)},\n`}`;

/** render returns the text of the generated module for the contract given as YAML. */
export function render(yamlText: string): string {
  const contract = obj(parse(yamlText) as Json, "the document");
  const components = obj(contract.components, "components");
  const schemas = obj(components.schemas, "components.schemas");
  const classes = obj(contract["x-launchway-classes"], "x-launchway-classes");
  const paths = obj(contract.paths, "paths");

  let out =
    "// Generated from api/openapi.yaml by web/gates/contract.ts (make generate). Do not edit: the generated gate fails\n// when it differs from what the contract generates.\n\n";
  out += "/** The schemas of the contract. */\nexport interface Schemas {\n";
  for (const name of Object.keys(schemas).sort()) {
    const schema = obj(schemas[name], `components.schemas.${name}`);
    out += `${doc(schema.description, "  ")}  readonly ${JSON.stringify(name)}: ${typeOf(schema, name, "  ")};\n`;
  }
  out += "}\n\n";

  const types: string[] = [];
  const specs: string[] = [];
  const seen = new Set<string>();
  for (const route of Object.keys(paths).sort()) {
    const item = obj(paths[route], `paths.${route}`);
    for (const method of methods) {
      if (item[method] === undefined) {
        continue;
      }
      const op = obj(item[method], `${method} ${route}`);
      const id = str(op.operationId, `${method} ${route}.operationId`);
      if (seen.has(id)) {
        throw new Error(`contract: the operation id ${id} is used twice`);
      }
      seen.add(id);
      const where = `${id} (${method.toUpperCase()} ${route})`;
      const params = parameters(op, components, where);
      const ans = answer(op, schemas, where);
      const cls = obj(classes[str(op["x-launchway-class"], `${where}.x-launchway-class`)], `${where} class`);
      const timeout = cls["timeout-ms"];
      if (typeof timeout !== "number") {
        throw new Error(`contract: the class of ${where} has no timeout-ms`);
      }
      types.push(
        `${doc(op.summary, "  ")}  readonly ${id}: {\n` +
          `    readonly path: ${paramGroup(params, "path")};\n` +
          `    readonly query: ${paramGroup(params, "query")};\n` +
          `    readonly headers: ${paramGroup(params, "header")};\n` +
          `    readonly body: ${body(op, where)};\n` +
          `    readonly result: ${ans.type};\n` +
          "  };\n",
      );
      specs.push(
        `  ${id}: {\n` +
          `    method: ${JSON.stringify(method.toUpperCase())},\n` +
          `    path: ${JSON.stringify(route)},\n` +
          `    answer: ${JSON.stringify(ans.kind)},\n` +
          statusLines(ans) +
          `    idempotency: ${JSON.stringify(str(op["x-launchway-idempotency"], `${where}.x-launchway-idempotency`))},\n` +
          `    timeoutMs: ${timeout},\n` +
          "  },\n",
      );
    }
  }
  out += `/** The operations of the contract: what each one takes and answers. */\nexport interface Operations {\n${types.join("")}}\n\n`;
  out += `/** How each operation is called. */\nexport const operations = {\n${specs.join("")}} as const;\n`;
  const errors = obj(contract["x-launchway-errors"], "x-launchway-errors");
  const codes = Object.keys(errors)
    .sort()
    .map((c) => JSON.stringify(c));
  out += `\n/** The stable codes of the problems the server answers: the contract's catalog, x-launchway-errors. */\nexport type ErrorCode = ${codes.join(" | ")};\n`;
  return out;
}

// formatted is the module for a contract (YAML), formatted by the application's rules so that it passes the format and lint
// gates like any file. It is formatted in a scratch directory: nothing of the application is written.
export function formatted(yamlText: string): string {
  const dir = scratch("contract");
  cpSync(path.join(webRoot, "biome.json"), path.join(dir, "biome.json"));
  const file = path.join(dir, "src", "api", "contract.gen.ts");
  mkdirSync(path.dirname(file), { recursive: true });
  writeFileSync(file, render(yamlText));
  const r = biome(["format", "--write", file], dir);
  if (r.status !== 0) {
    throw new Error(`contract: the formatter failed (exit ${r.status}):\n${r.out.trim()}`);
  }
  return readFileSync(file, "utf8");
}

// generate writes the module of the application's contract (make generate).
export function generate(): void {
  writeFileSync(generatedPath, formatted(readFileSync(contractPath, "utf8")));
}

// stale returns what is wrong with a committed module: missing, or not what its contract generates.
export function stale(file: string, yamlText: string): string[] {
  if (!existsSync(file)) {
    return [`${path.basename(file)} is missing: run make generate`];
  }
  return readFileSync(file, "utf8") === formatted(yamlText)
    ? []
    : [`${path.basename(file)} differs from what the contract generates: run make generate`];
}
