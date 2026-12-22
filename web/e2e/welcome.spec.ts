import { expect, test } from "@playwright/test"

import { api, repo, sandbox } from "./sandbox"

test("after a long break there is a welcome, not a backlog", async ({ page }) => {
  const away = sandbox(4792)
  repo(away, "old-project", [{ message: "Half a parser", daysAgo: 12, files: { "parse.go": "package p" } }])
  await away.start()
  await api(away, "POST", "/tasks", { title: "Long forgotten form", due_on: "2026-01-01" })
  await page.goto(away.url)
  await expect(page.getByText("Welcome back.")).toBeVisible()
  await expect(page.getByText("old-project")).toBeVisible()
  await expect(page.getByText(/passed|overdue|late/i)).toHaveCount(0)
  await page.getByRole("button", { name: "Show everything else" }).click()
  await expect(page.getByText("What you've done")).toBeVisible()
  await away.stop()
  away.remove()
})
