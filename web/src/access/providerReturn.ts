// The return from an identity provider. The provider sends the browser to /sign-in/return/ORGANIZATION/CONNECTION with a code and
// a state in the address. They are taken out of the address before anything is drawn or asked (captureReturn, the first thing
// main.tsx does), sent once to this origin, and kept nowhere: not in the history, the markup, a log or the browser's storage.
import type { Schemas } from "../api/contract.gen.ts";
import { call } from "../api/http.ts";

const under = "/sign-in/return/";
const id = "[0-9a-f]{8}(?:-[0-9a-f]{4}){3}-[0-9a-f]{12}";
const place = new RegExp(`^${under}(${id})/(${id})/?$`);

/** The parameters a provider may send, and the longest value of each the contract takes. Others are ignored. */
const longest = { state: 64, code: 4096, iss: 256, error: 256 } as const;

type Body = Schemas["ProviderReturn"];

let held: Body | null = null;
let saidNo = false;
let sent: Promise<Schemas["ProviderDone"]> | null = null;

/** bodyOf reads what the provider sent. A parameter given twice refuses the whole of it: which one is meant is not for this page to
 * choose. The Organization and the connection come from the path only. */
function bodyOf(path: string, search: string): Body | null {
  const at = place.exec(path);
  const organization = at?.[1];
  const connection = at?.[2];
  if (organization === undefined || connection === undefined) {
    return null;
  }
  const given = new URLSearchParams(search);
  const one = (name: keyof typeof longest): string | undefined => given.get(name) ?? undefined;
  const names = Object.keys(longest) as readonly (keyof typeof longest)[];
  if (names.some((n) => given.getAll(n).length > 1)) {
    return null;
  }
  const [state, code, issuer, error] = [one("state"), one("code"), one("iss"), one("error")];
  if (
    state === undefined ||
    state.length > longest.state ||
    (code ?? "").length > longest.code ||
    (issuer ?? "").length > longest.iss
  ) {
    return null;
  }
  return {
    organization,
    connection,
    state,
    ...(code === undefined ? {} : { code }),
    ...(issuer === undefined ? {} : { issuer }),
    // Only that there is one matters: what it says is the provider's text, and is neither sent on nor shown.
    ...(error === undefined ? {} : { error: "refused" }),
  };
}

/** captureReturn takes what a provider sent out of the address, when this is the page it returns to. */
export function captureReturn(): void {
  const { pathname, search, hash } = window.location;
  held = null;
  saidNo = false;
  sent = null;
  if (!pathname.startsWith(under)) {
    return;
  }
  if (search !== "" || hash !== "") {
    window.history.replaceState(null, "", pathname);
  }
  held = bodyOf(pathname, search);
  saidNo = held?.error !== undefined;
}

/** providerSaidNo says whether the provider sent an error in place of a code. What it wrote is known to nobody. */
export function providerSaidNo(): boolean {
  return saidNo;
}

/** finishReturn sends what was taken, once however often it is asked, and forgets it. It is null when there was nothing to send: the
 * page was opened by hand, or loaded again. */
export function finishReturn(): Promise<Schemas["ProviderDone"]> | null {
  const body = held;
  if (body !== null) {
    held = null;
    sent = call("finishProviderTrip", { body }).then((a) => a.data);
  }
  return sent;
}
