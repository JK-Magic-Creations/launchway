import { useEffect, useRef, useState } from "react";
import { OperatorOnly } from "../access/OperatorOnly.tsx";
import { forgetSession, readSession, watchSession } from "../access/session.ts";
import { Crash } from "../pages/Crash.tsx";
import { NotFound } from "../pages/NotFound.tsx";
import { ErrorBoundary } from "./ErrorBoundary.tsx";
import { Layout } from "./Layout.tsx";
import { pageAt } from "./registry.ts";
import { usePath } from "./router.ts";

/** useFirstSessionRead asks the server once, when the application starts, whether this browser is signed in, and then watches
 * for a change made elsewhere: another page of the installation, or the page coming back into view. */
function useFirstSessionRead(): void {
  // Nothing is known of the session before the server answers: no page of the operator's is drawn on an earlier answer.
  useState(forgetSession);
  const [thrown, setThrown] = useState<unknown>(null);
  if (thrown !== null) {
    throw thrown;
  }
  useEffect(() => {
    const stop = new AbortController();
    readSession(stop.signal).catch((err: unknown) => {
      if (!stop.signal.aborted) {
        setThrown(err);
      }
    });
    const unwatch = watchSession();
    return () => {
      stop.abort();
      unwatch();
    };
  }, []);
}

/** App draws the page at the address inside the frame. When the page changes, the tab's title follows and the focus moves to
 * the new page's heading, so a screen reader reads where it arrived. A page of the operator's is drawn only for a signed-in
 * operator. */
export function App() {
  useFirstSessionRead();
  const path = usePath();
  const page = pageAt(path);
  const focused = useRef(path);
  const title = page === undefined ? "Not found" : page.title;

  useEffect(() => {
    document.title = `${title} · Launchway`;
    if (focused.current !== path) {
      focused.current = path;
      document.querySelector<HTMLElement>("main h1")?.focus();
    }
  }, [path, title]);

  const Shown = page === undefined ? NotFound : page.component;
  return (
    <Layout path={path}>
      <ErrorBoundary key={path} fallback={(error) => <Crash error={error} />}>
        {page?.access === "operator" ? (
          <OperatorOnly title={page.title}>
            <Shown />
          </OperatorOnly>
        ) : (
          <Shown />
        )}
      </ErrorBoundary>
    </Layout>
  );
}
