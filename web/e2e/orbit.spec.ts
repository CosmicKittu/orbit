import AxeBuilder from "@axe-core/playwright"
import { expect, test } from "@playwright/test"

import { api, fill, sandbox } from "./sandbox"

const box = sandbox(4791)
test.beforeAll(() => fill(box))
test.afterAll(async () => {
  await box.stop()
  box.remove()
})

test("home shows one action and the last session", async ({ page }) => {
  await page.goto(box.url)
  const now = page.getByRole("region", { name: "Do this next" })
  await expect(now.getByText("Submit the OS assignment")).toBeVisible()
  await expect(page.getByText("Get login working with sessions")).toBeVisible()
  await expect(page.getByText("internal/auth/session.go")).toBeVisible()
  await expect(page.getByText("2 files not committed")).toBeVisible()
  await expect(page.getByText("25%, 1 of 4 milestones reached")).toBeVisible()

  await now.getByRole("button", { name: "Skip" }).click()
  await expect(now.getByText("Implement session cookies for login")).toBeVisible()
  await now.getByRole("button", { name: "I don't feel like it" }).click()
  await expect(now.getByText("Open session.go and write the Session struct.")).toBeVisible()
  await now.getByRole("button", { name: "Start" }).click()
  await now.getByRole("button", { name: "Done" }).click()
  await expect(page.getByText("Finished: Implement session cookies for login")).toBeVisible()
})

test("a messy thought becomes a task only after I keep it", async ({ page }) => {
  await page.goto(box.url + "/tasks/")
  await expect(page.getByText("Revise binary trees")).toHaveCount(0)
  await page.goto(box.url + "/ideas/")
  const row = page.getByRole("listitem").filter({ hasText: "Revise binary trees" }).last()
  await row.getByRole("button", { name: "Keep", exact: true }).click()
  await page.getByRole("link", { name: "Tasks" }).first().click()
  await expect(page.getByText("Revise binary trees")).toBeVisible()
  await expect(page.getByText("tomorrow")).toBeVisible()
})

test("keyboard: capture and move around", async ({ page }) => {
  await page.goto(box.url)
  await expect(page.getByText("Where you left off")).toBeVisible()
  await page.keyboard.press("c")
  await page.keyboard.type("What if the ring glowed")
  await page.keyboard.press("Enter")
  await expect(page.getByText("Saved.")).toBeVisible()
  await expect(page.getByRole("dialog")).toHaveCount(0)
  await page.keyboard.press("g")
  await page.keyboard.press("i")
  await expect(page.getByRole("heading", { name: "Ideas", exact: true })).toBeVisible()
  await page.keyboard.press("Control+k")
  await page.keyboard.type("portfolio")
  await expect(page.getByRole("option", { name: "portfolio-site" })).toBeVisible()
  await page.keyboard.press("Enter")
  await expect(page.getByRole("button", { name: /Project name: portfolio-site/ })).toBeVisible()
})

test("a fourth active project asks which one can wait", async ({ page }) => {
  for (const p of (await api(box, "GET", "/projects")).filter((p: { state: string }) => p.state !== "active")) await api(box, "DELETE", `/projects/${p.id}`)
  for (const p of await api(box, "GET", "/projects")) await api(box, "PATCH", `/projects/${p.id}`, { state: "active" })
  await page.goto(box.url + "/projects/")
  await page.getByRole("button", { name: "New project" }).click()
  await page.getByLabel("Name").fill("Tiny shell")
  await page.getByRole("button", { name: "Create project" }).click()
  await page.getByRole("button", { name: "Park ros-notes" }).click()
  await expect(page.getByText("ros-notes is parked. Tiny shell is active.")).toBeVisible()
})

test("a thought survives Orbit being stopped, and so does the page", async ({ page }) => {
  await page.goto(box.url)
  await expect(page.getByText("Where you left off")).toBeVisible()
  await page.evaluate(() => navigator.serviceWorker.ready)
  await page.reload()
  await expect(page.getByText("Where you left off")).toBeVisible()
  await box.stop()
  await page.reload()
  await expect(page.getByText("Orbit isn't running right now.")).toBeVisible()
  await expect(page.getByText("tasklane-api").first()).toBeVisible()
  await page.getByLabel("What's on your mind?").first().fill("Buy a raincoat")
  await page.keyboard.press("Enter")
  await expect(page.getByText("Saved in this browser.")).toBeVisible()
  await box.start()
  await page.reload()
  await expect(page.getByText("1 waiting thought moved into Orbit.")).toBeVisible()
  const list: { body: string }[] = await api(box, "GET", "/captures")
  expect(list.filter((c) => c.body === "Buy a raincoat")).toHaveLength(1)
})

for (const path of ["/", "/projects/", "/tasks/", "/ideas/", "/integrations/", "/settings/"]) {
  test(`${path} is accessible and fits a phone`, async ({ page }) => {
    await page.setViewportSize({ width: 360, height: 740 })
    await page.goto(box.url + path)
    await page.waitForLoadState("networkidle")
    const wide = await page.evaluate(() => document.documentElement.scrollWidth - innerWidth)
    expect(wide).toBeLessThanOrEqual(0)
    const { violations } = await new AxeBuilder({ page }).analyze()
    expect(violations.map((v) => `${v.id}: ${v.nodes.map((n) => n.target).join(" | ")}`)).toEqual([])
  })
}
