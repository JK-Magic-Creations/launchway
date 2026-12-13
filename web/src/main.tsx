import { StrictMode } from "react";
import { createRoot } from "react-dom/client";
import { App } from "./app/App.tsx";
import { applyTheme, savedTheme } from "./app/theme.ts";
import "./kit/tokens.css";
import "./kit/kit.css";
import "./app/shell.css";

applyTheme(savedTheme());
const root = document.getElementById("root");
if (root === null) {
  throw new Error("the page has no element with the id root");
}
createRoot(root).render(
  <StrictMode>
    <App />
  </StrictMode>,
);
