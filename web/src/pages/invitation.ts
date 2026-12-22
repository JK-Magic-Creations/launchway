// An invitation to an Organization: the server gives its link once, and the secret is the part after #, which a browser never
// sends to a server. The page that accepts it, and the operator's guided first Organization, read it here.
import type { Wording } from "../access/Failure.tsx";

/** The form of an invitation, as the contract writes it. */
const invitationForm = /^lwi_[A-Za-z0-9_-]{86}$/;

/** invitationIn returns the invitation that the part of a link after # holds, or null when it holds none. */
export function invitationIn(fragment: string): string | null {
  const text = fragment.startsWith("#") ? fragment.slice(1) : fragment;
  return invitationForm.test(text) ? text : null;
}

/** invitationOfLink returns the invitation a whole link carries, or null. */
export function invitationOfLink(link: string): string | null {
  const at = link.indexOf("#");
  return at < 0 ? null : invitationIn(link.slice(at));
}

/** What a refusal means when the invitation is accepted with a passkey the person has. */
export const heldWording: Wording = {
  unauthenticated: {
    title: "That passkey was not accepted here",
    advice:
      "It may be unknown to this installation, or the step took longer than five minutes. Try again, or register a new passkey.",
  },
  conflict: {
    title: "You are a member already",
    advice: "This passkey belongs to a member of the Organization. Sign in with it; the invitation is still open.",
  },
  rate_limited: {
    title: "Too many refused steps from this address",
    advice: "The server is slowing them down. Wait, then try again.",
  },
};

/** What each refusal of an acceptance means, by the step it came at: the invitation is checked when the registration starts,
 * the passkey when it finishes. None says whether the invitation or its Organization exists. */
export const acceptWording: Readonly<Record<"starting" | "finishing", Wording>> = {
  starting: {
    unauthenticated: {
      title: "This invitation cannot be used",
      advice:
        "It may be mistyped, used already, withdrawn, replaced by a newer one, or more than three days old, or the Organization has its first Owner already. Ask whoever sent it for a new link.",
    },
    rate_limited: {
      title: "Tries from this address are being slowed",
      advice:
        "After five tries the server takes one every ten seconds from the same address. Waiting does not void the invitation: wait, then try again.",
    },
  },
  finishing: {
    unauthenticated: {
      title: "The registration was not accepted",
      advice: "It took longer than five minutes, or the invitation was used meanwhile. Try again.",
    },
    conflict: {
      title: "This passkey is registered already",
      advice: "Use another device or security key.",
    },
    rate_limited: {
      title: "Too many refused steps from this address",
      advice: "The server is slowing them down. Wait, then try again.",
    },
  },
};
