import { useState } from "react";
import { Button } from "../kit/Button.tsx";
import { Card } from "../kit/Card.tsx";

/** CopyText is a button that copies a text to the clipboard and says whether it did. */
export function CopyText({ label, text }: { readonly label: string; readonly text: string }) {
  const [copied, setCopied] = useState<"yes" | "no" | null>(null);
  const copy = () => {
    // A browser that gives the page no clipboard, as on an address that is not secure, is a copy that failed.
    Promise.resolve()
      .then(() => navigator.clipboard.writeText(text))
      .then(
        () => setCopied("yes"),
        () => setCopied("no"),
      );
  };
  return (
    <>
      <Button kind="quiet" label={label} onClick={copy}>
        Copy
      </Button>
      <span role="status" className="muted">
        {copied === "yes" ? "Copied." : copied === "no" ? "Not copied: select the text and copy it." : ""}
      </span>
    </>
  );
}

function Address({ label, text }: { readonly label: string; readonly text: string }) {
  return (
    <div className="clone-line">
      <p className="clone-label">{label}</p>
      <code className="clone-address">{text}</code>
      <CopyText label={`Copy the ${label} address`} text={text} />
    </div>
  );
}

/** CloneCard gives the two addresses to clone from, each with a button that copies it. */
export function CloneCard({ https, ssh }: { readonly https: string; readonly ssh: string }) {
  return (
    <Card title="Clone this repository">
      <Address label="HTTPS" text={https} />
      <Address label="SSH" text={ssh} />
    </Card>
  );
}
