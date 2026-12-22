// The way to an identity provider: the server names the address, with what this trip asks of the provider, and the browser goes there.
import type { Schemas } from "../api/contract.gen.ts";
import { call } from "../api/http.ts";
import { csrf, memberCall } from "./operatorCall.ts";

/** TripRefused is an address the browser is not sent to: not one of another site over TLS. */
export class TripRefused extends Error {
  constructor() {
    super("the address of the identity provider is not an https address");
    this.name = "TripRefused";
  }
}

/** The paths the server takes to come back to. */
const returnForm = /^\/[A-Za-z0-9._~%/?=&,:+#-]*$/;

/** backTo is the page to come back to as the server takes it, or nothing when it would refuse it. */
function backTo(path: string): { readonly return_to?: string } {
  return returnForm.test(path) && path.length <= 512 ? { return_to: path } : {};
}

function leaveFor({ address }: Schemas["ProviderTrip"]): void {
  if (!address.startsWith("https://")) {
    throw new TripRefused();
  }
  window.location.assign(address);
}

/** providersOf reads the providers members of the Organization sign in through. */
export async function providersOf(
  organization: string,
  signal?: AbortSignal,
): Promise<readonly Schemas["SignInProvider"][]> {
  return (await call("listSignInProviders", { query: { organization } }, signal)).data.providers;
}

/** signInThrough sends the browser to a provider to sign in to the Organization, and then on to the page given. */
export async function signInThrough(
  organization: string,
  connection: string,
  back: string,
  signal?: AbortSignal,
): Promise<void> {
  leaveFor((await call("startProviderSignIn", { body: { organization, connection, ...backTo(back) } }, signal)).data);
}

/** joinThrough sends the browser to a provider of the Organization that invites the person, to accept the invitation with their account
 * there. The invitation goes to this origin only, in the body. */
export async function joinThrough(
  invitation: string,
  connection: string,
  back: string,
  signal?: AbortSignal,
): Promise<void> {
  leaveFor(
    (await call("startInvitationWithProvider", { body: { invitation, connection, ...backTo(back) } }, signal)).data,
  );
}

/** stepUpThrough sends the browser to a provider to prove again who the signed-in person is. */
export async function stepUpThrough(connection: string, back: string, signal?: AbortSignal): Promise<void> {
  leaveFor(
    (await memberCall("startProviderStepUp", { headers: csrf, body: { connection, ...backTo(back) } }, signal)).data,
  );
}

/** linkThrough sends the browser to a provider so the signed-in person can link their account there. */
export async function linkThrough(connection: string, back: string, signal?: AbortSignal): Promise<void> {
  leaveFor(
    (await memberCall("startIdentityLink", { headers: csrf, body: { connection, ...backTo(back) } }, signal)).data,
  );
}
