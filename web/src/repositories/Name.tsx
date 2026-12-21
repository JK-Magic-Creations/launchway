import type { ReactNode } from "react";

/** Name shows a name written by someone else (a file, a branch, a tag, a person) isolated from the text around it, so that a name that
 * holds direction-changing characters cannot reorder its neighbours. */
export function Name({ children }: { readonly children: ReactNode }) {
  return <bdi>{children}</bdi>;
}

/** HiddenNote says in plain words that a name or a file holds characters that cannot be seen or that change the direction of text. */
export function HiddenNote({ what }: { readonly what: "file" | "name" }) {
  return (
    <p role="note" className="muted">
      {what === "file"
        ? "This file holds hidden or direction-changing characters."
        : "A name here holds hidden or direction-changing characters."}
    </p>
  );
}
