import { useMemo, useState } from "react";
import type { Schemas } from "../api/contract.gen.ts";
import { Button } from "../kit/Button.tsx";
import { hasHidden, sizeWords } from "./code.ts";
import { HiddenNote, Name } from "./Name.tsx";

type Blob = Schemas["GitBlob"];

/** How many lines are drawn at first, and how many more each press adds: a file of a million short lines is never drawn whole at once. */
const page = 5000;

function Lines({ path, text }: { readonly path: string; readonly text: string }) {
  const [shown, setShown] = useState(page);
  const lines = useMemo(() => {
    const all = text.split("\n");
    if (all.length > 1 && all[all.length - 1] === "") {
      all.pop();
    }
    return all;
  }, [text]);
  const drawn = Math.min(shown, lines.length);
  const numbered = lines.slice(0, drawn).map((line, i) => ({ number: i + 1, text: line.replace(/\r$/, "") }));
  // The gutter fits the largest number drawn: a width for five digits, and a wider one for six.
  const width = drawn >= 100000 ? "code-lines wide huge" : drawn >= 10000 ? "code-lines wide" : "code-lines";
  return (
    <section className="code-view" aria-label={`Contents of ${path}`}>
      <ol className={width}>
        {numbered.map((l) => (
          // The text is a text node of the page, never markup: nothing in a file is read as HTML.
          <li key={l.number}>{l.text}</li>
        ))}
      </ol>
      {drawn < lines.length ? (
        <div className="actions">
          <p className="muted">
            The first {drawn.toLocaleString("en-US")} of {lines.length.toLocaleString("en-US")} lines are shown.
          </p>
          <Button onClick={() => setShown(drawn + page)}>Show more lines</Button>
        </div>
      ) : null}
    </section>
  );
}

/** Text is a file's text: a note when only its beginning is shown or it holds characters that cannot be seen, then the lines. */
function Text({ blob, content }: { readonly blob: Blob; readonly content: string }) {
  return (
    <>
      {blob.truncated ? (
        <p role="note">
          This file is {sizeWords(blob.size)}, larger than the server shows here: only its beginning is shown.
        </p>
      ) : null}
      {hasHidden(content) ? <HiddenNote what="file" /> : null}
      {blob.size === 0 ? <p>This file is empty.</p> : <Lines path={blob.path} text={content} />}
    </>
  );
}

/** FileView shows a file the server read: its text with line numbers; and, in plain words and never drawn, a file that is binary, one
 * that is larger than the server shows, a link and a submodule. */
export function FileView({ blob }: { readonly blob: Blob }) {
  const facts = (
    <p className="muted">
      {sizeWords(blob.size)} · mode <code>{blob.mode}</code>
    </p>
  );
  if (blob.kind === "symlink") {
    return (
      <>
        {facts}
        <p>
          This is a symbolic link
          {blob.content === undefined ? (
            "."
          ) : (
            <>
              {" "}
              to{" "}
              <code>
                <Name>{blob.content}</Name>
              </code>
              .
            </>
          )}
        </p>
      </>
    );
  }
  if (blob.kind === "submodule") {
    return (
      <>
        {facts}
        <p>
          This is a submodule
          {blob.content === undefined ? (
            "."
          ) : (
            <>
              , at commit <code>{blob.content}</code>.
            </>
          )}{" "}
          Its files are in another repository.
        </p>
      </>
    );
  }
  if (blob.binary || blob.encoding === "base64") {
    return (
      <>
        {facts}
        <p>
          This is a binary file of {sizeWords(blob.size)}. It is not shown
          {blob.truncated ? ", and it is larger than the server shows" : ""}.
        </p>
      </>
    );
  }
  if (blob.content === undefined) {
    return (
      <>
        {facts}
        <p>
          {blob.truncated
            ? `This file is ${sizeWords(blob.size)}, larger than the server shows here. It is not shown.`
            : "This file is empty."}
        </p>
      </>
    );
  }
  return (
    <>
      {facts}
      <Text blob={blob} content={blob.content} />
    </>
  );
}
