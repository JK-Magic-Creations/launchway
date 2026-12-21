import { useState } from "react";
import { Button } from "../kit/Button.tsx";
import { Card } from "../kit/Card.tsx";

function Address({ label, text }: { readonly label: string; readonly text: string }) {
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
    <div className="clone-line">
      <p className="clone-label">{label}</p>
      <code className="clone-address">{text}</code>
      <Button kind="quiet" label={`Copy the ${label} address`} onClick={copy}>
        Copy
      </Button>
      <span role="status" className="muted">
        {copied === "yes" ? "Copied." : copied === "no" ? "Not copied: select the address and copy it." : ""}
      </span>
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
