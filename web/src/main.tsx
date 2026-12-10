import { StrictMode } from "react";

import { createRoot } from "react-dom/client";

import { installE2E } from "@lib/e2e";
import { inNativeWebview } from "@lib/mockTransport";
import { App } from "@src/App";
import "@fontsource-variable/geist";
import "@fontsource-variable/geist-mono";
import "@src/index.css";
import { routeFromHash } from "@src/route";

async function boot() {
  // Plain-browser dev preview: no app web view, so fake the backend with fixtures.
  if (import.meta.env.DEV && !inNativeWebview()) {
    const { installDevMock } = await import("@src/devMock");
    installDevMock(routeFromHash(window.location.hash));
  }
  installE2E();
  const root = document.getElementById("root");
  if (!root) throw new Error("missing #root");
  createRoot(root).render(
    <StrictMode>
      <App />
    </StrictMode>,
  );
}

void boot();
