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

// Every page of this installation open in this browser shares one session cookie, so a sign-in or sign-out in one is said to
// the others, which then ask the server. Only that something changed is said, never anything of the session.
// One channel sends and hears, so this page never hears itself.
const channelName = "launchway.session";
let channel: BroadcastChannel | null = null;

function shared(): BroadcastChannel | null {
  if (channel === null && typeof BroadcastChannel === "function") {
    channel = new BroadcastChannel(channelName);
  }
  return channel;
}

function tell(): void {
  shared()?.postMessage("changed");
}

/** signedOutBecause keeps why the page is signed out: ended under it when it was signed in, else what was known. */
function signedOutBecause(): Session {
  if (current.state === "signed-out") {
    return current;
  }
  return { state: "signed-out", why: current.state === "signed-in" ? "ended" : "not_yet" };
}

function signedIn(s: Session): boolean {
  return s.state === "signed-in";
}

function set(next: Session): void {
  const before = current;
  current = next;
  const known = before.state === "signed-in" || before.state === "signed-out";
  if (known && signedIn(before) !== signedIn(next)) {
    tell();
  }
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
    set(err.kind === "unauthenticated" ? signedOutBecause() : { state: "failed", error: err });
  }
  return current;
}

/** recheckSession asks the server again, when something outside this page may have changed the session: another page of this
 * installation signed in or out, or this page comes back into view. Only the answer about the session counts; a failure to
 * ask changes nothing, so a page in view is not replaced by an error it did not cause. */
export async function recheckSession(): Promise<void> {
  try {
    const { data } = await call("getOperatorMe", {});
    set({ state: "signed-in", me: data });
  } catch (err) {
    if (err instanceof ApiError && err.kind === "unauthenticated") {
      set(signedOutBecause());
    }
  }
}

/** watchSession rechecks the session when another page of this installation says it changed, when this page comes back into
 * view, and when the browser shows it again from its history. It returns what stops the watch. */
export function watchSession(): () => void {
  const recheck = () => void recheckSession();
  const onVisible = () => {
    if (document.visibilityState === "visible") {
      recheck();
    }
  };
  const onShow = (e: PageTransitionEvent) => {
    if (e.persisted) {
      recheck();
    }
  };
  const heard = shared();
  heard?.addEventListener("message", recheck);
  document.addEventListener("visibilitychange", onVisible);
  window.addEventListener("pageshow", onShow);
  return () => {
    heard?.removeEventListener("message", recheck);
    document.removeEventListener("visibilitychange", onVisible);
    window.removeEventListener("pageshow", onShow);
  };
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
