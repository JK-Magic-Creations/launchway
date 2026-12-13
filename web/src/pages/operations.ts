/** An operation the server offers, as its contract describes it. */
export type Offered = {
  readonly id: string;
  readonly method: string;
  readonly path: string;
  readonly summary: string;
  readonly signIn: boolean;
};

function isRecord(v: unknown): v is Readonly<Record<string, unknown>> {
  return typeof v === "object" && v !== null && !Array.isArray(v);
}

const methods = ["get", "put", "post", "delete", "patch"] as const;

/** offered lists the operations of an OpenAPI document, in the order of their addresses. Anything that is not an operation the
 * shell can describe is left out of the list, never guessed. */
export function offered(doc: unknown): readonly Offered[] {
  const paths = isRecord(doc) ? doc.paths : null;
  if (!isRecord(paths)) {
    return [];
  }
  const out: Offered[] = [];
  for (const path of Object.keys(paths).sort()) {
    const item = paths[path];
    if (!isRecord(item)) {
      continue;
    }
    for (const method of methods) {
      const op = item[method];
      if (isRecord(op) && typeof op.operationId === "string") {
        out.push({
          id: op.operationId,
          method: method.toUpperCase(),
          path,
          summary: typeof op.summary === "string" ? op.summary : op.operationId,
          signIn: op["x-launchway-auth"] !== "none",
        });
      }
    }
  }
  return out;
}
