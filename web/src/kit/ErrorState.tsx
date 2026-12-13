import type { ReactNode } from "react";
import type { ApiError, ErrorKind } from "../api/http.ts";

const words: Readonly<Record<ErrorKind, { readonly title: string; readonly advice: string }>> = {
  invalid: { title: "The request was not valid", advice: "The server could not read what was sent." },
  unauthenticated: { title: "You are not signed in", advice: "This needs an account that is signed in." },
  forbidden: { title: "You may not do this", advice: "Your account does not hold the permission this needs." },
  not_found: { title: "Not found", advice: "It does not exist, or you may not see it." },
  conflict: { title: "It changed since you read it", advice: "Read it again, then decide." },
  unprocessable: { title: "The server refused the request", advice: "A rule of the object does not allow it." },
  rate_limited: { title: "Too many requests", advice: "Wait a moment, then try again." },
  unavailable: { title: "The server cannot take requests now", advice: "Try again later." },
  timeout: {
    title: "The server took too long to answer",
    advice: "The change may still complete. Read before you try again.",
  },
  failed: {
    title: "Something went wrong on the server",
    advice: "Try again. If it goes on, give the request id below to the operator.",
  },
  no_answer: { title: "The server did not answer", advice: "Check the connection to the server, then try again." },
};

/** errorTitle says in a few words how a call failed. */
export function errorTitle(error: ApiError): string {
  return words[error.kind].title;
}

/** ErrorState shows a call that failed: what happened in plain words, the server's own detail, the fields it refused, when to
 * try again, and the request id, which finds the request in the server's log. action is what the person can do next. */
export function ErrorState({
  error,
  action,
  wording,
}: {
  readonly error: ApiError;
  readonly action?: ReactNode;
  /** What this failure means where it happened, in place of the words for its kind: a page knows more than the status. */
  readonly wording?: { readonly title: string; readonly advice: string };
}) {
  const { title, advice } = wording ?? words[error.kind];
  return (
    <div className="state error" role="alert">
      <h2>{title}</h2>
      <p>{advice}</p>
      {error.detail === null ? null : <p className="detail">{error.detail}</p>}
      {error.violations.length === 0 ? null : (
        <ul className="violations">
          {error.violations.map((v) => (
            <li key={`${v.pointer}:${v.message}`}>
              <code>{v.pointer}</code>: {v.message}
            </li>
          ))}
        </ul>
      )}
      {error.retryAfter === null ? null : (
        <p>{error.retryAfter === 1 ? "Try again in a second." : `Try again in ${error.retryAfter} seconds.`}</p>
      )}
      {error.requestId === null ? null : (
        <p className="request-id">
          Request id: <code>{error.requestId}</code>
        </p>
      )}
      {action}
    </div>
  );
}
