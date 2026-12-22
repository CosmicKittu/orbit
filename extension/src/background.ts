import { api, call, load, OrbitError, save, type Context } from "./orbit.ts"
import { add, classify, type Page } from "./rules.ts"

// The page in front, and since when. It is kept in the session store because
// the browser stops this script whenever it likes.
type Current = { page: Page; since: number } | null

// Everything that changes the store waits its turn.
let queue: Promise<unknown> = Promise.resolve()
const inTurn = <T>(work: () => Promise<T>): Promise<T> => {
  const next = queue.then(work)
  queue = next.catch((e) => console.error(e))
  return next
}

async function inFront(): Promise<Page | null> {
  const window = await api.windows.getLastFocused().catch(() => null)
  if (!window?.focused || window.incognito) return null
  const [tab] = await api.tabs.query({ active: true, windowId: window.id })
  if (!tab?.url) return null
  const idle = await api.idle.queryState(120)
  if (idle === "locked" || (idle === "idle" && !tab.audible)) return null // a lecture needs no typing
  return { url: tab.url, title: tab.title ?? "" }
}

/** Counts the time since the last look, then notes what is in front now. */
async function look() {
  const now = Date.now()
  const { current } = (await api.storage.session.get("current")) as { current?: Current }
  const state = await load()
  if (current && state.token && state.context && !state.context.paused) {
    const found = classify(current.page, { sites: state.context.learning_sites, words: state.context.learning_words }, state.choices)
    if (found) {
      add(state.visits, current.page, found, current.since, now)
      await save({ visits: state.visits })
    }
  }
  const page = await inFront()
  await api.storage.session.set({ current: page && { page, since: now } })
}

const MIN_SECONDS = 30 // a shorter look isn't reading

async function sync() {
  const state = await load()
  if (!state.token) return
  const ready = Object.values(state.visits).filter((v) => v.seconds >= MIN_SECONDS && v.seconds !== state.sent[v.id])
  try {
    const events = ready.slice(0, 100).map((v) => ({ kind: "page_read", ...v }))
    const context = await call<Context>(state, "POST", "/sync", { events, captures: state.captures.slice(0, 100) })
    for (const v of ready.slice(0, 100)) state.sent[v.id] = v.seconds
    const old = new Date(Date.now() - 2 * 3600_000).toISOString()
    for (const v of Object.values(state.visits)) {
      if (v.until < old && (v.seconds < MIN_SECONDS || state.sent[v.id] === v.seconds)) {
        delete state.visits[v.id]
        delete state.sent[v.id]
      }
    }
    await save({ context, visits: state.visits, sent: state.sent, captures: state.captures.slice(100) })
  } catch (e) {
    if (e instanceof OrbitError && e.status === 401) await save({ token: "", context: null, visits: {}, sent: {} }) // disconnected in Orbit; thoughts stay
    else if (!(e instanceof OrbitError)) throw e
  }
  const left = (await load()).captures.length
  await api.action.setBadgeText({ text: left ? String(left) : "" })
}

const notice = () => void inTurn(look)
api.tabs.onActivated.addListener(notice)
api.tabs.onUpdated.addListener((_id, change) => { if (change.url || change.title || change.audible !== undefined) notice() })
api.windows.onFocusChanged.addListener(notice)
api.idle.setDetectionInterval(120)
api.idle.onStateChanged.addListener(notice)

const everyMinute = () => void api.alarms.create("sync", { periodInMinutes: 1 })
api.runtime.onInstalled.addListener(everyMinute)
api.runtime.onStartup.addListener(everyMinute)
api.alarms.onAlarm.addListener(() => void inTurn(async () => { await look(); await sync() }))

type Message =
  | { do: "sync" }
  | { do: "pair"; code: string; port: number }
  | { do: "capture"; body: string }
  | { do: "choose"; url: string; counts: boolean }
  | { do: "disconnect" }

async function handle(m: Message) {
  const state = await load()
  switch (m.do) {
    case "pair": {
      const name = navigator.userAgent.includes("Firefox/") ? "Firefox" : "Chrome or a relative"
      const { token } = await call<{ token: string }>({ port: m.port, token: "" }, "POST", "/pair", { code: m.code, name })
      await save({ token, port: m.port })
      break
    }
    case "capture":
      await save({ captures: [...state.captures, { id: crypto.randomUUID(), body: m.body, at: new Date().toISOString() }] })
      break
    case "choose":
      await look() // time until now follows the old choice
      await save({ choices: { ...state.choices, [m.url]: m.counts } })
      return
    case "disconnect":
      await call(state, "DELETE", "/device").catch(() => {})
      await save({ token: "", context: null, visits: {}, sent: {} })
      return
  }
  await sync()
}

api.runtime.onMessage.addListener((m: Message, _from, answer) => {
  inTurn(() => handle(m)).then(() => answer({}), (e: Error) => answer({ error: e.message }))
  return true
})
