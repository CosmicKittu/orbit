"use client"

import { useDeferredValue, useState } from "react"
import Link from "next/link"
import { ChevronLeftIcon, ChevronRightIcon } from "lucide-react"

import { MomentRow, summary } from "@/components/home"
import { Empty, LoadError, Page, Section, Skeleton } from "@/components/page"
import { Button } from "@/components/ui/button"
import { Input } from "@/components/ui/input"
import { useApi } from "@/lib/api"
import { ago, clock, dueLabel, duration, plural } from "@/lib/format"
import type { Day, Hit, PhoneDay, WorkSession } from "@/lib/types"

const kinds = [
  { value: "", label: "Everything" },
  { value: "commit,file,github", label: "Code" },
  { value: "task,milestone", label: "Tasks" },
  { value: "thought,idea", label: "Thoughts" },
  { value: "problem,page", label: "Learning" },
  { value: "focus", label: "Focus" },
  { value: "decision,journal", label: "Journal" },
]

export function TimelineView() {
  const [q, setQ] = useState("")
  const [kind, setKind] = useState("")
  const text = useDeferredValue(q.trim())
  return (
    <Page title="Timeline" intro="Everything Orbit has seen or you have written down." narrow>
      <Input type="search" value={q} onChange={(e) => setQ(e.target.value)} placeholder="Search your history" aria-label="Search your history" className="h-11 text-base" />
      <div role="group" aria-label="Show only" className="mt-3 mb-10 flex flex-wrap gap-1">
        {kinds.map((k) => (
          <Button key={k.label} size="sm" variant={kind === k.value ? "secondary" : "ghost"} aria-pressed={kind === k.value} className={kind === k.value ? "" : "text-muted-foreground"} onClick={() => setKind(k.value)}>{k.label}</Button>
        ))}
      </div>
      {text || kind ? <Results q={text} kind={kind} /> : <DayView />}
    </Page>
  )
}

function Results({ q, kind }: { q: string; kind: string }) {
  const { data, error } = useApi<Hit[]>(`/search?q=${encodeURIComponent(q)}&kind=${kind}`)
  if (!data) return error ? <LoadError error={error} /> : <Skeleton className="h-40" />
  if (data.length === 0) return <p className="text-muted-foreground">Nothing matches. Try one word, or part of one.</p>
  return (
    <ul className="space-y-4" aria-label="Found">
      {data.map((h) => (
        <li key={h.kind + h.ref}>
          <HitLink hit={h} />
          <p className="text-sm text-muted-foreground">{[hitName(h.kind), h.project_name, ago(h.at)].filter(Boolean).join(", ")}</p>
        </li>
      ))}
    </ul>
  )
}

const names: Record<string, string> = {
  project: "Project", milestone: "Milestone", task: "Task", idea: "Idea", thought: "Your words", commit: "Commit", file: "Edited file", page: "Read", github: "GitHub",
  event: "Calendar", problem: "LeetCode", focus: "Focus session", decision: "Decision", journal: "Journal",
}

export const hitName = (kind: string) => names[kind] ?? kind

export function hitHref(h: Pick<Hit, "kind" | "project_id">) {
  if (h.project_id) return `/project/?id=${h.project_id}`
  return { task: "/tasks/", idea: "/ideas/", thought: "/ideas/", problem: "/practice/", decision: "/journal/", journal: "/journal/" }[h.kind]
}

function HitLink({ hit }: { hit: Hit }) {
  const href = hitHref(hit)
  const title = <span className="line-clamp-2 break-words">{hit.title}</span>
  return href ? <Link href={href} className="underline-offset-4 hover:underline">{title}</Link> : title
}

function shift(date: string, days: number) {
  const [y, m, d] = date.split("-").map(Number)
  return new Date(y, m - 1, d + days, 12).toLocaleDateString("en-CA")
}

function DayView() {
  const today = new Date().toLocaleDateString("en-CA")
  const [date, setDate] = useState(today)
  const { data, error } = useApi<Day>(`/timeline?date=${date}`)
  const label = dueLabel(date)
  const done = data ? summary(data.counts) : ""
  return (
    <>
      <div className="mb-8 flex items-center gap-1">
        <Button variant="ghost" size="icon-sm" aria-label="The day before" onClick={() => setDate(shift(date, -1))}><ChevronLeftIcon /></Button>
        <h2 className="min-w-28 text-center text-lg font-medium" aria-live="polite">{label[0].toUpperCase() + label.slice(1)}</h2>
        <Button variant="ghost" size="icon-sm" aria-label="The day after" disabled={date >= today} onClick={() => setDate(shift(date, 1))}><ChevronRightIcon /></Button>
        {date !== today && <Button variant="ghost" size="sm" className="ml-2 text-muted-foreground" onClick={() => setDate(today)}>Back to today</Button>}
      </div>
      <LoadError error={error} />
      {!data ? !error && <Skeleton className="h-40" /> : data.moments.length === 0 && data.apps.length === 0 && !data.phone ? (
        <Empty>Nothing is recorded for this day. Commits, focus sessions, solved problems and finished tasks show up here on their own.</Empty>
      ) : (
        <div className="space-y-12">
          {done && <p>{done}</p>}
          {data.sessions.length > 0 && (
            <Section title="Working sessions">
              <ul className="space-y-7">{data.sessions.map((s) => <SessionRow key={s.project_id + s.from} s={s} />)}</ul>
            </Section>
          )}
          {data.apps.length > 0 && (
            <Section title="Time in apps" aside="Only while you were at the computer">
              <dl className="grid gap-x-10 gap-y-1.5 sm:grid-cols-2">
                {data.apps.slice(0, 10).map((a) => <div key={a.app + a.category} className="flex justify-between gap-4"><dt className="truncate">{a.app}</dt><dd className="shrink-0 text-muted-foreground tabular-nums">{duration(a.minutes)}</dd></div>)}
              </dl>
            </Section>
          )}
          {data.phone && <PhoneTime p={data.phone} />}
          {data.moments.length > 0 && <Section title="Moments"><ul className="space-y-3.5">{data.moments.map((m, i) => <MomentRow key={i} m={m} when={clock(m.at)} />)}</ul></Section>}
        </div>
      )}
    </>
  )
}

function PhoneTime({ p }: { p: PhoneDay }) {
  const facts = [
    `${duration(p.minutes)} on the phone`,
    p.distracting_minutes > 0 && `${duration(p.distracting_minutes)} of it in apps you chose to watch`,
    `${plural(p.pickups, "pickup")}`,
    p.went_back + p.opened > 0 && `${plural(p.went_back + p.opened, "pause")} shown, and you went back after ${p.went_back}`,
  ].filter(Boolean)
  return (
    <Section title="Phone">
      <p>{facts.join(", ")}.</p>
      {p.apps.length > 0 && (
        <dl className="mt-3 grid gap-x-10 gap-y-1.5 sm:grid-cols-2">
          {p.apps.slice(0, 6).map((a) => <div key={a.app} className="flex justify-between gap-4"><dt className="truncate">{a.app}</dt><dd className="shrink-0 text-muted-foreground tabular-nums">{duration(a.minutes)}</dd></div>)}
        </dl>
      )}
    </Section>
  )
}

function SessionRow({ s }: { s: WorkSession }) {
  const facts = [
    s.minutes > 0 && `${duration(s.minutes)} in ${s.apps.slice(0, 3).join(", ")}`,
    s.focus_minutes > 0 && `${duration(s.focus_minutes)} of focus`,
    s.files > 0 && plural(s.files, "file") + " edited",
    s.pages.length > 0 && `read ${s.pages.slice(0, 2).join(", ")}${s.pages.length > 2 ? ` and ${s.pages.length - 2} more` : ""}`,
  ].filter(Boolean)
  const from = clock(s.from)
  const to = clock(s.to)
  return (
    <li className="border-l-2 border-primary/60 pl-4">
      <p><Link href={`/project/?id=${s.project_id}`} className="font-medium underline-offset-4 hover:underline">{s.project}</Link> <span className="text-sm text-muted-foreground">{from === to ? from : `${from} to ${to}`}</span></p>
      {facts.length > 0 && <p className="text-muted-foreground">{facts.join("; ")}</p>}
      {s.commits.length > 0 && <ul className="mt-1.5">{s.commits.map((c, i) => <li key={i} className="break-words">{c}</li>)}</ul>}
    </li>
  )
}
