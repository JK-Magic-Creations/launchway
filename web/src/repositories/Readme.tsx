import { useCallback } from "react";
import type { Schemas } from "../api/contract.gen.ts";
import { useRead } from "../app/useRead.ts";
import { Card } from "../kit/Card.tsx";
import { Loading } from "../kit/Loading.tsx";
import { hasHidden } from "./code.ts";
import { Failed } from "./Failed.tsx";
import type { Place } from "./links.ts";
import { Markdown } from "./Markdown.tsx";
import { HiddenNote, Name } from "./Name.tsx";
import type { CodeSource } from "./source.ts";

function Content({ blob, place }: { readonly blob: Schemas["GitBlob"]; readonly place: Place }) {
  if (blob.binary || blob.encoding === "base64" || blob.content === undefined) {
    return <p className="muted">This file is not text that can be shown here.</p>;
  }
  return (
    <>
      {hasHidden(blob.content) ? <HiddenNote what="file" /> : null}
      {blob.truncated ? <p role="note">Only the beginning of this file is shown.</p> : null}
      {/\.(md|markdown)$/i.test(blob.path) ? (
        <Markdown text={blob.content} place={place} />
      ) : (
        <section className="command" aria-label={`Text of ${blob.path}`}>
          {blob.content}
        </section>
      )}
    </>
  );
}

/** Readme shows a folder's read-me file under its list of files. */
export function Readme({
  source,
  path,
  place,
}: {
  readonly source: CodeSource;
  readonly path: string;
  readonly place: Place;
}) {
  const ref = place.ref;
  const read = useRead(useCallback((signal: AbortSignal) => source.blob(ref, path, signal), [source, ref, path]));
  return (
    <Card title={<Name>{path.slice(path.lastIndexOf("/") + 1)}</Name>}>
      {read.state === "loading" ? <Loading what="the read-me" /> : null}
      {read.state === "failed" ? <Failed error={read.error} what="The read-me" /> : null}
      {read.state === "done" ? <Content blob={read.value} place={place} /> : null}
    </Card>
  );
}
