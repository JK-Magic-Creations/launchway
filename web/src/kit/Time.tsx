const format = new Intl.DateTimeFormat(undefined, { dateStyle: "medium", timeStyle: "short" });

/** formatTime writes a moment the server sent in the reader's own time zone and words; a value that is not a time is
 * returned as the server sent it. */
export function formatTime(at: string): string {
  const t = new Date(at);
  return Number.isNaN(t.getTime()) ? at : format.format(t);
}

/** Time shows a moment the server sent, in the reader's words, with the exact value kept for machines. */
export function Time({ at }: { readonly at: string }) {
  return <time dateTime={at}>{formatTime(at)}</time>;
}
