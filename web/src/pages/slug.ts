// The slug of an Organization: the short name in its addresses, chosen when it is created and never changed.

/** The pattern of a slug, as the contract writes it, and its longest length. */
const slugPattern = /^[a-z][a-z0-9]*(-[a-z0-9]+)*$/;
const slugLongest = 40;

/** slugError says what is wrong with a slug, or null when it can be sent. */
export function slugError(slug: string): string | null {
  if (slug === "") {
    return "Enter the slug.";
  }
  if (slug.length > slugLongest || !slugPattern.test(slug)) {
    return "A slug is lower-case letters and digits, in words joined by single dashes, starting with a letter: at most 40 characters.";
  }
  return null;
}

const lastKey = "launchway.last-organization";

/** lastSlug is the slug last signed in with on this device, or an empty text: a convenience for the sign-in page, which is the
 * one place a slug is typed. It is no secret, and the server never reads it. */
export function lastSlug(): string {
  const v = window.localStorage.getItem(lastKey) ?? "";
  return slugError(v) === null ? v : "";
}

/** keepSlug remembers the slug signed in with, so the sign-in page offers it next time. */
export function keepSlug(slug: string): void {
  window.localStorage.setItem(lastKey, slug);
}
