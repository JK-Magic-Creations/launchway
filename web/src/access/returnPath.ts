// The page to come back to after signing in travels in the sign-in page's address, so it is checked like anything a stranger
// could have written there: only a path of this origin is followed, never another site, and never a sign-in page itself, so
// signing in cannot send the browser elsewhere or round in a loop. The pages that sign in, join or recover are not followed
// either.

const longest = 2048;
const notAfterSignIn = new Set(["/sign-in", "/setup", "/organization/sign-in", "/join", "/recover", "/register"]);

/** returnPath returns the path of this origin that raw names, or null when it names anything else. */
export function returnPath(raw: string | null): string | null {
  if (raw === null || raw.length === 0 || raw.length > longest) {
    return null;
  }
  // A path, not an address: one leading slash, no second slash or backslash after it that a browser would read as a host, and
  // no control character or space that a browser would strip before reading it.
  if (!raw.startsWith("/") || /^\/[/\\]/.test(raw) || /[\\\s\p{Cc}]/u.test(raw)) {
    return null;
  }
  let url: URL;
  try {
    url = new URL(raw, window.location.origin);
  } catch {
    return null;
  }
  // Dot segments are resolved by now: a path that begins with two slashes would be read as a host by whatever opens it next.
  if (url.origin !== window.location.origin || url.pathname.startsWith("//")) {
    return null;
  }
  const page = url.pathname.length > 1 && url.pathname.endsWith("/") ? url.pathname.slice(0, -1) : url.pathname;
  if (notAfterSignIn.has(page) || page.startsWith("/sign-in/")) {
    return null;
  }
  return `${url.pathname}${url.search}${url.hash}`;
}

/** signInAddress is the address of the sign-in page, the operator's unless another is named, that comes back to the given path
 * afterwards. */
export function signInAddress(from: string, page = "/sign-in"): string {
  const back = returnPath(from);
  return back === null ? page : `${page}?${new URLSearchParams({ next: back }).toString()}`;
}
