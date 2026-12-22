import { defineConfig } from "@playwright/test"

export default defineConfig({
  testDir: "e2e",
  timeout: 45_000,
  fullyParallel: false, // each file runs its own Orbit on its own port
  workers: 3,
  use: {
    actionTimeout: 8_000, locale: "en-GB", timezoneId: "Asia/Kolkata", screenshot: "only-on-failure",
    // Set CHROMIUM_PATH to use a browser you already have.
    launchOptions: { executablePath: process.env.CHROMIUM_PATH },
  },
})
