// The API explorer's reading of the contract the server serves (getContract): every operation, grouped by its part, with what it
// takes, what it answers, who may send it and what it needs. The document is the server's own, read when the page opens; the
// application carries no copy of it. A member this reader does not recognize is left out, never guessed: an operation with no id,
// a parameter in no known place, an example with no value.

/** A schema of the contract, as the document holds it; a $ref is followed with Reference.resolve. */
export type Schema = Readonly<Record<string, unknown>>;

/** An example the contract gives, by its name: one of several, or the only one, named "example". */
export type Example = { readonly name: string; readonly summary: string | null; readonly value: unknown };

/** Where a parameter is sent. */
export type Place = "path" | "query" | "header" | "cookie";

/** A parameter of an operation. */
export type Param = {
  readonly name: string;
  readonly in: Place;
  readonly required: boolean;
  readonly description: string | null;
  readonly schema: Schema | null;
  readonly example: unknown;
};

/** What a request or an answer carries in one media type. */
export type Media = { readonly type: string; readonly schema: Schema | null; readonly examples: readonly Example[] };

/** One answer an operation declares. */
type Answer = {
  readonly status: string;
  readonly description: string | null;
  readonly media: readonly Media[];
  readonly headers: readonly string[];
};

/** A permission of the catalog: what it lets the holder do, where it is held, and the roles that hold it. */
type Permission = {
  readonly name: string;
  readonly description: string | null;
  readonly held: string | null;
  readonly roles: readonly string[];
};

/** Whose session sends an operation: the operator's, a person's in an Organization, or none. */
export type Sender = "operator" | "member" | "none";

/** An operation of the contract. */
export type Operation = {
  readonly id: string;
  readonly method: string;
  readonly path: string;
  readonly part: string;
  readonly summary: string;
  readonly description: string | null;
  readonly params: readonly Param[];
  readonly body: { readonly required: boolean; readonly media: Media } | null;
  readonly answers: readonly Answer[];
  /** The session it is sent with; null when it needs a credential that is neither. */
  readonly sender: Sender | null;
  readonly permission: Permission | null;
  /** How recent, in seconds, the passkey check must be; null when it needs none. */
  readonly stepUp: number | null;
  /** It is a step of a passkey ceremony, or it sets or clears this browser's session cookies. */
  readonly ceremony: boolean;
  readonly stream: boolean;
  readonly idempotency: string | null;
  readonly errorCodes: readonly string[];
};

/** A part of the contract: its tag, what it is about, and its operations. */
export type Part = {
  readonly name: string;
  readonly description: string | null;
  readonly operations: readonly Operation[];
};

/** The contract as the explorer reads it. */
export type Reference = {
  readonly title: string | null;
  readonly version: string | null;
  readonly parts: readonly Part[];
  readonly operations: readonly Operation[];
  /** resolve follows a schema's $ref, once; a ref to nothing the document holds is null. */
  readonly resolve: (schema: Schema) => Schema | null;
};

function isRecord(v: unknown): v is Readonly<Record<string, unknown>> {
  return typeof v === "object" && v !== null && !Array.isArray(v);
}

function record(v: unknown): Readonly<Record<string, unknown>> {
  return isRecord(v) ? v : {};
}

function text(v: unknown): string | null {
  return typeof v === "string" && v.trim() !== "" ? v : null;
}

function strings(v: unknown): readonly string[] {
  return Array.isArray(v) ? v.filter((x): x is string => typeof x === "string") : [];
}

const methods = ["get", "put", "post", "delete", "patch"] as const;
const places: readonly Place[] = ["path", "query", "header", "cookie"];

/** component follows a $ref of the form #/components/KIND/NAME to the document's component, or gives the value itself. */
function component(doc: Readonly<Record<string, unknown>>, v: unknown): unknown {
  const ref = record(v).$ref;
  if (typeof ref !== "string") {
    return v;
  }
  const [hash, components, kind, name, ...rest] = ref.split("/");
  if (hash !== "#" || components !== "components" || kind === undefined || name === undefined || rest.length > 0) {
    return undefined;
  }
  return record(record(doc.components)[kind])[name];
}

function examplesOf(media: Readonly<Record<string, unknown>>): Example[] {
  const named = media.examples;
  if (isRecord(named)) {
    return Object.entries(named).flatMap(([name, e]) =>
      isRecord(e) && "value" in e ? [{ name, summary: text(e.summary), value: e.value }] : [],
    );
  }
  return "example" in media ? [{ name: "example", summary: null, value: media.example }] : [];
}

function mediaOf(content: unknown): Media[] {
  return Object.entries(record(content)).map(([type, m]) => {
    const media = record(m);
    return { type, schema: isRecord(media.schema) ? media.schema : null, examples: examplesOf(media) };
  });
}

function paramsOf(doc: Readonly<Record<string, unknown>>, list: unknown): Param[] {
  return (Array.isArray(list) ? list : []).flatMap((raw) => {
    const p = record(component(doc, raw));
    const place = places.find((x) => x === p.in);
    if (typeof p.name !== "string" || place === undefined) {
      return [];
    }
    const schema = isRecord(p.schema) ? p.schema : null;
    return [
      {
        name: p.name,
        in: place,
        required: p.required === true,
        description: text(p.description),
        schema,
        example: "example" in p ? p.example : schema?.example,
      },
    ];
  });
}

function answersOf(doc: Readonly<Record<string, unknown>>, responses: unknown): Answer[] {
  return Object.entries(record(responses))
    .sort(([a], [b]) => a.localeCompare(b))
    .map(([status, raw]) => {
      const r = record(component(doc, raw));
      return {
        status,
        description: text(r.description),
        media: mediaOf(r.content),
        headers: Object.keys(record(r.headers)),
      };
    });
}

function bodyOf(doc: Readonly<Record<string, unknown>>, raw: unknown): Operation["body"] {
  const b = record(component(doc, raw));
  const media = mediaOf(b.content).find((m) => m.type === "application/json");
  return media === undefined ? null : { required: b.required === true, media };
}

function senderOf(op: Readonly<Record<string, unknown>>): Sender | null {
  if (op["x-launchway-auth"] === "none") {
    return "none";
  }
  if (op["x-launchway-credential"] === "station") {
    return null;
  }
  if (op["x-launchway-credential"] === "operator") {
    return "operator";
  }
  if (op["x-launchway-credential"] === "person" || op["x-launchway-scope"] === "organization") {
    return "member";
  }
  return null;
}

function permissionOf(doc: Readonly<Record<string, unknown>>, name: unknown): Permission | null {
  if (typeof name !== "string") {
    return null;
  }
  const p = record(record(doc["x-launchway-permissions"])[name]);
  return { name, description: text(p.description), held: text(p.held), roles: strings(p.roles) };
}

function operationOf(doc: Readonly<Record<string, unknown>>, path: string, method: string, op: unknown): Operation[] {
  if (!isRecord(op) || typeof op.operationId !== "string") {
    return [];
  }
  const stepUp = op["x-launchway-step-up"];
  return [
    {
      id: op.operationId,
      method: method.toUpperCase(),
      path,
      part: strings(op.tags)[0] ?? "other",
      summary: text(op.summary) ?? op.operationId,
      description: text(op.description),
      params: paramsOf(doc, op.parameters),
      body: op.requestBody === undefined ? null : bodyOf(doc, op.requestBody),
      answers: answersOf(doc, op.responses),
      sender: senderOf(op),
      permission: permissionOf(doc, op["x-launchway-permission"]),
      stepUp: typeof stepUp === "number" ? stepUp : null,
      ceremony: op["x-launchway-ceremony"] !== undefined || op["x-launchway-sets-cookies"] !== undefined,
      stream: op["x-launchway-stream"] !== undefined,
      idempotency: text(op["x-launchway-idempotency"]),
      errorCodes: strings(op["x-launchway-error-codes"]),
    },
  ];
}

function partsOf(doc: Readonly<Record<string, unknown>>, operations: readonly Operation[]): Part[] {
  const described = new Map<string, string | null>();
  for (const t of Array.isArray(doc.tags) ? doc.tags : []) {
    const tag = record(t);
    if (typeof tag.name === "string") {
      described.set(tag.name, text(tag.description));
    }
  }
  const named = [...described.keys(), ...operations.map((o) => o.part)];
  return [...new Set(named)]
    .map((name) => ({
      name,
      description: described.get(name) ?? null,
      operations: operations.filter((o) => o.part === name),
    }))
    .filter((p) => p.operations.length > 0);
}

/** readReference reads an OpenAPI document as the explorer shows it: the operations in the order of their addresses, and the
 * parts in the order the document lists its tags. */
export function readReference(raw: unknown): Reference {
  const doc = record(raw);
  const paths = record(doc.paths);
  const operations = Object.keys(paths)
    .sort()
    .flatMap((path) => methods.flatMap((m) => operationOf(doc, path, m, record(paths[path])[m])));
  const info = record(doc.info);
  return {
    title: text(info.title),
    version: text(info.version),
    parts: partsOf(doc, operations),
    operations,
    resolve: (schema) => {
      const found = component(doc, schema);
      return isRecord(found) ? found : null;
    },
  };
}

/** refName is the name of the schema a $ref names, or null when the schema is not a reference. */
export function refName(schema: Schema): string | null {
  const ref = schema.$ref;
  return typeof ref === "string" ? (ref.split("/").pop() ?? null) : null;
}

/** matches says whether an operation holds every word of a search, in its id, summary, method, address, part or permission. */
export function matches(op: Operation, words: string): boolean {
  const hay = `${op.id} ${op.summary} ${op.method} ${op.path} ${op.part} ${op.permission?.name ?? ""}`.toLowerCase();
  return words
    .toLowerCase()
    .split(/\s+/)
    .every((w) => hay.includes(w));
}
