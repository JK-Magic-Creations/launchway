import { Children, type ReactNode } from "react";
import type { Schemas } from "../api/contract.gen.ts";

/** Name shows a name written by someone else (a file, a branch, a tag, a person) isolated from the text around it, so that a name that
 * holds direction-changing characters cannot reorder its neighbours. */
export function Name({ children }: { readonly children: ReactNode }) {
  return <bdi>{children}</bdi>;
}

const hiddenWords = {
  file: "This file holds hidden or direction-changing characters.",
  log: "This log holds hidden or direction-changing characters.",
  name: "A name here holds hidden or direction-changing characters.",
} as const;

/** HiddenNote says in plain words that a name, a file or a log holds characters that cannot be seen or that change the direction of text. */
export function HiddenNote({ what }: { readonly what: keyof typeof hiddenWords }) {
  return (
    <p role="note" className="muted">
      {hiddenWords[what]}
    </p>
  );
}

/** Listed writes the pieces it is given one after another as a plain sentence does, with a comma between them, leaving out those that are nothing. A piece that
 * comes from outside (a ref, a commit, a name from a file) goes in a Name, so that no piece can reorder the ones next to it. */
export function Listed({ children }: { readonly children: ReactNode }) {
  return <>{Children.toArray(children).flatMap((piece, i) => (i === 0 ? [piece] : [", ", piece]))}</>;
}

/** LineCounts is how many lines a file gained and lost, each in the color the difference draws such a line in, and with its
 * sign, so that the color is not all that tells them apart. */
export function LineCounts({ file }: { readonly file: Schemas["GitFileChange"] }) {
  return file.binary ? (
    "Binary file"
  ) : (
    <>
      <span className="lines-added">+{file.additions}</span> <span className="lines-removed">−{file.deletions}</span>
    </>
  );
}
