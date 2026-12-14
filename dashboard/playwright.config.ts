import { defineConfig, devices } from "@playwright/test";

// Browser tests of the dashboard against the running compose stack.
// Run with scripts/browser-test.sh, which starts the stack and runs these in
// the official Playwright image. Only 127.0.0.1 and localhost are used.
export default defineConfig({
  testDir: "./e2e",
  timeout: 240_000,
  expect: { timeout: 30_000 },
  retries: 0,
  workers: 1,
  reporter: [["list"]],
  outputDir: "/tmp/airmesh-playwright",
  use: {
    baseURL: process.env.AIRMESH_DASHBOARD_URL ?? "http://localhost:3000",
    trace: "off",
    screenshot: "off",
  },
  projects: [
    { name: "chromium", use: { ...devices["Desktop Chrome"] } },
    { name: "firefox", use: { ...devices["Desktop Firefox"] } },
  ],
});
