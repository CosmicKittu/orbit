import { describe, expect, it } from "vitest"

import { ApiError } from "./api"
import { ago, dueLabel } from "./format"
import { capture, flush, waiting } from "./outbox"
import type { Capture } from "./types"

function memory(): Storage {
  const m = new Map<string, string>()
  return { getItem: (k: string) => m.get(k) ?? null, setItem: (k: string, v: string) => void m.set(k, v) } as unknown as Storage
}
const stored = { id: "1", body: "", created_at: "", suggestions: [] } satisfies Capture

describe("thoughts typed while Orbit is stopped", () => {
  const down = async () => { throw new ApiError("unreachable", "down") }

  it("wait in the browser and arrive once, with the same id", async () => {
    const s = memory()
    expect(await capture("one", s, down)).toBeNull()
    expect(await capture("two", s, down)).toBeNull()
    const ids = waiting(s).map((x) => x.id)
    const got: string[] = []
    expect(await flush(s, async (x) => { got.push(x.id); return stored })).toBe(2)
    expect(got).toEqual(ids)
    expect(waiting(s)).toEqual([])
  })
  it("stay if delivery stops half way", async () => {
    const s = memory()
    for (const t of ["a", "b"]) await capture(t, s, down)
    let n = 0
    expect(await flush(s, async () => { if (n++) await down(); return stored })).toBe(1)
    expect(waiting(s).map((x) => x.body)).toEqual(["b"])
  })
  it("are not kept when Orbit refuses them", async () => {
    const s = memory()
    await expect(capture("x", s, async () => { throw new ApiError("invalid", "no") })).rejects.toThrow("no")
    expect(waiting(s)).toEqual([])
  })
})

describe("dates", () => {
  const now = new Date(2026, 11, 22, 9, 0)
  it.each([["2026-12-22", "today"], ["2026-12-23", "tomorrow"], ["2026-12-21", "yesterday"]])("%s is %s", (d, want) => expect(dueLabel(d, now)).toBe(want))
  it("counts calendar days, not 24-hour blocks", () => {
    expect(ago(new Date(2026, 11, 21, 22, 0).toISOString(), now)).toBe("yesterday")
    expect(ago(new Date(2026, 11, 22, 8, 30).toISOString(), now)).toBe("30 minutes ago")
    expect(ago(new Date(2026, 11, 20, 23, 59).toISOString(), now)).toBe("2 days ago")
  })
})
