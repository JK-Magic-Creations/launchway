import { type FormEvent, useState } from "react";
import { ApiError } from "../api/http.ts";
import { Button } from "../kit/Button.tsx";
import { ErrorState } from "../kit/ErrorState.tsx";
import { sizeWords } from "./code.ts";
import type { CodeSource } from "./source.ts";

type Upload = NonNullable<CodeSource["upload"]>;

type State =
  | { readonly state: "idle" | "sending" | "done" }
  | { readonly state: "refused"; readonly why: string }
  | { readonly state: "failed"; readonly error: ApiError };

/** UploadFile commits one file of the person's machine to the folder shown, on the branch shown. It says the largest file the server
 * takes before a file is chosen, and refuses a larger one without sending it. */
export function UploadFile({
  upload,
  branch,
  folder,
  most,
  done,
}: {
  readonly upload: Upload;
  readonly branch: string;
  readonly folder: string;
  /** The largest file the server takes, in bytes. */
  readonly most: number;
  /** Called after a file was committed, so the list is read again. */
  readonly done: () => void;
}) {
  const [file, setFile] = useState<File | null>(null);
  const [replace, setReplace] = useState(false);
  const [state, setState] = useState<State>({ state: "idle" });
  const send = async (event: FormEvent) => {
    event.preventDefault();
    if (file === null) {
      return;
    }
    if (file.size > most) {
      setState({ state: "refused", why: `${file.name} is ${sizeWords(file.size)}, more than the server takes.` });
      return;
    }
    setState({ state: "sending" });
    try {
      const path = folder === "" ? file.name : `${folder}/${file.name}`;
      await upload(branch, path, await file.arrayBuffer(), replace);
      setState({ state: "done" });
      done();
    } catch (error) {
      if (!(error instanceof ApiError)) {
        throw error;
      }
      setState({ state: "failed", error });
    }
  };
  return (
    <form onSubmit={send} aria-label="Upload a file">
      <div className="field">
        <label htmlFor="upload-file">Upload a file to this folder</label>
        <p className="hint" id="upload-file-hint">
          At most {sizeWords(most)}. A larger file does not go through this page: push it with a Git client. Large file
          storage is not built yet.
        </p>
        <input
          id="upload-file"
          type="file"
          aria-describedby="upload-file-hint"
          onChange={(e) => {
            setFile(e.target.files?.[0] ?? null);
            setState({ state: "idle" });
          }}
        />
      </div>
      <p>
        <label>
          <input type="checkbox" checked={replace} onChange={(e) => setReplace(e.target.checked)} /> Replace a file of
          the same name
        </label>
      </p>
      <p className="actions">
        <Button submit={true} busy={state.state === "sending"} disabled={file === null}>
          Commit to {branch}
        </Button>
      </p>
      {state.state === "done" ? <p role="status">The file was committed.</p> : null}
      {state.state === "refused" ? <p role="alert">{state.why}</p> : null}
      {state.state === "failed" ? <ErrorState error={state.error} /> : null}
    </form>
  );
}
