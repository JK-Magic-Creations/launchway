// A reader of the shape of a pipeline file, not of YAML: just enough to find what the runway draws (the pipeline's name, what starts it,
// and each step with the steps it waits for and the line it says it is for). It reads the forms the file's format uses: plain keys with an
// indented body, lists with a dash, short flow lists and mappings written on one line, and text blocks, which it skips. Anything else
// it refuses by saying so, and never draws a guess: a tab, an anchor, a second document, a key or a name that is quoted or in brackets,
// a key written twice, a quoted value or a flow collection that goes over several lines. A picture of a file the server accepts is the
// graph the server reads or none (a test holds it to what the server's own parser does with a table of files). It is no check of the
// file: the server reads the file when a run starts, and says there what is wrong with it.

type Line = { readonly indent: number; readonly text: string };

/** A key of a mapping: what is written after its colon, the dash items of its list, and the keys indented under it. */
export type Node = {
  readonly key: string;
  readonly inline: string;
  readonly items: readonly string[];
  readonly children: readonly Node[];
  /** The lines of a list written with dashes, for entriesOf. */
  readonly list?: readonly Line[];
};

const blockScalar = /(?::|-)\s+[|>][+-]?[0-9]?$/;

/** A character of a line with where it stands: inside quotes, how deep in brackets, and whether a value (or a key) starts with it. */
type Spot = {
  readonly c: string;
  readonly at: number;
  readonly quoted: boolean;
  readonly depth: number;
  readonly starts: boolean;
};

/** Where a walk stands: how deep in brackets, the quote it is inside (or ""), and whether a value (or a key) starts at the next character. */
type Place = { depth: number; quote: string; starts: boolean };

const isQuote = (c: string): boolean => c === '"' || c === "'";
/** Nothing, or white space, comes next. */
const spaced = (next: string): boolean => /^\s?$/.test(next);

/** inQuote moves the walk over a character of a quoted value, and says how many more it took: a backslash in a double-quoted value
 * takes the character after it, and two single quotes in a single-quoted one are one. */
function inQuote(at: Place, c: string, next: string): number {
  const takes = at.quote === '"' ? c === "\\" : c === "'" && next === "'";
  at.quote = !takes && c === at.quote ? "" : at.quote;
  return takes && next !== "" ? 1 : 0;
}

/** Whether a value starts after this character: it is a space or a dash at the start of one, or what ends a key or an item. */
function startsAfter(at: Place, c: string, next: string, inFlow: boolean): boolean {
  const gap = at.starts && (/\s/.test(c) || (c === "-" && spaced(next)));
  return gap || (c === ":" && spaced(next)) || ((inFlow || at.depth > 0) && c === ",");
}

/** outside moves the walk over a character that is not in quotes. A quote opens a quoted value only where a value starts (after a
 * colon, a dash, a comma or a bracket: an apostrophe inside plain text is only text). */
function outside(at: Place, c: string, next: string, inFlow: boolean): void {
  if (at.starts && isQuote(c)) {
    at.quote = c;
    at.starts = false;
    return;
  }
  const open = at.starts && (c === "[" || c === "{");
  at.depth += open ? 1 : at.depth > 0 && (c === "]" || c === "}") ? -1 : 0;
  at.starts = open || startsAfter(at, c, next, inFlow);
}

/** walk goes over the characters of a text, knowing what is quoted and how deep in brackets each is. open says a quote is not closed by
 * the end of the text. inFlow says the text is what is inside a flow collection, where a comma starts the next value. */
function walk(text: string, inFlow = false): { readonly spots: readonly Spot[]; readonly open: boolean } {
  const spots: Spot[] = [];
  const place: Place = { depth: 0, quote: "", starts: true };
  for (let at = 0; at < text.length; at += 1) {
    const c = text.charAt(at);
    const next = text.charAt(at + 1);
    const inside = place.quote !== "";
    spots.push({ c, at, quoted: inside || (place.starts && isQuote(c)), depth: place.depth, starts: place.starts });
    let took = 0;
    if (inside) {
      took = inQuote(place, c, next);
    } else {
      outside(place, c, next, inFlow);
    }
    if (took > 0) {
      at += took;
      spots.push({ c: next, at, quoted: true, depth: place.depth, starts: false });
    }
  }
  return { spots, open: place.quote !== "" };
}

/** withoutComment cuts a comment (a hash after a space, outside quotes) off the end of a line. */
export function withoutComment(line: string): string {
  for (const s of walk(line).spots) {
    if (s.c === "#" && !s.quoted && (s.at === 0 || /\s/.test(line.charAt(s.at - 1)))) {
      return line.slice(0, s.at);
    }
  }
  return line;
}

/** refusal says why a line is in a form the page does not read, or nothing when it is. */
function refusal(whole: string, body: string, n: number): string | null {
  const at = `line ${n + 1}`;
  const { spots, open } = walk(body);
  if (/^ *\t/.test(whole)) {
    return `${at} is indented with a tab`;
  }
  if (body.startsWith("%") || spots.some((s) => s.starts && !s.quoted && "&*!".includes(s.c))) {
    return `${at} uses an anchor, an alias, a tag or a directive`;
  }
  return open ? `${at} starts a quoted value that goes over more than one line` : null;
}

type Raw = { readonly n: number; readonly whole: string; readonly indent: number; readonly body: string };

/** rawLines walks the lines of a text that are not blank, not a comment and not the body of a text block. */
function* rawLines(text: string): Generator<Raw> {
  let skipFrom: number | null = null;
  for (const [n, raw] of text.split("\n").entries()) {
    const whole = raw.replace(/\r$/, "");
    const indent = whole.length - whole.trimStart().length;
    if (skipFrom !== null && (whole.trim() === "" || indent > skipFrom)) {
      continue;
    }
    const body = withoutComment(whole).trimEnd();
    skipFrom = body.trim() !== "" && blockScalar.test(body) ? indent : null;
    if (body.trim() !== "") {
      yield { n, whole, indent, body };
    }
  }
}

const documentWords = "the file holds more than one YAML document";

/** linesOf reads the lines that hold structure: no blank line, no comment, no body of a text block. A form it does not read is why.
 * A start marker may open the file and an end marker may close it, as the server reads them; anything after the end is a second document. */
function linesOf(text: string): readonly Line[] | string {
  const out: Line[] = [];
  let started = false;
  let ended = false;
  for (const { n, whole, indent, body } of rawLines(text)) {
    const why = refusal(whole, body, n);
    if (why !== null) {
      return why;
    }
    const marker = body === "---" || body === "...";
    if (ended || (marker && body === "---" && (out.length > 0 || started))) {
      return documentWords;
    }
    ended = body === "...";
    started = started || body === "---";
    if (!marker) {
      out.push({ indent, text: body.trim() });
    }
  }
  return out;
}

/** splitOutside splits a text at a character that is not inside quotes or brackets. */
function splitOutside(text: string, at: string): string[] {
  const parts: string[] = [];
  let from = 0;
  for (const s of walk(text, true).spots) {
    if (s.c === at && !s.quoted && s.depth === 0) {
      parts.push(text.slice(from, s.at));
      from = s.at + 1;
    }
  }
  parts.push(text.slice(from));
  return parts;
}

/** unquoted is a scalar as written, with its quotes taken off and the escapes of a double-quoted one read, or null when it is not one
 * the page reads (it starts with a bracket, a brace, an indicator or a backslash, or its quotes do not hold it whole). */
export function unquoted(text: string): string | null {
  const t = text.trim();
  const first = t.charAt(0);
  if (first === "'") {
    const inner = t.slice(1, -1);
    return t.length >= 2 && t.endsWith("'") && !inner.replaceAll("''", "").includes("'")
      ? inner.replaceAll("''", "'")
      : null;
  }
  if (first === '"') {
    try {
      const value: unknown = JSON.parse(t);
      return typeof value === "string" ? value : null;
    } catch {
      return null;
    }
  }
  return /^[[\]{}&*!|>%@`\\]/.test(t) ? null : t;
}

/** A key the page reads: plain, with no space. A quoted key, one in brackets or braces, a merge key and the like are refused. */
const plainKey = /^[A-Za-z0-9_][A-Za-z0-9_.-]*$/;

/** keyOf splits "key: rest" at the colon that ends the key; a key that is not a plain one is no key. */
function keyOf(text: string): { readonly key: string; readonly rest: string } | null {
  const colon = text.search(/:(?:\s|$)/);
  const key = text.slice(0, Math.max(colon, 0));
  return colon === -1 || !plainKey.test(key) ? null : { key, rest: text.slice(colon + 1).trim() };
}

const dashed = /^-(?:\s|$)/;

/** bodyEnd is where the lines under the key at lines[i] end: those indented more, and, for a key with nothing after its colon, the list
 * written at the key's own indent. */
function bodyEnd(lines: readonly Line[], i: number, indent: number, empty: boolean): number {
  let j = i + 1;
  while (j < lines.length) {
    const next = lines[j];
    if (next === undefined || (next.indent <= indent && !(empty && next.indent === indent && dashed.test(next.text)))) {
      break;
    }
    j += 1;
  }
  return j;
}

/** parseBlock reads the keys of one mapping, whose lines all start at the indent of the first. */
function parseBlock(lines: readonly Line[]): readonly Node[] | string {
  const first = lines[0];
  if (first === undefined) {
    return [];
  }
  const nodes: Node[] = [];
  let i = 0;
  while (i < lines.length) {
    const line = lines[i];
    const split = line === undefined || line.indent !== first.indent ? null : keyOf(line.text);
    if (line === undefined || split === null) {
      return `${line?.text ?? "a line"} is not a key of a mapping the page reads`;
    }
    if (nodes.some((n) => n.key === split.key)) {
      return `the key ${split.key} is written twice`;
    }
    const j = bodyEnd(lines, i, first.indent, split.rest === "");
    const node = nodeOf(split.key, split.rest, lines.slice(i + 1, j));
    if (typeof node === "string") {
      return node;
    }
    nodes.push(node);
    i = j;
  }
  return nodes;
}

/** nodeOf reads the body of a key: a list when its lines start with a dash, else the keys indented under it. */
function nodeOf(key: string, inline: string, body: readonly Line[]): Node | string {
  const first = body[0];
  if (inline !== "" || first === undefined) {
    return { key, inline, items: [], children: [] };
  }
  if (dashed.test(first.text)) {
    const items = body
      .filter((l) => l.indent === first.indent && dashed.test(l.text))
      .map((l) => l.text.slice(1).trim());
    return { key, inline, items, children: [], list: body };
  }
  const children = parseBlock(body);
  return typeof children === "string" ? children : { key, inline, items: [], children };
}

/** One entry of a list: what is written after its dash when it is not a mapping of indented keys, or those keys. */
export type Entry = { readonly inline: string; readonly children: readonly Node[] };

/** entryOf reads one entry of a list from its dash line and the lines indented under it. */
function entryOf(dash: Line, under: readonly Line[]): Entry | string {
  const rest = dash.text.slice(1).trimStart();
  if (rest !== "" && keyOf(rest) === null) {
    return under.length === 0
      ? { inline: rest, children: [] }
      : `${dash.text} is not an entry of a list the page reads`;
  }
  const first = { indent: dash.indent + dash.text.length - rest.length, text: rest };
  const children = parseBlock(rest === "" ? under : [first, ...under]);
  return typeof children === "string" ? children : { inline: "", children };
}

/** entriesOf reads the entries of a list written with dashes, each with the keys of its mapping, or says why it cannot. */
export function entriesOf(node: Node): readonly Entry[] | string {
  const body = node.list ?? [];
  const indent = body[0]?.indent ?? 0;
  const entries: Entry[] = [];
  let i = 0;
  while (i < body.length) {
    const dash = body[i];
    if (dash === undefined || dash.indent !== indent || !dashed.test(dash.text)) {
      return `${dash?.text ?? "a line"} is not an entry of a list the page reads`;
    }
    let j = i + 1;
    while ((body[j]?.indent ?? 0) > indent) {
      j += 1;
    }
    const entry = entryOf(dash, body.slice(i + 1, j));
    if (typeof entry === "string") {
      return entry;
    }
    entries.push(entry);
    i = j;
  }
  return entries;
}

/** shapeOf reads a file's text into the keys of its top mapping, or says why it cannot. */
export function shapeOf(text: string): readonly Node[] | string {
  const lines = linesOf(text);
  if (typeof lines === "string") {
    return lines;
  }
  if (lines.length === 0 || lines.some((l) => l.indent < (lines[0]?.indent ?? 0))) {
    return "the file is not a mapping of keys";
  }
  return parseBlock(lines);
}

/** flowItems reads a list written in brackets on one line; anything else is not one, nor is a list of anything but text. */
export function flowItems(text: string): readonly string[] | null {
  const t = text.trim();
  if (!t.startsWith("[") || !t.endsWith("]")) {
    return null;
  }
  const inner = t.slice(1, -1);
  const items = inner.trim() === "" ? [] : splitOutside(inner, ",").map(unquoted);
  return items.every((i): i is string => i !== null) ? items : null;
}

/** flowPairs reads a mapping written in braces on one line, as the text of each value by its key; a key written twice is no mapping. */
export function flowPairs(text: string): ReadonlyMap<string, string> | null {
  const t = text.trim();
  if (!t.startsWith("{") || !t.endsWith("}")) {
    return null;
  }
  const pairs = new Map<string, string>();
  const inner = t.slice(1, -1);
  for (const part of inner.trim() === "" ? [] : splitOutside(inner, ",")) {
    const split = keyOf(part.trim());
    if (split === null || pairs.has(split.key)) {
      return null;
    }
    pairs.set(split.key, split.rest);
  }
  return pairs;
}
