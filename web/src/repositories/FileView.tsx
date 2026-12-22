import type { ReactNode } from "react";
import type { Schemas } from "../api/contract.gen.ts";
import { CodeLines } from "./CodeLines.tsx";
import { hasHidden, sizeWords } from "./code.ts";
import { HiddenNote, Name } from "./Name.tsx";

type Blob = Schemas["GitBlob"];

/** Text is a file's text: a note when only its beginning is shown or it holds characters that cannot be seen, then the text as
 * show draws it. */
function Text({ blob, content, show }: { readonly blob: Blob; readonly content: string; readonly show: Show }) {
  return (
    <>
      {blob.truncated ? (
        <p role="note">
          This file is {sizeWords(blob.size)}, larger than the server shows here: only its beginning is shown.
        </p>
      ) : null}
      {hasHidden(content) ? <HiddenNote what="file" /> : null}
      {blob.size === 0 ? <p>This file is empty.</p> : show(content)}
    </>
  );
}

/** How the text of a file is drawn. */
type Show = (content: string) => ReactNode;

/** FileView shows a file the server read: its text with line numbers; and, in plain words and never drawn, a file that is binary, one
 * that is larger than the server shows, a link and a submodule. */
export function FileView({ blob, show }: { readonly blob: Blob; readonly show?: Show }) {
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
      <Text
        blob={blob}
        content={blob.content}
        show={show ?? ((content) => <CodeLines path={blob.path} text={content} />)}
      />
    </>
  );
}
