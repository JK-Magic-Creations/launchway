import type { Schemas } from "../api/contract.gen.ts";
import { sizeWords } from "./code.ts";

type Blob = Schemas["GitBlob"];

function Lines({ path, text }: { readonly path: string; readonly text: string }) {
  const lines = text.split("\n");
  if (lines.length > 1 && lines[lines.length - 1] === "") {
    lines.pop();
  }
  const numbered = lines.map((text, i) => ({ number: i + 1, text: text.replace(/\r$/, "") }));
  const wide = lines.length >= 10000;
  return (
    <section className="code-view" aria-label={`Contents of ${path}`}>
      <ol className={wide ? "code-lines wide" : "code-lines"}>
        {numbered.map((l) => (
          // The text is a text node of the page, never markup: nothing in a file is read as HTML.
          <li key={l.number}>{l.text}</li>
        ))}
      </ol>
    </section>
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
              to <code>{blob.content}</code>.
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
      {blob.truncated ? (
        <p role="note">
          This file is {sizeWords(blob.size)}, larger than the server shows here: only its beginning is shown.
        </p>
      ) : null}
      {blob.size === 0 ? <p>This file is empty.</p> : <Lines path={blob.path} text={blob.content} />}
    </>
  );
}
