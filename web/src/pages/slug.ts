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
