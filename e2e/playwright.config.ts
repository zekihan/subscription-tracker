import { defineConfig } from "@playwright/test";

export default defineConfig({
  testDir: "./tests",
  // Each test has a server and a database of its own.
  fullyParallel: true,
  workers: 4,
  timeout: 30_000,
  expect: { timeout: 8_000 },
  use: {
    browserName: "chromium",
    trace: "retain-on-failure",
  },
});
