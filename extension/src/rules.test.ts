import assert from "node:assert/strict"
import { test } from "node:test"

import { add, classify, clean, type Visit } from "./rules.ts"

const rules = { sites: ["go.dev", "nextjs.org/docs"], words: ["tutorial"] }

test("addresses lose everything personal", () => {
  assert.equal(clean("https://me:pw@go.dev/doc?token=1#x"), "https://go.dev/doc")
  assert.equal(clean("https://www.youtube.com/watch?v=abc&list=z"), "https://www.youtube.com/watch?v=abc")
  assert.equal(clean("file:///home/me/secret.txt"), null)
  assert.equal(clean("chrome://settings"), null)
})

test("only what is on the list counts", () => {
  const is = (url: string, title = "") => classify({ url, title }, rules, {}) !== null
  assert.ok(is("https://go.dev/doc"))
  assert.ok(is("https://pkg.go.dev/net/http"))
  assert.ok(!is("https://notgo.dev/"))
  assert.ok(is("https://nextjs.org/docs/app"))
  assert.ok(!is("https://nextjs.org/blog"))
  assert.ok(is("https://www.youtube.com/watch?v=1", "Go Tutorial - YouTube"))
  assert.ok(!is("https://www.youtube.com/watch?v=1", "Cat video"))
  assert.ok(!is("https://www.youtube.com/results", "tutorial"))
})

test("my own choice wins", () => {
  assert.deepEqual(classify({ url: "https://blog.example/a?x=1", title: "" }, rules, { "https://blog.example/a": true }), { url: "https://blog.example/a", marked: true })
  assert.equal(classify({ url: "https://go.dev/", title: "" }, rules, { "https://go.dev/": false }), null)
})

test("time adds up by the hour, and sleep is not counted", () => {
  const visits: Record<string, Visit> = {}
  const t = Date.parse("2026-12-23T10:58:30Z")
  const page = { url: "https://go.dev/", title: "(3) Go course - YouTube" }
  const found = { url: "https://go.dev/", marked: false }
  add(visits, page, found, t, t + 60_000)
  add(visits, page, found, t + 60_000, t + 90_000)
  assert.equal(Object.values(visits)[0].seconds, 90)
  assert.equal(Object.values(visits)[0].title, "Go course")
  add(visits, page, found, t + 90_000, t + 8 * 3600_000)
  assert.equal(Object.keys(visits).length, 2)
  assert.equal(Object.values(visits)[1].seconds, 90)
})
