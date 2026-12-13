import { type Answer, ApiError, call } from "../api/http.ts";

/** One check of the server: what was asked, and the answer or the error. */
export type Check = {
  readonly name: string;
  readonly answer:
    | { readonly ok: true; readonly text: string; readonly requestId: string | null }
    | { readonly ok: false; readonly error: ApiError };
};

/** The contract's own description of itself, as the server sends it: only the members the shell reads. */
type ContractInfo = { readonly title: string; readonly version: string };

function isRecord(v: unknown): v is Readonly<Record<string, unknown>> {
  return typeof v === "object" && v !== null && !Array.isArray(v);
}

/** contractInfo reads the title and version of an OpenAPI document; null when it has none. */
export function contractInfo(doc: unknown): ContractInfo | null {
  const info = isRecord(doc) ? doc.info : null;
  if (!isRecord(info) || typeof info.title !== "string" || typeof info.version !== "string") {
    return null;
  }
  return { title: info.title, version: info.version };
}

async function one<T>(name: string, ask: () => Promise<Answer<T>>, say: (data: T) => string): Promise<Check> {
  try {
    const a = await ask();
    return { name, answer: { ok: true, text: say(a.data), requestId: a.requestId } };
  } catch (err) {
    if (err instanceof ApiError) {
      return { name, answer: { ok: false, error: err } };
    }
    throw err;
  }
}

/** checkServer asks the server whether it runs, whether it is ready and what contract it serves, all at once. */
export function checkServer(signal: AbortSignal): Promise<readonly Check[]> {
  return Promise.all([
    one(
      "Running",
      () => call("getHealth", {}, signal),
      () => "Yes",
    ),
    one(
      "Ready",
      () => call("getReadiness", {}, signal),
      () => "Yes: every dependency answers",
    ),
    one(
      "Contract",
      () => call("getContract", {}, signal),
      (doc) => {
        const info = contractInfo(doc);
        return info === null ? "A document without a title or version" : `${info.title}, version ${info.version}`;
      },
    ),
  ]);
}
