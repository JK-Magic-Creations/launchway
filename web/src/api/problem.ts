import type { Schemas } from "./contract.gen.ts";

type Problem = Schemas["Problem"];
export type Violation = Schemas["Violation"];

function isRecord(value: unknown): value is Readonly<Record<string, unknown>> {
  return typeof value === "object" && value !== null && !Array.isArray(value);
}

function violations(value: unknown): readonly Violation[] {
  if (!Array.isArray(value)) {
    return [];
  }
  return value.flatMap((v: unknown) =>
    isRecord(v) && typeof v.pointer === "string" && typeof v.message === "string"
      ? [{ pointer: v.pointer, message: v.message }]
      : [],
  );
}

/** readProblem returns the problem document (RFC 9457) in a body, or null when the body is not one: every member the contract
 * requires must be there with its type. */
export function readProblem(body: unknown): Problem | null {
  if (!isRecord(body)) {
    return null;
  }
  const { type, title, status, code, request_id: requestId, detail } = body;
  if (
    typeof type !== "string" ||
    typeof title !== "string" ||
    typeof status !== "number" ||
    typeof code !== "string" ||
    typeof requestId !== "string"
  ) {
    return null;
  }
  return {
    type,
    title,
    status,
    code,
    request_id: requestId,
    ...(typeof detail === "string" ? { detail } : {}),
    violations: violations(body.violations),
  };
}
