import { defineConfig, devices } from "@playwright/test";

// Records the AirMesh demo video against a running compose stack.
// Run with scripts/record-demo.sh. Only 127.0.0.1 and localhost are used.
export default defineConfig({
  testDir: ".",
  testMatch: "record.spec.ts",
  timeout: 600_000,
  expect: { timeout: 240_000 },
  retries: 0,
  workers: 1,
  reporter: [["list"]],
  outputDir: process.env.AIRMESH_DEMO_OUT ?? "/tmp/airmesh-demo",
  use: {
    ...devices["Desktop Chrome"],
    baseURL: process.env.AIRMESH_DASHBOARD_URL ?? "http://localhost:3000",
    viewport: { width: 1280, height: 800 },
    video: { mode: "on", size: { width: 1280, height: 800 } },
    trace: "off",
  },
});
