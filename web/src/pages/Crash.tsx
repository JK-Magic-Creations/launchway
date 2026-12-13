import { Button } from "../kit/Button.tsx";
import { PageHeader } from "../kit/PageHeader.tsx";

/** Crash is shown in place of a page that failed while it was drawn, or in place of the whole application when its frame
 * failed. It says so, and offers to load the page again. */
export function Crash({ error, whole = false }: { readonly error: unknown; readonly whole?: boolean }) {
  const what = error instanceof Error ? error.message : String(error);
  return (
    <>
      <PageHeader
        title={whole ? "The application failed" : "This page failed"}
        lead="Something went wrong in the browser while this page was drawn."
      />
      <section className="section" role="alert">
        <p>
          {whole ? "" : "The rest of the application still works. "}Loading the page again often helps. What failed:{" "}
          <code>{what}</code>
        </p>
        <Button kind="primary" onClick={() => window.location.reload()}>
          Load the page again
        </Button>
      </section>
    </>
  );
}
