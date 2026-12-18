import { defineConfig, devices } from "@playwright/test";

// Records the AirMesh demo videos against a running compose stack: a desktop
// walkthrough and a short phone tour. Run with scripts/record-demo.sh. Only
// 127.0.0.1 and localhost are used.
const base = {
  baseURL: process.env.AIRMESH_DASHBOARD_URL ?? "http://localhost:3000",
  trace: "off" as const,
};

export default defineConfig({
  testDir: ".",
  timeout: 600_000,
  expect: { timeout: 240_000 },
  retries: 0,
  workers: 1,
  reporter: [["list"]],
  outputDir: process.env.AIRMESH_DEMO_OUT ?? "/tmp/airmesh-demo",
  projects: [
    {
      name: "desktop",
      testMatch: "record.spec.ts",
      use: {
        ...devices["Desktop Chrome"],
        ...base,
        viewport: { width: 1280, height: 800 },
        video: { mode: "on", size: { width: 1280, height: 800 } },
      },
    },
    {
      name: "phone",
      testMatch: "mobile.spec.ts",
      use: {
        ...devices["Pixel 7"],
        ...base,
        video: { mode: "on", size: { width: 412, height: 839 } },
      },
    },
  ],
});
