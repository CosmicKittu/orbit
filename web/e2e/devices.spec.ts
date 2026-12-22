import { execFileSync } from "node:child_process"
import fs from "node:fs"
import http from "node:http"
import os from "node:os"
import path from "node:path"
import { chromium, expect, test, type BrowserContext } from "@playwright/test"

import { api, fill, sandbox } from "./sandbox"

const PORT = 4796
const box = sandbox(PORT)
const profile = fs.mkdtempSync(path.join(os.tmpdir(), "orbit-profile-"))
const extension = path.resolve(__dirname, "../../extension/dist")

// SAMPLE DATA. Stands in for a page with documentation and for one without.
const site = http.createServer((req, res) => {
  res.setHeader("Content-Type", "text/html")
  res.end(`<title>${req.url?.startsWith("/docs") ? "How channels work" : "My bank"}</title><p>secret page text`)
})
const SITE = PORT + 300
let browser: BrowserContext

test.beforeAll(async () => {
  await new Promise<void>((r) => site.listen(SITE, "127.0.0.1", r))
  await fill(box)
  await api(box, "PATCH", "/settings", { learning_sites: ["127.0.0.1/docs"] })
  browser = await chromium.launchPersistentContext(profile, {
    executablePath: process.env.CHROMIUM_PATH, channel: process.env.CHROMIUM_PATH ? undefined : "chromium", headless: true,
    args: [`--disable-extensions-except=${extension}`, `--load-extension=${extension}`],
  })
})
test.afterAll(async () => {
  await browser?.close()
  site.close()
  await box.stop()
  box.remove()
  fs.rmSync(profile, { recursive: true, force: true })
})

test("the extension connects, notices learning, and keeps a thought while Orbit is off", async () => {
  const worker = browser.serviceWorkers()[0] ?? (await browser.waitForEvent("serviceworker"))
  const id = new URL(worker.url()).host

  const page = await browser.newPage()
  await page.goto(box.url + "/integrations/")
  await page.getByRole("button", { name: "Connect a browser" }).click()
  const code = await page.getByText(/^[A-Z2-9]{4}-[A-Z2-9]{4}$/).innerText()

  const popup = await browser.newPage()
  await popup.goto(`chrome-extension://${id}/popup.html`)
  await popup.getByLabel("Code").fill("WRONG-ONE")
  await popup.getByText("Orbit uses another port").click()
  await popup.getByLabel("Port").fill(String(PORT))
  await popup.getByRole("button", { name: "Connect" }).click()
  await expect(popup.getByRole("alert")).toContainText("isn't valid")
  await popup.getByLabel("Code").fill(code.toLowerCase())
  await popup.getByRole("button", { name: "Connect" }).click()
  await expect(popup.getByRole("heading", { name: "Submit the OS assignment" })).toBeVisible()

  // Time passes on each page; the clock is moved instead of waiting for it.
  const spend = async (url: string, title: string) => {
    await page.bringToFront()
    await page.goto(`http://127.0.0.1:${SITE}${url}`)
    const seen = () => worker.evaluate(async () => ((await chrome.storage.session.get("current")) as { current?: { page: { url: string; title: string } } }).current?.page)
    await expect.poll(seen).toEqual({ url: `http://127.0.0.1:${SITE}${url}`, title })
    await page.waitForTimeout(500) // the browser may still report the same page again
    await worker.evaluate(async () => {
      const { current } = (await chrome.storage.session.get("current")) as { current: { since: number } }
      await chrome.storage.session.set({ current: { ...current, since: current.since - 80_000 } })
    })
  }
  await spend("/docs/channels?session=private", "How channels work")
  await spend("/account", "My bank")
  await popup.bringToFront()
  await popup.getByLabel("A thought to keep").fill("Try a worker pool")
  await popup.keyboard.press("Enter")
  await expect(popup.getByText("Saved. You can let go of it now.")).toBeVisible()

  const kept = JSON.stringify(await api(box, "GET", "/export"))
  expect(kept).toContain("Try a worker pool")
  expect(kept).toContain(`http://127.0.0.1:${SITE}/docs/channels`)
  for (const never of ["session=private", "My bank", "/account", "secret page text"]) expect(kept).not.toContain(never)

  await box.stop()
  await popup.getByLabel("A thought to keep").fill("Thought without Orbit")
  await popup.keyboard.press("Enter")
  await expect(popup.getByText("Kept here. It goes to Orbit when Orbit runs again.")).toBeVisible()
  await popup.reload()
  await expect(popup.getByText(/Orbit isn't running/)).toBeVisible()
  await box.start()
  await popup.evaluate(() => chrome.runtime.sendMessage({ do: "sync" }))
  expect(JSON.stringify(await api(box, "GET", "/captures"))).toContain("Thought without Orbit")

  // Disconnecting in Orbit ends it.
  await page.goto(box.url + "/integrations/")
  await page.getByRole("button", { name: "Disconnect" }).click()
  await expect(page.getByRole("button", { name: "Disconnect" })).toHaveCount(0)
  await popup.evaluate(() => chrome.runtime.sendMessage({ do: "sync" }))
  await popup.reload()
  await expect(popup.getByRole("heading", { name: "Connect to Orbit" })).toBeVisible()
})

test("a phone can reach Orbit only after I turn it on", async ({ page }) => {
  // curl stands in for the phone. The app checks the certificate's fingerprint.
  const curl = (...args: string[]) => execFileSync("curl", ["--noproxy", "*", "-sk", "-m", "5", "-H", "Content-Type: application/json", ...args], { encoding: "utf8" })
  const base = "https://127.0.0.1:4748/api/device/v1"
  expect(() => curl(base + "/context")).toThrow()

  await page.goto(box.url + "/integrations/")
  await page.getByRole("switch", { name: /Let a paired phone/ }).click()
  const answer = page.waitForResponse((r) => r.url().endsWith("/devices/code"))
  await page.getByRole("button", { name: "Connect a phone" }).click()
  await expect(page.getByAltText("Code for connecting your phone")).toBeVisible()
  const link = new URL((await (await answer).json()).link)
  expect(link.searchParams.get("f")).toMatch(/^[0-9a-f]{64}$/)

  expect(curl(base + "/context")).toContain("unpaired")
  const { token } = JSON.parse(curl("-d", JSON.stringify({ code: link.searchParams.get("c"), name: "Sample phone" }), base + "/pair"))
  const today = new Date().toISOString()
  const events = [
    { kind: "phone_used", id: "a", at: today, title: "Sample Video App", seconds: 2400, count: 9, marked: true },
    { kind: "phone_pickups", id: "b", at: today, title: "Pickups", count: 31 },
    { kind: "phone_pause", id: "c", at: today, title: "Sample Video App", choice: "back", marked: true },
  ]
  expect(curl("-H", `Authorization: Bearer ${token}`, "-d", JSON.stringify({ events }), base + "/sync")).toContain("Submit the OS assignment")
  expect(curl("-H", `Authorization: Bearer ${token}`, "https://127.0.0.1:4748/api/v1/export")).not.toContain("tasks")

  await page.goto(box.url + "/timeline/")
  await expect(page.getByText(/^40 min(utes)? on the phone, .*31 pickups, 1 pause shown, and you went back after 1/)).toBeVisible()
  await page.goto(box.url + "/integrations/")
  await page.getByRole("switch", { name: /Let a paired phone/ }).click()
  await expect(page.getByRole("button", { name: "Connect a phone" })).toHaveCount(0)
  expect(() => curl(base + "/context")).toThrow()
})

test("learning and portfolio come from my records", async ({ page }) => {
  await api(box, "POST", "/practice/attempts", { problem: "two-sum", result: "solved" })
  await page.goto(box.url + "/learning/")
  await expect(page.getByRole("heading", { name: "Languages" })).toBeVisible()
  await expect(page.getByRole("listitem").filter({ hasText: /^Go/ }).getByRole("link", { name: "tasklane-api" })).toBeVisible()
  await expect(page.getByRole("link", { name: "Two Sum" }).first()).toBeVisible()
  await expect(page.getByText("The last 12 weeks", { exact: true })).toBeVisible()
  await page.goto(box.url + "/portfolio/")
  await page.getByLabel("tasklane-api").check()
  await expect(page.getByLabel("Your portfolio")).toContainText("**Why I made it.** I want to understand how real backends")
  await expect(page.getByLabel("Your portfolio")).toContainText("- Users can sign up")
})
