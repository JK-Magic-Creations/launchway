import { useEffect, useRef, useState } from "react";
import { memberSession } from "../access/memberSession.ts";
import { SignedInOnly, SignInFirst } from "../access/SignedInOnly.tsx";
import { forgetSession, readSession, watchSession } from "../access/session.ts";
import { briefs } from "../pages/briefs.ts";
import { Crash } from "../pages/Crash.tsx";
import { NotFound } from "../pages/NotFound.tsx";
import { ErrorBoundary } from "./ErrorBoundary.tsx";
import { Layout } from "./Layout.tsx";
import { pageAt } from "./registry.ts";
import { Params, usePath } from "./router.ts";
import { usePresence } from "./viewer.ts";

function forgetBoth(): void {
  forgetSession();
  memberSession.forget();
}

/** useFirstSessionRead asks the server once, when the application starts, whether this browser is signed in, as the operator and
 * as a person in an Organization (two cookies, and neither stands for the other), and then watches for a change made elsewhere:
 * another page of the installation, or the page coming back into view. */
function useFirstSessionRead(): void {
  // Nothing is known of either session before the server answers: no signed-in page is drawn on an earlier answer.
  useState(forgetBoth);
  const [thrown, setThrown] = useState<unknown>(null);
  if (thrown !== null) {
    throw thrown;
  }
  useEffect(() => {
    const stop = new AbortController();
    const fail = (err: unknown) => {
      if (!stop.signal.aborted) {
        setThrown(err);
      }
    };
    readSession(stop.signal).catch(fail);
    memberSession.read(stop.signal).catch(fail);
    const unwatch = watchSession();
    const unwatchMember = memberSession.watch();
    return () => {
      stop.abort();
      unwatch();
      unwatchMember();
    };
  }, []);
}

/** The tab's title of the front page. */
const frontTitle = "Launchway: your code’s runway to production";

const noParams: Readonly<Record<string, string>> = {};

/** focusHeading puts the focus on the page's heading. A page that is still arriving has none yet, so the focus moves when it is drawn;
 * the watch ends then, or when the page is left. */
function focusHeading(): () => void {
  const heading = () => document.querySelector<HTMLElement>("main h1");
  const now = heading();
  if (now !== null) {
    now.focus();
    return () => undefined;
  }
  const watch = new MutationObserver(() => {
    const arrived = heading();
    if (arrived !== null) {
      watch.disconnect();
      arrived.focus();
    }
  });
  watch.observe(document.body, { childList: true, subtree: true });
  return () => watch.disconnect();
}

/** App draws the page at the address inside the frame. When the page changes, the tab's title follows and the focus moves to
 * the new page's heading, so a screen reader reads where it arrived. A signed-in page is drawn only for who may open it, and a
 * visitor who is not signed in only for the pages for a visitor. */
export function App() {
  useFirstSessionRead();
  const path = usePath();
  const found = pageAt(path);
  const page = found?.page;
  const focused = useRef(path);
  const title = page === undefined ? "Not found" : page.title;
  const presence = usePresence();
  const front = path === "/" && presence === "visitor";
  const tab = front ? frontTitle : `${title} · Launchway`;

  useEffect(() => {
    document.title = tab;
    if (focused.current === path) {
      return;
    }
    focused.current = path;
    return focusHeading();
  }, [path, tab]);

  const Shown = page === undefined ? NotFound : page.component;
  // A page that names no one and is not for a visitor is for who is signed in, either way.
  const closed = page !== undefined && page.access === undefined && page.visitor !== true && presence !== "signed-in";
  return (
    <Layout path={path} presence={presence} focal={page === undefined ? undefined : briefs[page.path]?.focal}>
      <ErrorBoundary key={path} fallback={(error) => <Crash error={error} />}>
        <Params value={found?.params ?? noParams}>
          {closed ? (
            <SignInFirst title={page.title} visitor={presence === "visitor"} />
          ) : page?.access === undefined ? (
            <Shown />
          ) : (
            <SignedInOnly who={page.access} title={page.title}>
              <Shown />
            </SignedInOnly>
          )}
        </Params>
      </ErrorBoundary>
    </Layout>
  );
}
