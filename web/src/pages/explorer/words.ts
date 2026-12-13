// How the explorer names what an operation needs, the same on the list and on the operation's page, and where it lives.
import { call } from "../../api/http.ts";
import { useRead } from "../../app/useRead.ts";
import { type Operation, type Reference, readReference, type Sender } from "./reference.ts";

/** The address of the explorer, and of one operation in it. */
export function explorerAddress(id?: string): string {
  return id === undefined ? "/api-explorer" : `/api-explorer/${encodeURIComponent(id)}`;
}

/** The short name of whose session sends an operation. */
export const senderPill: Readonly<Record<Sender, string>> = {
  none: "No sign-in",
  operator: "Operator",
  member: "Member",
};

/** senderWords says who may send an operation, in a sentence. */
export function senderWords(op: Operation): string {
  switch (op.sender) {
    case "none":
      return "Anyone: it needs no sign-in.";
    case "operator":
      return "The operator of the installation, signed in.";
    case "member":
      return "A person signed in to the Organization, as its member.";
    default:
      return "A credential that is neither the operator's session nor a person's.";
  }
}

/** stepUpWords says how recent a passkey check an operation needs. */
export function stepUpWords(seconds: number | null): string {
  if (seconds === null) {
    return "None beyond the session.";
  }
  const minutes = seconds / 60;
  const span = Number.isInteger(minutes) ? `${minutes} minute${minutes === 1 ? "" : "s"}` : `${seconds} seconds`;
  return `A passkey check within the last ${span}.`;
}

/** partTitle is the heading of a part of the contract: its tag, with a capital. */
export function partTitle(name: string): string {
  return name.charAt(0).toUpperCase() + name.slice(1);
}

async function readServed(signal: AbortSignal): Promise<Reference> {
  return readReference((await call("getContract", {}, signal)).data);
}

/** useReference reads the contract this server serves, each time the page opens. */
export function useReference() {
  return useRead(readServed);
}
