// For tests only: a fake of the browser's credentials API that answers every ceremony with fixed bytes and records what it
// was asked, so the pages and the ceremony code can be tested without a browser. The browser gate uses a real one.
import { vi } from "vitest";

type Answer = (options: CredentialCreationOptions | CredentialRequestOptions) => Promise<unknown>;

/** What the fake was asked. */
type Fake = { readonly created: CredentialCreationOptions[]; readonly got: CredentialRequestOptions[] };

function buffer(values: readonly number[]): ArrayBuffer {
  return new Uint8Array(values).buffer;
}

const rawId = buffer([0, 1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15]);
const clientDataJSON = buffer([0x7b, 0x7d]);

/** refuse makes the fake throw the browser's error of that name. */
export function refuse(name: string): Answer {
  return () => Promise.reject(new DOMException("refused", name));
}

/** fakeAuthenticator puts the fake in place of the browser's credentials API, on a secure page. */
export function fakeAuthenticator(
  options: { readonly create?: Answer; readonly get?: Answer; readonly userHandle?: null } = {},
): Fake {
  const fake: Fake = { created: [], got: [] };
  const created: Answer = () =>
    Promise.resolve({
      type: "public-key",
      rawId,
      response: { clientDataJSON, attestationObject: buffer([0xa0]) },
    });
  const got: Answer = () =>
    Promise.resolve({
      type: "public-key",
      rawId,
      response: {
        clientDataJSON,
        authenticatorData: buffer([0xa0]),
        signature: buffer([0x30, 0x44]),
        userHandle: options.userHandle === null ? null : buffer([1, 2, 3]),
      },
    });
  const create = options.create ?? created;
  const get = options.get ?? got;
  vi.stubGlobal("isSecureContext", true);
  vi.stubGlobal("PublicKeyCredential", () => undefined);
  vi.stubGlobal("navigator", {
    credentials: {
      create: (o: CredentialCreationOptions) => {
        fake.created.push(o);
        return create(o);
      },
      get: (o: CredentialRequestOptions) => {
        fake.got.push(o);
        return get(o);
      },
    },
  });
  return fake;
}
