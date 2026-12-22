import { useState } from "react";
import { Button } from "../kit/Button.tsx";

/** FileActions copies the file as it stands, or downloads it under its own name. */
export function FileActions({ path, text }: { readonly path: string; readonly text: string }) {
  const [said, setSaid] = useState<string | null>(null);
  const copy = () => {
    // A browser that gives the page no clipboard, as on an address that is not secure, is a copy that failed.
    Promise.resolve()
      .then(() => navigator.clipboard.writeText(text))
      .then(
        () => setSaid("Copied."),
        () => setSaid("The browser did not let the page copy. Use Download, or select the text in the file."),
      );
  };
  const download = () => {
    const url = URL.createObjectURL(new Blob([text], { type: "text/yaml" }));
    const a = document.createElement("a");
    a.href = url;
    a.download = path.slice(path.lastIndexOf("/") + 1);
    a.click();
    URL.revokeObjectURL(url);
  };
  return (
    <span className="editor-take">
      <Button onClick={copy}>Copy the file</Button>
      <Button onClick={download}>Download</Button>
      <span role="status" className="muted">
        {said}
      </span>
    </span>
  );
}
