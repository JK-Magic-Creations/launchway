// The text of a step's log as the page draws it: plain text, one line to an item, never markup. A log is the output of the customer's
// code, so nothing in it is believed: terminal escapes are removed (no terminal is emulated, so a color or a cursor move is simply
// not drawn), and the page keeps to a bounded part of what it holds.

const ESC = String.fromCharCode(27);
const BEL = String.fromCharCode(7);

/** A control sequence of a terminal: ESC [ ... a final byte, ESC ] ... ended by BEL or ESC \ (a title or a link), and a lone ESC and
 * the next character. The server replaces control characters with U+FFFD, so that mark in front of the same shapes is removed too. */
const escapes = new RegExp(
  `[${ESC}\\uFFFD](?:\\[[0-?]*[ -/]*[@-~]|\\][^${BEL}${ESC}]*(?:${BEL}|${ESC}\\\\|$)|[@-Z\\\\-_])`,
  "g",
);
/** Any other control character but the line feed, the tab and the carriage return. */
const stray = new RegExp(
  `[${String.fromCharCode(0)}-${String.fromCharCode(8)}\\v\\f${String.fromCharCode(14)}-${String.fromCharCode(31)}${String.fromCharCode(127)}]`,
  "g",
);

/** plain removes the terminal escapes and any other control character but the line feed, the tab and the carriage return from a text. */
export function plain(text: string): string {
  return text.replace(escapes, "").replace(stray, "");
}

/** linesOf splits a text into lines. A carriage return inside a line (a progress bar that writes over itself) keeps what was written
 * last, as a terminal would show it. A text that ends with a line feed has no empty last line. */
export function linesOf(text: string): readonly string[] {
  if (text === "") {
    return [];
  }
  const all = text.split("\n");
  if (all.length > 1 && all[all.length - 1] === "") {
    all.pop();
  }
  return all.map((l) => {
    const at = l.lastIndexOf("\r");
    if (at === -1) {
      return l;
    }
    // A line that ends with the carriage return of a Windows line ending is that line; one with more writes over itself.
    const last = l.endsWith("\r") ? l.slice(0, -1) : l;
    const over = last.lastIndexOf("\r");
    return over === -1 ? last : last.slice(over + 1);
  });
}

/** One piece of a log the page holds: where it starts and ends in the log, in bytes, and its text. */
export type Chunk = { readonly from: number; readonly to: number; readonly text: string };

/** The most characters of a log the page keeps while it follows one: the oldest pieces are let go, and read again if asked for. */
const heldMost = 2_000_000;

/** joined is the text of the pieces held, which are side by side in the order of the log. */
export function joined(chunks: readonly Chunk[]): string {
  return chunks.map((c) => c.text).join("");
}

/** trimmed lets go of the oldest pieces while more than heldMost characters are held, always keeping the newest. */
export function trimmed(chunks: readonly Chunk[]): readonly Chunk[] {
  let total = chunks.reduce((n, c) => n + c.text.length, 0);
  let skip = 0;
  while (total > heldMost && skip < chunks.length - 1) {
    total -= chunks[skip]?.text.length ?? 0;
    skip += 1;
  }
  return skip === 0 ? chunks : chunks.slice(skip);
}
