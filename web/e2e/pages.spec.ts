import AxeBuilder from "@axe-core/playwright"
import { expect, test } from "@playwright/test"

import { fill, sandbox } from "./sandbox"

const box = sandbox(4793)
test.beforeAll(() => fill(box))
test.afterAll(async () => {
  await box.stop()
  box.remove()
})

for (const path of ["/", "/projects/", "/tasks/", "/ideas/", "/practice/", "/timeline/", "/learning/", "/portfolio/", "/journal/", "/ask/", "/integrations/", "/settings/"]) {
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
