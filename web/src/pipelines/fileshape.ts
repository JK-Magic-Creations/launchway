// A reader of the shape of a pipeline file, not of YAML: just enough to find what the runway draws (the pipeline's name, what starts it,
// and each step with the steps it waits for and the line it says it is for). It reads the forms the file's format uses: keys with an
// indented body, lists with a dash, short flow lists and mappings written on one line, and text blocks, which it skips. Anything else
// (a tab, a second document, a flow collection that goes over several lines) it refuses by saying so, and never draws a guess. It is
// no check of the file: the server reads the file when a run starts, and says there what is wrong with it.

type Line = { readonly indent: number; readonly text: string };

/** A key of a mapping: what is written after its colon, the dash items of its list, and the keys indented under it. */
export type Node = {
  readonly key: string;
  readonly inline: string;
  readonly items: readonly string[];
  readonly children: readonly Node[];
};

const blockScalar = /(?::|-)\s+[|>][+-]?[0-9]?$/;

/** A character of a line with where it stands: inside quotes, and how deep in brackets. */
type Spot = { readonly c: string; readonly at: number; readonly quoted: boolean; readonly depth: number };

const brackets: Readonly<Record<string, number>> = { "[": 1, "{": 1, "]": -1, "}": -1 };

/** spots walks the characters of a text, knowing what is quoted and how deep in brackets each is. */
function* spots(text: string): Generator<Spot> {
  let depth = 0;
  let quote = "";
  for (let at = 0; at < text.length; at += 1) {
    const c = text.charAt(at);
    const quoted = quote !== "";
    yield { c, at, quoted, depth };
    quote = quoted ? (c === quote ? "" : quote) : `"'`.includes(c) ? c : "";
    depth += quoted ? 0 : (brackets[c] ?? 0);
  }
}

/** withoutComment cuts a comment (a hash after a space, outside quotes) off the end of a line. */
function withoutComment(line: string): string {
  for (const s of spots(line)) {
    if (s.c === "#" && !s.quoted && (s.at === 0 || /\s/.test(line.charAt(s.at - 1)))) {
      return line.slice(0, s.at);
    }
  }
  return line;
}

/** refusal says why a line is in a form the page does not read, or nothing when it is. */
function refusal(whole: string, body: string, n: number): string | null {
  if (/^ *\t/.test(whole)) {
    return `line ${n + 1} is indented with a tab`;
  }
  if (body.startsWith("%") || /(?:^|:\s+|-\s+)[&*!]/.test(body.trim())) {
    return `line ${n + 1} uses an anchor, an alias, a tag or a directive`;
  }
  return null;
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

/** linesOf reads the lines that hold structure: no blank line, no comment, no body of a text block. A form it does not read is why. */
function linesOf(text: string): readonly Line[] | string {
  const out: Line[] = [];
  let started = false;
  for (const { n, whole, indent, body } of rawLines(text)) {
    const why = refusal(whole, body, n);
    if (why !== null) {
      return why;
    }
    if (body === "---" || body === "...") {
      if (out.length > 0 || started) {
        return "the file holds more than one YAML document";
      }
      started = body === "---";
    } else {
      out.push({ indent, text: body.trim() });
    }
  }
  return out;
}

/** splitOutside splits a text at a character that is not inside quotes or brackets. */
function splitOutside(text: string, at: string): string[] {
  const parts: string[] = [];
  let from = 0;
  for (const s of spots(text)) {
    if (s.c === at && !s.quoted && s.depth === 0) {
      parts.push(text.slice(from, s.at));
      from = s.at + 1;
    }
  }
  parts.push(text.slice(from));
  return parts;
}

/** unquoted is a scalar as written, with its quotes taken off. */
export function unquoted(text: string): string {
  const t = text.trim();
  const first = t.charAt(0);
  return t.length >= 2 && (first === '"' || first === "'") && t.endsWith(first) ? t.slice(1, -1) : t;
}

/** keyOf splits "key: rest" at the colon that ends the key. */
function keyOf(text: string): { readonly key: string; readonly rest: string } | null {
  const q = text.charAt(0);
  const end = q === '"' || q === "'" ? text.indexOf(q, 1) + 1 : 0;
  const colon = text.slice(end).search(/:(?:\s|$)/);
  if (colon === -1) {
    return null;
  }
  return { key: unquoted(text.slice(0, end + colon)), rest: text.slice(end + colon + 1).trim() };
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
      return `${line?.text ?? "a line"} is not a key of a mapping`;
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
    return { key, inline, items, children: [] };
  }
  const children = parseBlock(body);
  return typeof children === "string" ? children : { key, inline, items: [], children };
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

/** flowItems reads a list written in brackets on one line; anything else is not one. */
export function flowItems(text: string): readonly string[] | null {
  const t = text.trim();
  if (!t.startsWith("[") || !t.endsWith("]")) {
    return null;
  }
  const inner = t.slice(1, -1);
  return inner.trim() === "" ? [] : splitOutside(inner, ",").map(unquoted);
}

/** flowPairs reads a mapping written in braces on one line, as the text of each value by its key. */
export function flowPairs(text: string): ReadonlyMap<string, string> | null {
  const t = text.trim();
  if (!t.startsWith("{") || !t.endsWith("}")) {
    return null;
  }
  const pairs = new Map<string, string>();
  const inner = t.slice(1, -1);
  for (const part of inner.trim() === "" ? [] : splitOutside(inner, ",")) {
    const split = keyOf(part.trim());
    if (split === null) {
      return null;
    }
    pairs.set(split.key, split.rest);
  }
  return pairs;
}
