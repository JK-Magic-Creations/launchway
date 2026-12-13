import type { ReactNode } from "react";
import type { ErrorCode } from "../api/contract.gen.ts";
import { ApiError } from "../api/http.ts";
import { ErrorState } from "../kit/ErrorState.tsx";
import { PasskeyError, passkeyWords } from "../webauthn/passkeys.ts";
import { StepUpDeclined } from "./stepUp.ts";

type Words = { readonly title: string; readonly advice: string };

/** Wording is what a page says for the problem codes it knows better than the kind of their status. */
export type Wording = Partial<Readonly<Record<ErrorCode, Words>>>;

function wordsFor(wording: Wording | undefined, code: string | null): Words | undefined {
  if (wording === undefined || code === null || !Object.hasOwn(wording, code)) {
    return undefined;
  }
  return Object.entries(wording).find(([c]) => c === code)?.[1];
}

/** Failure shows why an action did not complete: the server's problem with its request id, a passkey ceremony that stopped in
 * the browser, or a step-up the operator declined. Anything else is not a failure the page can explain, and is thrown on to
 * the failure page. */
export function Failure({
  error,
  wording,
  action,
}: {
  readonly error: unknown;
  readonly wording?: Wording;
  readonly action?: ReactNode;
}) {
  if (error instanceof ApiError) {
    const w = wordsFor(wording, error.code);
    return w === undefined ? (
      <ErrorState error={error} action={action} />
    ) : (
      <ErrorState error={error} action={action} wording={w} />
    );
  }
  if (error instanceof PasskeyError || error instanceof StepUpDeclined) {
    const w =
      error instanceof PasskeyError
        ? passkeyWords(error.reason)
        : { title: "Nothing was changed", advice: "The passkey check was closed before it finished." };
    return (
      <div className="state error" role="alert">
        <h2>{w.title}</h2>
        <p>{w.advice}</p>
        {action}
      </div>
    );
  }
  throw error;
}
