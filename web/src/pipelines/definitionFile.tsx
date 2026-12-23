import type { useRead } from "../app/useRead.ts";

export type FileRead = ReturnType<typeof useRead<import("../api/contract.gen.ts").Schemas["GitBlob"] | null>>;

/** textOf is the file's text when it is text the server showed whole, else nothing. */
export function textOf(read: FileRead): string | null {
  const blob = read.state === "done" ? read.value : null;
  const shown = blob?.kind === "file" && !blob.binary && blob.encoding !== "base64" && !blob.truncated;
  return shown ? (blob.content ?? "") : null;
}
