export function plural(n: number, one: string, many = one + "s") {
  return `${n} ${n === 1 ? one : many}`
}

/** "45 min", "2 h", "3 h 10 min" */
export function duration(minutes: number) {
  const h = Math.floor(minutes / 60)
  const m = minutes % 60
  return [h > 0 && `${h} h`, (m > 0 || h === 0) && `${m} min`].filter(Boolean).join(" ")
}

/** "just now", "3 hours ago", "yesterday", "12 days ago" */
export function ago(iso: string, now = new Date()): string {
  const then = new Date(iso)
  const minutes = Math.floor((now.getTime() - then.getTime()) / 60_000)
  if (minutes < 2) return "just now"
  if (minutes < 60) return `${minutes} minutes ago`
  const days = daysBetween(then, now)
  if (days === 0 || minutes < 6 * 60) return `${plural(Math.floor(minutes / 60), "hour")} ago`
  if (days === 1) return "yesterday"
  if (days < 60) return `${days} days ago`
  return then.toLocaleDateString(undefined, { month: "long", year: "numeric" })
}

export function daysBetween(a: Date, b: Date) {
  const day = (d: Date) => Date.UTC(d.getFullYear(), d.getMonth(), d.getDate())
  return Math.round((day(b) - day(a)) / 86_400_000)
}

export function clock(iso: string) {
  return new Date(iso).toLocaleTimeString(undefined, { hour: "numeric", minute: "2-digit" })
}

/** A calendar date without a time, such as a deadline. */
export function dueLabel(due: string, now = new Date()): string {
  const [y, m, d] = due.split("-").map(Number)
  const date = new Date(y, m - 1, d)
  const days = daysBetween(now, date)
  if (days === 0) return "today"
  if (days === 1) return "tomorrow"
  if (days === -1) return "yesterday"
  if (days > 1 && days < 7) return date.toLocaleDateString(undefined, { weekday: "long" })
  return date.toLocaleDateString(undefined, {
    day: "numeric",
    month: "short",
    year: date.getFullYear() === now.getFullYear() ? undefined : "numeric",
  })
}

/** The day it is now, as YYYY-MM-DD. A day begins at four, so late work still counts as today. */
export const today = () => new Date(Date.now() - 4 * 3_600_000).toLocaleDateString("en-CA")

/** A recorded day, named from the day it is now. */
export const dayLabel = (date: string) => dueLabel(date, new Date(today() + "T12:00"))
