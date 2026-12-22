// A session as this page knows it, for one kind of account: the operator, or a person signed in to an Organization. The session
// itself is an HttpOnly cookie the page can neither read nor write, one for each kind, and neither stands for the other; what is
// kept here is only the server's last answer to "who am I", so the frame can show the right navigation and a signed-in page can
// send a signed-out browser to its sign-in page. Nothing here is stored anywhere but in memory.
import { useSyncExternalStore } from "react";
import { ApiError } from "../api/http.ts";

/** Why the browser is signed out: it never was in this page, its session ended under it, or it was signed out here. */
type Why = "not_yet" | "ended" | "signed_out";

/** The session as the server last answered. */
export type Session<Me> =
  | { readonly state: "unknown" }
  | { readonly state: "signed-in"; readonly me: Me }
  | { readonly state: "signed-out"; readonly why: Why }
  | { readonly state: "failed"; readonly error: ApiError };

/** What a page does with one kind of session. */
export type SessionStore<Me> = {
  /** useSession follows the session. */
  readonly useSession: () => Session<Me>;
  /** now is the session as last known. */
  readonly now: () => Session<Me>;
  /** read asks the server who the caller is. A refusal means signed out; any other failure is kept to be shown, since it says
   * nothing about the session. */
  readonly read: (signal?: AbortSignal) => Promise<Session<Me>>;
  /** recheck asks again when something outside this page may have changed the session. Only the answer about the session
   * counts; a failure to ask changes nothing, so a page in view is not replaced by an error it did not cause. */
  readonly recheck: () => Promise<void>;
  /** watch rechecks when another page of this installation says the session changed, when this page comes back into view, and
   * when the browser shows it again from its history. It returns what stops the watch. */
  readonly watch: () => () => void;
  /** forget forgets what was known, before the application, starting, asks the server. */
  readonly forget: () => void;
  /** ended records that the server refused the session: it expired, or was ended elsewhere. */
  readonly ended: () => void;
  /** signedOut records that the session was signed out in this page. */
  readonly signedOut: () => void;
};

/** sessionStore keeps one kind of session. Every page of this installation open in this browser shares the cookie, so a sign-in,
 * a sign-out, or a session that is now someone else's (identity says whose) in one is said to the others on the named channel,
 * which then ask the server. Only that something changed is said,
 * never anything of the session. One channel sends and hears, so a page never hears itself. */
export function sessionStore<Me>(
  ask: (signal?: AbortSignal) => Promise<Me>,
  channelName: string,
  identity: (me: Me) => string,
): SessionStore<Me> {
  let current: Session<Me> = { state: "unknown" };
  const listeners = new Set<() => void>();
  let channel: BroadcastChannel | null = null;

  const shared = (): BroadcastChannel | null => {
    if (channel === null && typeof BroadcastChannel === "function") {
      channel = new BroadcastChannel(channelName);
    }
    return channel;
  };

  // Questions about the session are numbered as they are asked, and what this page did to the session takes a number too: an
  // answer to a question older than what was last recorded says how things were, and is dropped.
  let asked = 0;
  let recorded = 0;
  const answered = (question: number, next: Session<Me>): void => {
    if (question >= recorded) {
      recorded = question;
      set(next);
    }
  };

  // Signed out keeps why: ended under it when it was signed in, else what was known.
  const signedOutBecause = (): Session<Me> => {
    if (current.state === "signed-out") {
      return current;
    }
    return { state: "signed-out", why: current.state === "signed-in" ? "ended" : "not_yet" };
  };

  const set = (next: Session<Me>): void => {
    const before = current;
    current = next;
    const known = before.state === "signed-in" || before.state === "signed-out";
    const other =
      before.state === "signed-in" && next.state === "signed-in" && identity(before.me) !== identity(next.me);
    if (other || (known && (before.state === "signed-in") !== (next.state === "signed-in"))) {
      shared()?.postMessage("changed");
    }
    for (const l of listeners) {
      l();
    }
  };

  const subscribe = (onChange: () => void): (() => void) => {
    listeners.add(onChange);
    return () => listeners.delete(onChange);
  };

  const read = async (signal?: AbortSignal): Promise<Session<Me>> => {
    const question = ++asked;
    try {
      answered(question, { state: "signed-in", me: await ask(signal) });
    } catch (err) {
      if (!(err instanceof ApiError) || signal?.aborted === true) {
        throw err;
      }
      answered(question, err.kind === "unauthenticated" ? signedOutBecause() : { state: "failed", error: err });
    }
    return current;
  };

  const recheck = async (): Promise<void> => {
    const question = ++asked;
    try {
      answered(question, { state: "signed-in", me: await ask() });
    } catch (err) {
      if (err instanceof ApiError && err.kind === "unauthenticated") {
        answered(question, signedOutBecause());
      }
    }
  };

  const done = (next: Session<Me>): void => answered(++asked, next);

  const watch = (): (() => void) => {
    const again = () => void recheck();
    const onVisible = () => {
      if (document.visibilityState === "visible") {
        again();
      }
    };
    const onShow = (e: PageTransitionEvent) => {
      if (e.persisted) {
        again();
      }
    };
    const heard = shared();
    heard?.addEventListener("message", again);
    document.addEventListener("visibilitychange", onVisible);
    window.addEventListener("pageshow", onShow);
    return () => {
      heard?.removeEventListener("message", again);
      document.removeEventListener("visibilitychange", onVisible);
      window.removeEventListener("pageshow", onShow);
    };
  };

  return {
    useSession: () => useSyncExternalStore(subscribe, () => current),
    now: () => current,
    read,
    recheck,
    watch,
    forget: () => done({ state: "unknown" }),
    ended: () => done({ state: "signed-out", why: "ended" }),
    signedOut: () => done({ state: "signed-out", why: "signed_out" }),
  };
}
