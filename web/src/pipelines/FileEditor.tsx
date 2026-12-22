import { type KeyboardEvent, type ReactNode, useEffect, useId, useRef, useState } from "react";
import type { Located, Span } from "./definition.ts";
import "./editor.surface.css";

const comment = /^(\s*)(#.*)$/;
const keyed = /^(\s*(?:- )*)([A-Za-z_][\w-]*)(:)(.*)$/;

/** colorOf colors one line of the file: comments, keys, and the plain values after them. It is for the eye only; what a line means is
 * read by the parser, never by this. */
function colorOf(line: string): ReactNode {
  const c = comment.exec(line);
  if (c !== null) {
    return (
      <>
        {c[1]}
        <span className="tok-comment">{c[2]}</span>
      </>
    );
  }
  const k = keyed.exec(line);
  if (k === null) {
    return line;
  }
  const [, lead, key, colon, rest] = k;
  const [value, note] = (rest ?? "").split(/(\s#.*)$/);
  return (
    <>
      {lead}
      <span className="tok-key">{key}</span>
      {colon}
      <span className={/^\s*(-?\d+(\.\d+)?|true|false)\s*$/.test(value ?? "") ? "tok-number" : "tok-value"}>
        {value}
      </span>
      {note === undefined ? null : <span className="tok-comment">{note}</span>}
    </>
  );
}

function lineIsIn(n: number, span: Span | null): boolean {
  return span !== null && n >= span.start && n <= span.end;
}

/** FileEditor is the file as text you can type in: line numbers, colors, a tab that indents, a band over the lines of the selected step,
 * and a mark on each line the parser refused. Tab indents; Escape, then Tab, leaves the box for the next control. */
export function FileEditor({
  value,
  saved,
  errors,
  highlight,
  reveal,
  onChange,
  onCaret,
  label = "The file",
  readOnly = false,
}: {
  readonly value: string;
  /** The saved text: lines that differ from it are marked as changed. */
  readonly saved: string;
  readonly errors: readonly Located[];
  readonly highlight: Span | null;
  /** Changes when the picture asks to show its step: the box scrolls to the lines. */
  readonly reveal: number;
  readonly onChange: (text: string) => void;
  readonly onCaret: (line: number) => void;
  readonly label?: string;
  readonly readOnly?: boolean;
}) {
  const box = useRef<HTMLTextAreaElement>(null);
  const frame = useRef<HTMLDivElement>(null);
  const [leaving, setLeaving] = useState(false);
  const keysId = useId();
  const was = new Set(saved.split("\n"));
  const lines = value.split("\n").map((text, i) => ({ text, n: i + 1 }));
  const bad = new Map(errors.filter((e) => e.line > 0).map((e) => [e.line, e.message]));

  useEffect(() => {
    // The picture asked to show a step: the lines come into view, the cursor stays where the person left it.
    if (reveal > 0 && highlight !== null && frame.current !== null) {
      const line = Number.parseFloat(getComputedStyle(frame.current).lineHeight) || 20;
      frame.current.scrollTop = Math.max(0, (highlight.start - 3) * line);
    }
  }, [reveal, highlight]);

  const keys = (e: KeyboardEvent<HTMLTextAreaElement>) => {
    if (e.key === "Escape") {
      setLeaving(true);
    } else if (e.key === "Tab" && !leaving) {
      e.preventDefault();
      const t = e.currentTarget;
      const at = t.selectionStart;
      onChange(`${t.value.slice(0, at)}  ${t.value.slice(t.selectionEnd)}`);
      requestAnimationFrame(() => t.setSelectionRange(at + 2, at + 2));
    }
  };
  const caret = () => {
    const t = box.current;
    if (t !== null) {
      onCaret(t.value.slice(0, t.selectionStart).split("\n").length);
    }
  };
  return (
    <>
      <span id={keysId} className="visually-hidden">
        Tab indents. Escape, then Tab, leaves the box.
      </span>
      <div className="file-code" ref={frame}>
        <div className="code-gutter" aria-hidden="true">
          {lines.map((l) => (
            <span key={l.n} className={bad.has(l.n) ? "gutter-line bad" : "gutter-line"}>
              {bad.has(l.n) ? "!" : l.n}
            </span>
          ))}
        </div>
        <div className="code-inner">
          <pre className="edit-lines" aria-hidden="true">
            {lines.map((l) => (
              <span
                key={l.n}
                className={[
                  "edit-line",
                  lineIsIn(l.n, highlight) ? "sel" : "",
                  bad.has(l.n) ? "err" : "",
                  was.has(l.text) ? "" : "changed",
                ]
                  .join(" ")
                  .trim()}
              >
                {l.text === "" ? " " : colorOf(l.text)}
                {"\n"}
              </span>
            ))}
          </pre>
          <textarea
            ref={box}
            className="code-input"
            aria-label={label}
            aria-describedby={keysId}
            spellCheck={false}
            autoCapitalize="off"
            autoCorrect="off"
            wrap="off"
            value={value}
            onChange={(e) => {
              setLeaving(false);
              onChange(e.target.value);
            }}
            readOnly={readOnly}
            onBlur={() => setLeaving(false)}
            onKeyDown={keys}
            onKeyUp={caret}
            onClick={caret}
          />
        </div>
      </div>
      {leaving ? (
        <p className="hint" role="status">
          Tab now leaves the box. Typing indents again.
        </p>
      ) : null}
    </>
  );
}
