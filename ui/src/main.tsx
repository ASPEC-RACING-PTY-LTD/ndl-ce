import { StrictMode } from "react";
import { createRoot } from "react-dom/client";
import { App } from "./App";
import "@fontsource-variable/inter";
import "./styles/index.css";
import { startThemeSync } from "./theme";
import { installTableSorting } from "./ui/autoSort";

// The theme is cached in this browser, so it is applied before the first paint.
startThemeSync();
installTableSorting();

const root = document.getElementById("root");
if (!root) {
  throw new Error("root element missing");
}

createRoot(root).render(
  <StrictMode>
    <App />
  </StrictMode>,
);
