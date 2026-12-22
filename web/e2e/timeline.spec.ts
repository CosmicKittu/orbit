import fs from "node:fs"
import http from "node:http"
import path from "node:path"
import { expect, test } from "@playwright/test"

import { api, fill, sandbox } from "./sandbox"

const PORT = 4794
const box = sandbox(PORT)

// SAMPLE DATA. A stand-in for ActivityWatch: 40 minutes in an editor, 10 away.
const start = new Date(Date.now() - 50 * 60_000)
const event = (data: object, minutes: number) => ({ id: 1, timestamp: start.toISOString(), duration: minutes * 60, data })
const activityWatch = http.createServer((req, res) => {
  const url = req.url ?? ""
  res.setHeader("Content-Type", "application/json")
  if (url.startsWith("/api/0/buckets/?") || url === "/api/0/buckets/") return res.end(JSON.stringify({ w: { id: "w", type: "currentwindow" }, a: { id: "a", type: "afkstatus" } }))
  const from = new Date(new URL(url, "http://x").searchParams.get("start")!)
  if (from > new Date()) return res.end("[]")
  res.end(JSON.stringify(url.includes("/w/") ? [event({ app: "code", title: "hash.go - tasklane-api" }, 50)] : [event({ status: "not-afk" }, 40)]))
})

test.beforeAll(async () => {
  await new Promise<void>((r) => activityWatch.listen(PORT + 100, "127.0.0.1", r))
  await fill(box)
})
test.afterAll(async () => {
  activityWatch.close()
  await box.stop()
  box.remove()
})

test("a day shows sessions, app time and moments, and can be searched", async ({ page }) => {
  await api(box, "POST", "/sync/activitywatch")
  await page.goto(box.url + "/timeline/")
  const search = page.getByLabel("Search your history")
  await search.fill("password hash")
  await expect(page.getByRole("list", { name: "Found" }).getByText("Write tests for password hashing")).toBeVisible()
  await page.getByRole("button", { name: "Code" }).click()
  await expect(page.getByRole("list", { name: "Found" }).getByText("Write tests for password hashing")).toHaveCount(0)
  await expect(page.getByRole("list", { name: "Found" }).getByText("Add password hashing")).toBeVisible()
  await page.getByRole("button", { name: "Everything" }).click()
  await search.fill("")
  await expect(page.getByRole("heading", { name: "Moments" })).toBeVisible()
  await page.getByRole("button", { name: "The day before" }).click()
  await expect(page.getByRole("heading", { name: "Yesterday" })).toBeVisible()
  const day: { counts: { coding_minutes: number }; apps: unknown[] }[] = [await api(box, "GET", "/timeline"), await api(box, "GET", `/timeline?date=${new Date(Date.now() - 86_400_000).toLocaleDateString("en-CA", { timeZone: "Asia/Kolkata" })}`)]
  expect(day[0].counts.coding_minutes + day[1].counts.coding_minutes).toBeGreaterThanOrEqual(39) // around midnight it is split over two days
})

test("resume opens the project folder in the editor", async ({ page }) => {
  await page.goto(box.url)
  await page.getByRole("button", { name: "Resume in VS Code" }).click()
  await expect(page.getByText("Opening it in VS Code.")).toBeVisible()
  await expect.poll(() => fs.existsSync(path.join(box.home, "opened")) && fs.readFileSync(path.join(box.home, "opened"), "utf8").trim()).toBe(path.join(box.home, "Projects", "tasklane-api"))
  expect(box.orbit("resume")).toContain("Get login working with sessions")
  expect(box.orbit("today")).toContain("Finished: Write tests for password hashing")
  expect(box.orbit("projects")).toContain("25%, 1 of 4 milestones")
})

test("tracking can be paused and starts again", async ({ page }) => {
  await page.goto(box.url + "/settings/")
  await page.getByRole("button", { name: "Pause for an hour" }).click()
  await expect(page.getByText(/^Paused until/)).toBeVisible()
  await page.getByRole("button", { name: "Track again" }).click()
  await expect(page.getByRole("button", { name: "Pause for an hour" })).toBeVisible()
  expect(box.orbit("pause", "--minutes", "5")).toContain("Tracking is paused until")
  expect(box.orbit("pause", "--end")).toContain("Tracking again.")
})
