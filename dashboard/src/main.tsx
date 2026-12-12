import { StrictMode } from "react";
import { createRoot } from "react-dom/client";
import { Dashboard } from "./App";
import { gatewayUrl } from "./config";
import { useLive } from "./useLive";
import "./styles.css";

function Root() {
  const { state, status } = useLive(gatewayUrl());
  return <Dashboard state={state} status={status} />;
}

const root = document.getElementById("root");
if (root) {
  createRoot(root).render(
    <StrictMode>
      <Root />
    </StrictMode>,
  );
}
