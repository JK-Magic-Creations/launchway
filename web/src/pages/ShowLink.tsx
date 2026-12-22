import { type ReactNode, useState } from "react";
import { Button } from "../kit/Button.tsx";

/** ShowLink shows an invitation's link and copies it. The link is a secret shown once: the page that draws this forgets it when it
 * leaves. children says what to do when the link is lost. */
export function ShowLink({ link, children }: { readonly link: string; readonly children: ReactNode }) {
  const [copied, setCopied] = useState<"yes" | "no" | null>(null);
  const copy = () => {
    // A browser that gives the page no clipboard, as on an address that is not secure, is a copy that failed.
    Promise.resolve()
      .then(() => navigator.clipboard.writeText(link))
      .then(
        () => setCopied("yes"),
        () => setCopied("no"),
      );
  };
  return (
    <>
      <p className="command">
        <code>{link}</code>
      </p>
      <div className="actions">
        <Button kind="primary" onClick={copy}>
          Copy the link
        </Button>
        <p className="muted" role="status">
          {copied === "yes"
            ? "Copied. Clear it from the clipboard once it is sent."
            : copied === "no"
              ? "Not copied: select the link and copy it."
              : ""}
        </p>
      </div>
      <p className="muted">{children}</p>
    </>
  );
}
