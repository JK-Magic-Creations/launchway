import type { Step } from "../webauthn/ceremony.ts";

const words: Readonly<Record<Step, string>> = {
  starting: "Asking the server to start…",
  waiting: "Waiting for your passkey: follow your browser's prompt.",
  finishing: "Checking the passkey with the server…",
};

/** CeremonyProgress says, in a polite live region that is always present, which step a passkey ceremony is at, or what it
 * ended with, so a screen reader follows it without moving the focus. */
export function CeremonyProgress({ step, done }: { readonly step: Step | null; readonly done: string | null }) {
  return (
    <p className="progress" role="status" aria-live="polite">
      {step === null ? (done ?? "") : words[step]}
    </p>
  );
}
