// The text of a step's log as the page draws it: plain text, one line to an item, never markup. A log is the output of the customer's
// code, so nothing in it is believed: terminal escapes are removed (no terminal is emulated, so a color or a cursor move is simply
// not drawn), and the page keeps to a bounded part of what it holds.

const ESC = String.fromCharCode(27);
const BEL = String.fromCharCode(7);

/** A terminal escape as a terminal wrote it: ESC [ ... a final byte, ESC ] ... ended by BEL or ESC \ (a title or a link), and a lone ESC and
 * the next character. The server sends no ESC (see replaced), so this is defence in depth: an escape that is not ended on its own line
 * is not removed, and no body goes past a line end. */
const escapes = new RegExp(
  `${ESC}(?:\\[[0-?]*[ -/]*[@-~]|\\][^${BEL}${ESC}\\n]*(?:${BEL}|${ESC}\\\\)|[@-Z\\\\-_])`,
  "g",
);

/** What the server sends: it replaces every control character but the line feed and the tab (ESC, BEL and CR among them) with U+FFFD, so
 * an escape sequence arrives with U+FFFD where its ESC and its BEL were, and the mark can no more be told from a carriage return or
 * from a byte that was not text. This removes only the forms that cannot be text: a color or a cursor move (a bracket, digits and
 * semicolons, a letter) and a title or a link (a bracket, a number, a semicolon, a body that stays on its line, and the next mark).
 * Anything else, a mark with a letter after it, a progress line, a body that is never ended, is shown as it is, mark and all: this may
 * show stray junk and never hides a printable character. */
const replaced = /\uFFFD(?:\[\??[0-9;]+[A-Za-z]|\][0-9]+;[^\uFFFD\n]*\uFFFD)/g;
/** Any other control character but the line feed, the tab and the carriage return. */
const stray = new RegExp(
  `[${String.fromCharCode(0)}-${String.fromCharCode(8)}\\v\\f${String.fromCharCode(14)}-${String.fromCharCode(31)}${String.fromCharCode(127)}]`,
  "g",
);

/** plain removes the terminal escapes (in the forms above) and any other control character but the line feed, the tab and the carriage return from a text. */
export function plain(text: string): string {
  return text.replace(escapes, "").replace(replaced, "").replace(stray, "");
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
