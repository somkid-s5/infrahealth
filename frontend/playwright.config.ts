import { defineConfig, devices } from "@playwright/test";

const baseURL = process.env.UI_BASE_URL ?? "http://127.0.0.1:4173";
const useExternalPreview = Boolean(process.env.UI_BASE_URL);
const runningMockSuite = process.argv.some((argument) => argument.endsWith("mock.spec.ts"));

export default defineConfig({
  testDir: "./playwright",
  outputDir: "./test-results",
  fullyParallel: true,
  forbidOnly: Boolean(process.env.CI),
  retries: process.env.CI ? 2 : 0,
  reporter: process.env.CI ? "dot" : "list",
  use: {
    baseURL,
    trace: "on-first-retry",
    screenshot: "only-on-failure",
    video: "off",
    ...devices["Desktop Chrome"],
  },
  webServer: useExternalPreview
    ? undefined
    : {
        command: "npm run preview -- --host 127.0.0.1 --port 4173",
        url: baseURL,
        reuseExistingServer: !process.env.CI && !runningMockSuite,
        timeout: 120_000,
      },
});
