import { Fragment, useEffect, useState } from "react";
import { Failure } from "../../access/Failure.tsx";
import { ApiError } from "../../api/http.ts";
import { FocusHere } from "../../kit/FocusHere.tsx";
import type { Operation } from "./reference.ts";
import type { Outcome } from "./tryIt.ts";
import "./explorer.css";

/** The most characters of an answer the page draws; a longer answer is offered whole as a download. */
const shownLimit = 65_536;

function pretty(text: string): string {
  try {
    return JSON.stringify(JSON.parse(text), null, 2);
  } catch {
    return text;
  }
}

/** useDownload makes the whole text a file the browser can save, for as long as the answer is shown. */
function useDownload(text: string, wanted: boolean): string | null {
  const [url, setUrl] = useState<string | null>(null);
  useEffect(() => {
    if (!wanted) {
      return;
    }
    const made = URL.createObjectURL(new Blob([text], { type: "application/json" }));
    setUrl(made);
    return () => URL.revokeObjectURL(made);
  }, [text, wanted]);
  return url;
}

function Body({ op, text }: { readonly op: Operation; readonly text: string }) {
  const whole = pretty(text);
  const long = whole.length > shownLimit;
  const url = useDownload(whole, long);
  if (whole === "") {
    return <p className="muted">The answer has no body.</p>;
  }
  return (
    <>
      {long ? (
        <p>
          Showing the first {shownLimit} of {whole.length} characters.{" "}
          {url === null ? null : (
            <a href={url} download={`${op.id}-answer.json`}>
              Download the whole answer
            </a>
          )}
        </p>
      ) : null}
      <pre className="command answer-body">
        <code>{long ? whole.slice(0, shownLimit) : whole}</code>
      </pre>
    </>
  );
}

function needs(op: Operation, error: unknown) {
  if (!(error instanceof ApiError) || error.kind !== "forbidden" || op.permission === null) {
    return undefined;
  }
  return <p>It needs the permission {op.permission.name}.</p>;
}

/** Answer shows what the server answered a try: the status with the contract's words for it, the request id, the headers the
 * page may read and the body, and why it did not succeed, in the words every page uses. It takes the focus when it appears. */
export function Answer({ op, outcome }: { readonly op: Operation; readonly outcome: Outcome }) {
  const ex = outcome.exchange;
  const said = ex === null ? undefined : op.answers.find((a) => a.status === String(ex.status))?.description;
  const requestId = ex?.problem?.requestId ?? ex?.requestId ?? null;
  return (
    <FocusHere label="The answer">
      <div className="panel">
        <h3>The answer</h3>
        {ex === null ? null : (
          <>
            <dl className="details">
              <dt>Status</dt>
              <dd>
                {ex.status}
                {said === undefined || said === null ? "" : `: ${said}`}
              </dd>
              <dt>Request id</dt>
              <dd>{requestId === null ? "None given." : <code>{requestId}</code>}</dd>
            </dl>
            <details className="disclosure">
              <summary>Headers ({ex.headers.length})</summary>
              <dl className="details">
                {ex.headers.map(([name, value]) => (
                  <Fragment key={name}>
                    <dt>
                      <code>{name}</code>
                    </dt>
                    <dd>{value}</dd>
                  </Fragment>
                ))}
              </dl>
            </details>
            <Body op={op} text={ex.text} />
          </>
        )}
        {outcome.error === null ? null : <Failure error={outcome.error} action={needs(op, outcome.error)} />}
      </div>
    </FocusHere>
  );
}
