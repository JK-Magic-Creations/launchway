import { useCallback } from "react";
import { useAction } from "../app/useAction.ts";
import { useRead } from "../app/useRead.ts";
import { ErrorState } from "../kit/ErrorState.tsx";
import { Loading } from "../kit/Loading.tsx";
import { Failure } from "./Failure.tsx";
import { memberCall } from "./operatorCall.ts";
import { ProviderChoices } from "./ProviderChoices.tsx";
import { stepUpThrough } from "./providerTrip.ts";

/** ProviderStepUp lets a person with no passkey prove who they are at a provider they linked. The browser leaves for it and comes back
 * to this page, where they make the change again. */
export function ProviderStepUp() {
  const read = useRead(
    useCallback(async (signal: AbortSignal) => {
      const { data } = await memberCall("listMemberIdentities", {}, signal);
      return data.identities.filter((i) => i.state === "on");
    }, []),
  );
  const action = useAction();
  const { pathname, search, hash } = window.location;
  return (
    <>
      <p>
        You have no passkey, so your identity provider confirms it is you. You sign in there again and come back to this
        page: then make the change once more. What you typed here is not kept.
      </p>
      {read.state === "loading" ? <Loading what="your linked accounts" /> : null}
      {read.state === "failed" ? <ErrorState error={read.error} /> : null}
      {read.state === "done" ? (
        <ProviderChoices
          providers={read.value}
          busy={action.busy}
          onPick={(c) => void action.run((signal) => stepUpThrough(c, `${pathname}${search}${hash}`, signal))}
        />
      ) : null}
      {action.error === null ? null : <Failure error={action.error} />}
    </>
  );
}
