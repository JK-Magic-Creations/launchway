import { useEffect, useRef } from "react";
import { Crash } from "../pages/Crash.tsx";
import { NotFound } from "../pages/NotFound.tsx";
import { usePage } from "./access.ts";
import { ErrorBoundary } from "./ErrorBoundary.tsx";
import { Layout } from "./Layout.tsx";
import { usePath } from "./router.ts";

/** App draws the page at the address inside the frame. When the page changes, the tab's title follows and the focus moves to
 * the new page's heading, so a screen reader reads where it arrived. */
export function App() {
  const path = usePath();
  const page = usePage(path);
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
        <Shown />
      </ErrorBoundary>
    </Layout>
  );
}
