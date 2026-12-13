// The operator's session as this page knows it. The session itself is an HttpOnly cookie the page can neither read nor write;
// what is kept here is only the server's last answer to "who am I", so the frame can show the right navigation and the
// operator's pages can send a signed-out browser to the sign-in page. Nothing here is stored anywhere but in memory.
import { useSyncExternalStore } from "react";
import type { Schemas } from "../api/contract.gen.ts";
import { ApiError, call } from "../api/http.ts";

type Me = Schemas["Me"];

/** Why the browser is signed out: it never was in this page, its session ended under it, or the operator signed out. */
type Why = "not_yet" | "ended" | "signed_out";

/** The session as the server last answered. */
export type Session =
  | { readonly state: "unknown" }
  | { readonly state: "signed-in"; readonly me: Me }
  | { readonly state: "signed-out"; readonly why: Why }
  | { readonly state: "failed"; readonly error: ApiError };

let current: Session = { state: "unknown" };
const listeners = new Set<() => void>();

function set(next: Session): void {
  current = next;
  for (const l of listeners) {
    l();
  }
}

function subscribe(onChange: () => void): () => void {
  listeners.add(onChange);
  return () => listeners.delete(onChange);
}

/** useSession follows the session. */
export function useSession(): Session {
  return useSyncExternalStore(subscribe, () => current);
}

/** readSession asks the server who the caller is. A refusal means signed out; any other failure is kept to be shown, since
 * it says nothing about the session. */
export async function readSession(signal?: AbortSignal): Promise<Session> {
  try {
    const { data } = await call("getOperatorMe", {}, signal);
    set({ state: "signed-in", me: data });
  } catch (err) {
    if (!(err instanceof ApiError) || signal?.aborted === true) {
      throw err;
    }
    set(
      err.kind === "unauthenticated"
        ? { state: "signed-out", why: current.state === "signed-in" ? "ended" : "not_yet" }
        : { state: "failed", error: err },
    );
  }
  return current;
}

/** forgetSession forgets what was known, before the application, starting, asks the server. */
export function forgetSession(): void {
  set({ state: "unknown" });
}

/** sessionEnded records that the server refused the session: it expired, or was ended elsewhere. */
export function sessionEnded(): void {
  set({ state: "signed-out", why: "ended" });
}

/** signedOut records that the operator signed out in this page. */
export function signedOut(): void {
  set({ state: "signed-out", why: "signed_out" });
}
