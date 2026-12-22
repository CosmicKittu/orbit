// What counts as learning, and how time on it is added up. Nothing here
// touches the browser, so it can be tested on its own.

export type Rules = { sites: string[]; words: string[] }
export type Page = { url: string; title: string }
export type Visit = { id: string; at: string; until: string; title: string; url: string; seconds: number; marked: boolean }

/** The address without anything that may be personal: login, search, fragment. */
export function clean(raw: string): string | null {
  let u: URL
  try {
    u = new URL(raw)
  } catch {
    return null
  }
  if (u.protocol !== "https:" && u.protocol !== "http:") return null
  const video = u.hostname.endsWith("youtube.com") ? u.searchParams.get("v") : null
  return `${u.protocol}//${u.host}${u.pathname}${video ? `?v=${encodeURIComponent(video)}` : ""}`
}

function onList(url: string, sites: string[]) {
  const u = new URL(url)
  return sites.some((site) => {
    const cut = site.indexOf("/")
    const domain = cut < 0 ? site : site.slice(0, cut)
    const path = cut < 0 ? "/" : site.slice(cut)
    return (u.hostname === domain || u.hostname.endsWith("." + domain)) && u.pathname.startsWith(path)
  })
}

/** null when the page doesn't count, otherwise how it was recognised. */
export function classify(page: Page, rules: Rules, choices: Record<string, boolean>): { url: string; marked: boolean } | null {
  const url = clean(page.url)
  if (!url) return null
  if (url in choices) return choices[url] ? { url, marked: true } : null
  const u = new URL(url)
  if (onList(url, rules.sites)) return { url, marked: false }
  const title = page.title.toLowerCase()
  if (u.hostname.endsWith("youtube.com") && u.pathname === "/watch" && rules.words.some((w) => title.includes(w))) return { url, marked: true }
  return null
}

// The timer runs every minute, so a longer gap means that the computer slept.
export const MAX_STEP = 90

/** Adds time to the page's row for this hour, and returns that row. */
export function add(visits: Record<string, Visit>, page: Page, found: { url: string; marked: boolean }, from: number, to: number) {
  const seconds = Math.min(MAX_STEP, Math.round((to - from) / 1000))
  if (seconds <= 0) return
  const start = to - seconds * 1000
  const id = `${new Date(start).toISOString().slice(0, 13)}|${found.url}`.slice(0, 200)
  const v = (visits[id] ??= { id, at: new Date(start).toISOString(), until: "", title: "", url: found.url, seconds: 0, marked: found.marked })
  v.seconds += seconds
  v.until = new Date(to).toISOString()
  v.title = page.title.replace(/^\(\d+\) /, "").replace(/ - YouTube$/, "") || found.url
  return v
}
