// Thoughts typed while Orbit isn't running wait in this browser and are sent
// when it answers again. Each keeps its id, so sending twice saves it once.
import { isUnreachable, send } from "./api"
import type { Capture } from "./types"

export type Waiting = { id: string; body: string; created_at: string }

const KEY = "orbit.outbox"

export function waiting(storage: Storage = localStorage): Waiting[] {
  try {
    const list = JSON.parse(storage.getItem(KEY) ?? "[]")
    return Array.isArray(list) ? list : []
  } catch {
    return []
  }
}

function store(list: Waiting[], storage: Storage) {
  storage.setItem(KEY, JSON.stringify(list))
}

type Post = (item: Waiting) => Promise<Capture>
const post: Post = (item) => send<Capture>("POST", "/captures", { ...item, source: "web" })

/** Saves a thought. Returns null when it had to wait in this browser. */
export async function capture(body: string, storage: Storage = localStorage, deliver: Post = post): Promise<Capture | null> {
  const item = { id: crypto.randomUUID(), body, created_at: new Date().toISOString() }
  store([...waiting(storage), item], storage) // before the network, so closing the tab can't lose it
  try {
    const saved = await deliver(item)
    drop(item.id, storage)
    return saved
  } catch (e) {
    if (isUnreachable(e)) return null
    drop(item.id, storage) // refused: the caller still has the words
    throw e
  }
}

function drop(id: string, storage: Storage) {
  store(waiting(storage).filter((x) => x.id !== id), storage)
}

/** Sends everything that is waiting. Returns how many arrived. */
export async function flush(storage: Storage = localStorage, deliver: Post = post): Promise<number> {
  let sent = 0
  for (const item of waiting(storage)) {
    try {
      await deliver(item)
    } catch {
      return sent // still waiting; try again later
    }
    drop(item.id, storage)
    sent++
  }
  return sent
}
