import { StrictMode } from "react";
import { createRoot } from "react-dom/client";
import { captureReturn } from "./access/providerReturn.ts";
import { watchForNewBuild } from "./api/newBuild.ts";
import { App } from "./app/App.tsx";
import { ErrorBoundary } from "./app/ErrorBoundary.tsx";
import { applyTheme, savedTheme } from "./app/theme.ts";
import "./kit/tokens.css";
import "./kit/kit.css";
import "./kit/layout.css";
import "./app/shell.css";
import "./repositories/repositories.css";
// Small sheets of the repository pages: with the first styles, a page that shows code or a description loads none of its own.
import "./repositories/highlight.css";
import "./repositories/markdown.css";
import { Crash } from "./pages/Crash.tsx";

// First of all: what an identity provider put in the address is out of it before anything is drawn or asked.
captureReturn();
applyTheme(savedTheme());
watchForNewBuild();
if (import.meta.env.VITE_SAMPLE_DATA === "1") {
  // A development build: a sample session and sample answers stand in for the server operations that do not exist yet.
  const { installSampleServer } = await import("./sample/server.ts");
  installSampleServer();
}
const root = document.getElementById("root");
if (root === null) {
  throw new Error("the page has no element with the id root");
}
createRoot(root).render(
  <StrictMode>
    <ErrorBoundary
      fallback={(error) => (
        <main className="crashed">
          <Crash error={error} whole={true} />
        </main>
      )}
    >
      <App />
    </ErrorBoundary>
  </StrictMode>,
);
