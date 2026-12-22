import http from "node:http"
import { expect, test } from "@playwright/test"

import { api, fill, sandbox } from "./sandbox"

const PORT = 4795
const box = sandbox(PORT)

// SAMPLE DATA. A stand-in for the AI services. It answers by purpose, in the
// chat format NVIDIA and Gemini document. No live service is called.
const seen: string[] = []
const service = http.createServer((req, res) => {
  let body = ""
  req.on("data", (d) => (body += d))
  req.on("end", () => {
    res.setHeader("Content-Type", "application/json")
    if (req.url?.endsWith("/models")) return res.end(JSON.stringify({ data: [{ id: "sample-model" }] }))
    seen.push(body)
    const text = body.includes('{\\"first\\"') ? '{"first":"Open session.go","steps":["Write the struct","Save the cookie"]}'
      : body.includes("milestones that lead") ? '{"milestones":["A stranger can use it"]}'
      : body.includes("separate things in it") ? '{"items":[{"kind":"learning","title":"Learn ROS 2 once Go is done"},{"kind":"task","title":"Revise binary trees"}]}'
      : body.includes("Answer the question") ? "You wrote tests for password hashing [1]."
      : "A day about login."
    res.end(JSON.stringify({ choices: [{ message: { content: text }, finish_reason: "stop" }], usage: { total_tokens: 200 } }))
  })
})

test.beforeAll(async () => {
  await new Promise<void>((r) => service.listen(PORT + 200, "127.0.0.1", r))
  await fill(box)
})
test.afterAll(async () => {
  service.close()
  await box.stop()
  box.remove()
})

test("the journal keeps facts, and I add my own words", async ({ page }) => {
  await page.goto(box.url + "/journal/")
  await expect(page.getByRole("heading", { name: "Today so far" })).toBeVisible()
  await expect(page.getByText("Write tests for password hashing")).toBeVisible()
  await expect(page.getByRole("button", { name: /What might this day show/ })).toHaveCount(0) // AI is off
  await page.getByRole("button", { name: /^Your note for/ }).first().click()
  await page.keyboard.type("Slow start, good end")
  await page.keyboard.press("Enter")
  await expect(page.getByText("Slow start, good end")).toBeVisible()
  await page.getByRole("button", { name: "Week", exact: true }).click()
  await expect(page.getByRole("heading", { name: "Shipped" })).toBeVisible()
  await page.getByRole("button", { name: "Decisions" }).click()
  await page.getByRole("button", { name: "Write down a decision" }).click()
  await page.getByLabel("What did you decide?").fill("Use SQLite")
  await page.getByLabel("Why?").fill("One file, no server")
  await page.getByRole("button", { name: "Save" }).click()
  await expect(page.getByText("One file, no server")).toBeVisible()
})

test("questions are answered from records without AI", async ({ page }) => {
  await page.goto(box.url + "/ask/")
  await page.getByLabel("Your question").fill("Why did I start tasklane-api?")
  await page.keyboard.press("Enter")
  await expect(page.getByText(/^You wrote: “I want to understand how real backends/)).toBeVisible()
  await page.getByLabel("Your question").fill("When did I last bake bread?")
  await page.keyboard.press("Enter")
  await expect(page.getByText("There is nothing about that in your records.")).toBeVisible()
})

test("AI is off until I turn it on, and shows what it sends", async ({ page }) => {
  await page.goto(box.url + "/settings/")
  await expect(page.getByText("People at Google may read it")).toBeVisible()
  await expect(page.getByRole("switch", { name: /Use Google Gemini/ })).toBeDisabled()
  await page.getByLabel("Your Google Gemini key").fill("sample-key-1234")
  await page.getByRole("button", { name: "Save", exact: true }).click()
  await page.getByRole("switch", { name: /Use Google Gemini/ }).click()
  await expect(page.getByText("Show me what will be sent, every time")).toBeVisible()
  await page.getByRole("button", { name: "Load the list" }).click()
  await page.getByLabel("Model").click()
  await page.getByRole("option", { name: "sample-model" }).click()

  await page.goto(box.url + "/ideas/")
  await page.getByRole("button", { name: "Sort with AI" }).click()
  const preview = page.getByLabel("What will be sent")
  await expect(preview).toContainText("Learn ROS 2 after finishing Go")
  expect(seen).toHaveLength(0)
  await page.getByRole("button", { name: "Don't send" }).click()
  expect(seen).toHaveLength(0)
  await page.getByRole("button", { name: "Sort with AI" }).click()
  await page.getByRole("button", { name: "Send", exact: true }).click()
  await expect(page.getByText("Learn ROS 2 once Go is done")).toBeVisible()
  await expect(page.getByText("tomorrow", { exact: true })).toBeVisible() // the date comes from the rules, not from the AI
  expect(seen).toHaveLength(1)
  expect(seen[0]).not.toContain("sample-key")

  await page.goto(box.url + "/ask/")
  await page.getByLabel("Your question").fill("password hashing tests")
  await page.keyboard.press("Enter")
  await page.getByRole("button", { name: "Answer in full sentences with AI" }).click()
  await page.getByRole("button", { name: "Send", exact: true }).click()
  await expect(page.getByText("You wrote tests for password hashing [1].")).toBeVisible()
  await expect(page.getByText(/^Written by Google Gemini/)).toBeVisible()
  await expect(page.getByRole("list", { name: "Records" }).getByRole("listitem")).toHaveCount(1)
})

test("AI steps and milestones count only when I add them", async ({ page }) => {
  await api(box, "PATCH", "/settings", { ai_preview: false })
  await page.goto(box.url + "/tasks/")
  await page.getByText("Implement session cookies for login").click()
  await page.getByRole("button", { name: "Make it smaller" }).click()
  await expect(page.getByLabel("A tiny first step")).toHaveValue("Open session.go")
  const count = async () => ((await api(box, "GET", "/tasks")) as unknown[]).length
  const before = await count()
  await page.getByRole("list", { name: "Suggested steps" }).getByRole("button", { name: "Add as task" }).first().click()
  await expect.poll(count).toBe(before + 1)
  await page.getByRole("button", { name: "Cancel" }).click()

  const main = (await api(box, "GET", "/projects")).find((p: { name: string }) => p.name === "tasklane-api")
  await page.goto(`${box.url}/project/?id=${main.id}`)
  await expect(page.getByText("25%, 1 of 4")).toBeVisible()
  await page.getByRole("button", { name: "Suggest milestones" }).click()
  await expect(page.getByText("A stranger can use it")).toBeVisible()
  await expect(page.getByText("25%, 1 of 4")).toBeVisible()
  await page.getByRole("list", { name: "Suggested milestones" }).getByRole("button", { name: "Add" }).click()
  await expect(page.getByText("20%, 1 of 5")).toBeVisible()
})
