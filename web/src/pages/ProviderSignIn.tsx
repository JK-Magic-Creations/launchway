import { useState } from "react";
import { Failure, type Wording } from "../access/Failure.tsx";
import { ProviderChoices } from "../access/ProviderChoices.tsx";
import { providersOf, signInThrough } from "../access/providerTrip.ts";
import type { Schemas } from "../api/contract.gen.ts";
import { useAction } from "../app/useAction.ts";
import { Button } from "../kit/Button.tsx";
import { nextFor } from "./afterSignIn.ts";

const wording: Wording = {
  unauthenticated: {
    title: "That provider cannot be used now",
    advice: "It may have been turned off meanwhile. Use your passkey, or ask an Owner of the Organization.",
  },
  rate_limited: {
    title: "Too many sign-ins from this address",
    advice: "The server is slowing them down. Wait, then try again.",
  },
  unavailable: { title: "The identity provider did not answer", advice: "Try again, or sign in with your passkey." },
};

type Found = { readonly slug: string; readonly providers: readonly Schemas["SignInProvider"][] };

/** ProviderSignIn finds the identity providers of the Organization the person named, when asked, and sends the browser to the one
 * they pick. check says whether the slug can be sent, and shows what is wrong with it when it cannot. */
export function ProviderSignIn({
  slug,
  next,
  check,
}: {
  readonly slug: string;
  readonly next: string | null;
  readonly check: () => boolean;
}) {
  const [found, setFound] = useState<Found | null>(null);
  const action = useAction();
  const find = () => {
    if (check()) {
      void action.run(async (signal) => setFound({ slug, providers: await providersOf(slug, signal) }));
    }
  };
  const pick = (connection: string) =>
    void action.run((signal) => signInThrough(slug, connection, nextFor(next, slug), signal));
  const shown = found !== null && found.slug === slug ? found.providers : null;
  return (
    <section className="section" aria-label="Sign in through an identity provider">
      {shown === null ? (
        <div className="actions">
          <Button onClick={find} busy={action.busy}>
            Use an identity provider
          </Button>
        </div>
      ) : null}
      {shown !== null && shown.length === 0 ? (
        <p className="muted" role="status">
          No provider signs members in to that Organization. Check its slug, or use your passkey.
        </p>
      ) : null}
      {shown !== null && shown.length > 0 ? (
        <ProviderChoices providers={shown} busy={action.busy} onPick={pick} />
      ) : null}
      {action.error === null ? null : <Failure error={action.error} wording={wording} />}
    </section>
  );
}
