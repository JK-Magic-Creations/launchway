import { StrictMode } from "react";
import { createRoot } from "react-dom/client";
import { App } from "./app/App.tsx";
import { ErrorBoundary } from "./app/ErrorBoundary.tsx";
import { applyTheme, savedTheme } from "./app/theme.ts";
import "./kit/tokens.css";
import "./kit/kit.css";
import "./app/shell.css";
import "./pages/explorer/explorer.css";
import { Crash } from "./pages/Crash.tsx";

applyTheme(savedTheme());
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
