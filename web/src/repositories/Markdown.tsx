// A renderer of the Markdown of a repository's documents. It builds elements from the text, so nothing the author wrote is ever read
// as HTML: a tag is shown as the text it is. It loads nothing: the content security policy allows pictures of this application only,
// so a picture is a link with its description. The text is someone else's, so the work is bounded: every pattern stops at the next
// mark or after a few characters, a long line is not parsed, and a document that would draw too much goes on as plain text.

import { Fragment, type ReactNode } from "react";
import { Link } from "../kit/Link.tsx";
import { Runs } from "./Highlighted.tsx";
import { highlight, languageOf } from "./highlight.ts";
import { type Place, slug, targetOf } from "./links.ts";
import "./markdown.css";

/** A paragraph or a line longer than this is shown as plain text, and no pattern is tried on it. */
const longest = 5000;

/** How many blocks, items, cells and marks a document draws before the rest of it is shown as plain text. */
const most = 10_000;

/** The widest and the longest table drawn. */
const mostColumns = 32;
const mostRows = 500;

/** How deep a mark is read inside a mark. */
const deepest = 3;

/** How many runs of color the code of one document has. */
const mostColors = 20_000;

const marks =
  /`([^`]+)`|\*\*([^*]+)\*\*|\*([^*\s][^*]*)\*|(!?)\[((?:!\[[^[\]]*\]\([^()\s]*\))|[^[\]]*)\]\(\s{0,8}<?([^()\s<>]*)>?(?:\s{1,8}"[^"]{0,300}")?\s{0,8}\)|<((?:https?|mailto):[^<>\s]+)>|(\bhttps?:\/\/[^\s<>()[\]"'`]*[^\s<>()[\]"'`.,;:!?*_])/g;

/** The lines of the document, the line read next, and what may still be drawn. */
type Reader = {
  readonly lines: readonly string[];
  at: number;
  left: number;
  readonly colors: { left: number };
};

function anchor(key: number, address: string, children: ReactNode, place: Place | null): ReactNode {
  const target = targetOf(address, place);
  if (target === null) {
    return <Fragment key={key}>{children}</Fragment>;
  }
  if (target.kind === "inside") {
    return (
      <Link key={key} to={target.href}>
        {children}
      </Link>
    );
  }
  return target.kind === "heading" ? (
    <a key={key} href={target.href}>
      {children}
    </a>
  ) : (
    <a key={key} href={target.href} rel="noopener noreferrer nofollow" target="_blank">
      {children}
    </a>
  );
}

/** Where a mark is read: the document's place and reader, and how many marks it is inside. */
type Within = { readonly place: Place | null; readonly doc: Reader; readonly depth: number };

function marked(m: RegExpExecArray, key: number, within: Within): ReactNode {
  const { place } = within;
  const deeper = { ...within, depth: within.depth + 1 };
  const [, code, bold, italic, picture, text, address, angled, bare] = m;
  if (code !== undefined) {
    return <code key={key}>{code}</code>;
  }
  if (bold !== undefined) {
    return <strong key={key}>{inline(bold, deeper)}</strong>;
  }
  if (italic !== undefined) {
    return <em key={key}>{italic}</em>;
  }
  if (address !== undefined) {
    const label = picture === "!" ? `[picture: ${text || "no description"}]` : inline(text ?? "", deeper);
    return anchor(key, address, label, place);
  }
  const whole = angled ?? bare ?? "";
  return anchor(key, whole, whole, place);
}

/** inline reads the marks inside a line: code, bold, italic, links, pictures and bare web addresses. */
function inline(text: string, within: Within): ReactNode[] {
  if (text.length > longest || within.depth > deepest) {
    return [text];
  }
  const out: ReactNode[] = [];
  const re = new RegExp(marks);
  let last = 0;
  for (let m = re.exec(text); m !== null && within.doc.left > 0; m = re.exec(text)) {
    within.doc.left -= 1;
    out.push(text.slice(last, m.index), marked(m, m.index, within));
    last = m.index + m[0].length;
  }
  out.push(text.slice(last));
  return out;
}

/** The cells of a table row: split at the pipes that are not escaped or inside code; the pipes at the edges are not cells. */
function cells(line: string): string[] {
  const out: string[] = [];
  let cell = "";
  let code = false;
  for (let i = 0; i < line.length; i++) {
    const ch = line[i];
    if (ch === "\\" && line[i + 1] === "|") {
      cell += "|";
      i++;
    } else if (ch === "|" && !code) {
      out.push(cell.trim());
      cell = "";
    } else {
      code = ch === "`" ? !code : code;
      cell += ch;
    }
  }
  out.push(cell.trim());
  if (out[0] === "") {
    out.shift();
  }
  if (out[out.length - 1] === "") {
    out.pop();
  }
  return out;
}

const divider = /^[\s|:-]+$/;

const fence = /^\s{0,3}(```|~~~)\s*([\w+#.-]*)/;
const heading = /^(#{1,6})\s([\s\S]*)$/;
const bullet = /^\s*[-*+]\s+/;
const numbered = /^\s*\d{1,9}[.)]\s+/;
const quote = /^>\s?/;

const line = (r: Reader) => r.lines[r.at] ?? "";
const short = (text: string) => text.length <= longest;

function tableAt(r: Reader): boolean {
  const next = r.lines[r.at + 1] ?? "";
  return (
    line(r).includes("|") &&
    short(next) &&
    next.includes("-") &&
    divider.test(next) &&
    cells(line(r)).length === cells(next).length
  );
}

/** take reads the lines from here that pass the test, and always the first. */
function take(r: Reader, goes: (text: string) => boolean): string[] {
  const out = [line(r)];
  for (r.at++; r.at < r.lines.length && goes(line(r)); r.at++) {
    out.push(line(r));
  }
  return out;
}

function codeBlock(r: Reader, mark: string, language: string): ReactNode {
  const body: string[] = [];
  const first = r.at;
  for (r.at++; r.at < r.lines.length && !line(r).trim().startsWith(mark); r.at++) {
    body.push(line(r));
  }
  r.at++;
  const colored = highlight(body, languageOf(`x.${language}`), r.colors);
  return (
    <section className="md-code" aria-label={language === "" ? "Code" : `Code, ${language}`}>
      <pre>
        <code>
          {colored.map((runs, i) => {
            // A line of the block is named by its line in the document.
            const at = first + i;
            return (
              <Fragment key={at}>
                {i === 0 ? null : "\n"}
                <Runs runs={runs} />
              </Fragment>
            );
          })}
        </code>
      </pre>
    </section>
  );
}

function table(r: Reader, place: Place | null): ReactNode {
  const head = cells(line(r));
  if (head.length > mostColumns) {
    // Too wide to draw: from here the document is plain text.
    r.left = 0;
    return null;
  }
  r.at += 2;
  const rows: { readonly at: number; readonly cells: string[] }[] = [];
  const within = { place, doc: r, depth: 0 };
  const columns = head.map((name, at) => ({ name, at }));
  const names = columns.map((c) => (
    <th key={c.at} scope="col">
      {inline(c.name, within)}
    </th>
  ));
  const goes = () => r.at < r.lines.length && short(line(r)) && line(r).includes("|");
  for (; goes() && r.left > 0 && rows.length < mostRows; r.at++) {
    r.left -= columns.length;
    rows.push({ at: r.at, cells: cells(line(r)) });
  }
  const body = rows.map((row) => (
    <tr key={row.at}>
      {columns.map((c) => (
        <td key={c.at}>{inline(row.cells[c.at] ?? "", within)}</td>
      ))}
    </tr>
  ));
  if (goes()) {
    r.left = 0;
  }
  return (
    <section className="md-table" aria-label={`Table: ${head.join(", ")}`}>
      <table>
        <thead>
          <tr>{names}</tr>
        </thead>
        <tbody>{body}</tbody>
      </table>
    </section>
  );
}

function list(r: Reader, mark: RegExp, place: Place | null): ReactNode {
  const items: { readonly at: number; readonly text: string }[] = [];
  while (r.left > 0 && r.at < r.lines.length && short(line(r)) && mark.test(line(r))) {
    r.left -= 1;
    const at = r.at;
    // A line set in under an item goes on with it.
    const parts = take(r, (t) => short(t) && /^\s+\S/.test(t) && !bullet.test(t) && !numbered.test(t));
    items.push({
      at,
      text: parts
        .map((p) => p.trim())
        .join(" ")
        .replace(mark, ""),
    });
  }
  const List = mark === numbered ? "ol" : "ul";
  return (
    <List>
      {items.map((item) => (
        <li key={item.at}>{inline(item.text, { place, doc: r, depth: 0 })}</li>
      ))}
    </List>
  );
}

const plain = (text: string) =>
  short(text) && text.trim() !== "" && ![fence, heading, bullet, numbered, quote].some((re) => re.test(text));

/** The level a heading is drawn at: under the card's own heading, and never more than one below the heading before it. */
function levelOf(written: number, before: { level: number }): "h3" | "h4" | "h5" | "h6" {
  before.level = Math.min(written + 2, before.level + 1, 6);
  before.level = Math.max(before.level, 3);
  return `h${before.level as 3 | 4 | 5 | 6}`;
}

function block(r: Reader, place: Place | null, before: { level: number }): ReactNode {
  const text = line(r);
  const within = { place, doc: r, depth: 0 };
  if (!short(text)) {
    r.at++;
    return <p>{text}</p>;
  }
  const code = fence.exec(text);
  if (code !== null) {
    return codeBlock(r, code[1] ?? "", code[2] ?? "");
  }
  const title = heading.exec(text);
  if (title !== null) {
    r.at++;
    const Level = levelOf(title[1]?.length ?? 1, before);
    const said = (title[2] ?? "").trim();
    return <Level id={`md-${slug(said)}`}>{inline(said, within)}</Level>;
  }
  if (bullet.test(text) || numbered.test(text)) {
    return list(r, bullet.test(text) ? bullet : numbered, place);
  }
  if (quote.test(text)) {
    const said = take(r, (t) => short(t) && quote.test(t));
    return <blockquote>{inline(said.map((t) => t.replace(quote, "")).join(" "), within)}</blockquote>;
  }
  if (tableAt(r)) {
    return table(r, place);
  }
  return <p>{inline(take(r, plain).join(" "), within)}</p>;
}

/** Markdown draws a document: headings, paragraphs, lists, quotes, tables and code. */
export function Markdown({ text, place }: { readonly text: string; readonly place: Place | null }) {
  // A comment of the source is not part of what it says.
  const lines = text
    .replace(/\r\n?/g, "\n")
    .replace(/<!--[\s\S]*?(-->|$)/g, "")
    .split("\n");
  const r: Reader = { lines, at: 0, left: most, colors: { left: mostColors } };
  const before = { level: 2 };
  const blocks: ReactNode[] = [];
  while (r.at < r.lines.length && r.left > 0) {
    if (line(r).trim() === "") {
      r.at++;
    } else {
      const at = r.at;
      r.left -= 1;
      blocks.push(<Fragment key={at}>{block(r, place, before)}</Fragment>);
    }
  }
  return (
    <div className="md">
      {blocks}
      {r.at < r.lines.length ? (
        <>
          <p role="note">The rest of this document is too large to draw, and is shown as plain text.</p>
          <section className="md-code" aria-label="The rest of the document">
            <pre>
              <code>{r.lines.slice(r.at).join("\n")}</code>
            </pre>
          </section>
        </>
      ) : null}
    </div>
  );
}
