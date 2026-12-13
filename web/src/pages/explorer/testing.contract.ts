// For tests only: the committed contract, api/openapi.yaml, as the server serves it from getContract (as JSON), so the
// explorer's tests read the same operations the server publishes, and fail when the contract holds something the explorer
// cannot show.
import { readFileSync } from "node:fs";
import path from "node:path";
import { parse } from "yaml";

/** served is the committed contract as a parsed document, a fresh copy each time. */
export function served(): Record<string, unknown> {
  const file = path.resolve(import.meta.dirname, "..", "..", "..", "..", "api", "openapi.yaml");
  return parse(readFileSync(file, "utf8")) as Record<string, unknown>;
}
