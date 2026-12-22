import { api, call, load, type Context, type State } from "./orbit.ts"
import { classify, clean } from "./rules.ts"

const main = document.getElementById("main")!

/** Text is always set as text, because titles come from anywhere. */
function el<K extends keyof HTMLElementTagNameMap>(tag: K, props: object = {}, ...children: (Node | string | null)[]) {
  const e = Object.assign(document.createElement(tag), props)
  e.append(...children.filter((c) => c !== null))
  return e as HTMLElementTagNameMap[K]
}

const ask = async (m: object) => {
  const { error } = (await api.runtime.sendMessage(m)) as { error?: string }
  if (error) throw new Error(error)
}

function connect(state: State) {
  const code = el("input", { id: "code", autocomplete: "off", spellcheck: false, maxLength: 9, placeholder: "ABCD-EFGH" })
  const port = el("input", { type: "number", value: String(state.port), min: "1", max: "65535" })
  const problem = el("p", { className: "problem" })
  problem.setAttribute("role", "alert")
  const form = el("form", {}, el("label", {}, "Code", code), el("details", {}, el("summary", {}, "Orbit uses another port"), el("label", {}, "Port", port)), problem, el("button", { className: "main" }, "Connect"))
  form.onsubmit = async (e) => {
    e.preventDefault()
    problem.textContent = ""
    try {
      await api.permissions.request({ origins: ["http://127.0.0.1/*"] }) // Firefox asks for this; Chrome already gave it
      await ask({ do: "pair", code: code.value, port: Number(port.value) })
      await draw()
    } catch (err) {
      problem.textContent = (err as Error).message
    }
  }
  main.replaceChildren(el("h1", {}, "Connect to Orbit"), el("p", {}, "In Orbit, open Integrations, choose “Connect a browser”, and type the code here."), form)
  code.focus()
}

function doing(c: Context | null) {
  if (c?.focus) return [el("p", { className: "soft" }, "You are focusing on"), el("h1", {}, c.focus.goal || c.focus.title)]
  if (c?.action) return [el("p", { className: "soft" }, "Do this next"), el("h1", {}, c.action.title), c.action.small_step ? el("p", {}, `Start with: ${c.action.small_step}`) : null]
  return [el("h1", {}, "What's on your mind?")]
}

async function pageRow(state: State) {
  const [tab] = await api.tabs.query({ active: true, currentWindow: true })
  const url = tab?.url && clean(tab.url)
  if (!url || tab.incognito || !state.context) return null
  const counts = classify({ url: tab.url!, title: tab.title ?? "" }, { sites: state.context.learning_sites, words: state.context.learning_words }, state.choices) !== null
  const change = el("button", {}, counts ? "Don't count it" : "Count it")
  change.onclick = async () => {
    await ask({ do: "choose", url, counts: !counts })
    await draw()
  }
  return el("div", { className: "row" }, el("p", {}, counts ? "This page counts as learning." : "This page isn't recorded."), change)
}

async function draw() {
  const state = await load()
  if (!state.token) return connect(state)
  const text = el("textarea", { placeholder: "Messy is fine." })
  const note = el("p", { className: "soft" })
  note.setAttribute("role", "status")
  const form = el("form", {}, el("label", {}, "A thought to keep", text), el("button", { className: "main" }, "Save"), note)
  const keep = async (e: Event) => {
    e.preventDefault()
    if (!text.value.trim()) return
    await ask({ do: "capture", body: text.value })
    text.value = ""
    note.textContent = (await load()).captures.length ? "Kept here. It goes to Orbit when Orbit runs again." : "Saved. You can let go of it now."
  }
  form.onsubmit = keep
  text.onkeydown = (e) => { if (e.key === "Enter" && !e.shiftKey && !e.isComposing) void keep(e) }

  const open = el("button", { className: "quiet" }, "Open Orbit")
  open.onclick = () => void api.tabs.create({ url: `http://127.0.0.1:${state.port}/` })
  const leave = el("button", { className: "quiet" }, "Disconnect")
  leave.onclick = async () => { await ask({ do: "disconnect" }); await draw() }

  const live = await call<Context>(state, "GET", "/context").catch(() => null)
  const row = await pageRow(state)
  const stale = live ? null : el("p", { className: "problem" }, "Orbit isn't running. Thoughts are kept here until it is.")
  main.replaceChildren(...[...doing(live ?? state.context), stale, form, live?.paused ? el("p", { className: "soft" }, "Tracking is paused.") : null, row, el("div", { className: "row" }, open, leave)].filter((x) => x !== null))
  text.focus()
}

void draw()
