"use client"

import Link from "next/link"

import { Empty, LoadError, Page, Section, Skeleton } from "@/components/page"
import { useApi } from "@/lib/api"
import { ago, duration, plural } from "@/lib/format"
import type { Counts, Learning, Skill } from "@/lib/types"

export function LearningView() {
  const { data, error } = useApi<Learning>("/learning")
  const nothing = data && !data.languages.length && !data.topics.length && !data.sources.length && !data.want.length
  return (
    <Page title="Learning" intro="What you have practised, from your own records. These are counts, not grades." narrow>
      <LoadError error={error} />
      {!data && !error && <Skeleton className="h-60" />}
      {nothing && <Empty>Languages appear from your repositories, topics from the LeetCode problems you solve, and reading from the browser extension.</Empty>}
      {data && !nothing && (
        <div className="space-y-14">
          {data.want.length > 0 && (
            <Section title="You wanted to learn" aside={<Link href="/ideas/" className="underline-offset-4 hover:underline">All ideas</Link>}>
              <ul className="space-y-1.5">{data.want.slice(0, 5).map((i) => <li key={i.id} className="break-words">{i.title}</li>)}</ul>
            </Section>
          )}
          <Skills title="Languages" list={data.languages} count={(k) => (k.count > 0 ? plural(k.count, "commit") : "")} />
          <Skills title="Algorithms" list={data.topics} count={(k) => `${plural(k.count, "problem")}${k.due > 0 ? `, ${k.due} worth another look` : ""}`} />
          <Skills title="Reading and watching" list={data.sources} count={(k) => duration(k.count)} />
          <Trends weeks={data.weeks} />
        </div>
      )}
    </Page>
  )
}

function Skills({ title, list, count }: { title: string; list: Skill[]; count: (k: Skill) => string }) {
  if (list.length === 0) return null
  return (
    <Section title={title}>
      <ul className="divide-y border-y">
        {list.map((k) => (
          <li key={k.name} className="py-3">
            <div className="flex flex-wrap items-baseline justify-between gap-x-4">
              <p className="font-medium">{k.name}</p>
              <p className="text-sm text-muted-foreground">{[count(k), k.last_at && ago(k.last_at)].filter(Boolean).join(", ")}</p>
            </div>
            {k.projects.length > 0 && <p className="text-muted-foreground">In {k.projects.slice(0, 5).map((p, i) => <span key={p.id}>{i > 0 && ", "}<Link href={`/project/?id=${p.id}`} className="underline decoration-input underline-offset-4 hover:decoration-current">{p.name}</Link></span>)}</p>}
            {k.examples.length > 0 && <p className="break-words text-muted-foreground">{k.examples.map((e, i) => <span key={e.url}>{i > 0 && ", "}<a href={e.url} target="_blank" rel="noreferrer" className="underline decoration-input underline-offset-4 hover:decoration-current">{e.title}</a></span>)}</p>}
          </li>
        ))}
      </ul>
    </Section>
  )
}

const measures: { key: keyof Counts; label: string; text: (n: number) => string }[] = [
  { key: "focus_minutes", label: "Focus", text: duration },
  { key: "problems", label: "Problems solved", text: (n) => plural(n, "problem") },
  { key: "tasks", label: "Tasks finished", text: (n) => plural(n, "task") },
  { key: "learning_minutes", label: "Reading and watching", text: duration },
  { key: "commits", label: "Commits", text: (n) => plural(n, "commit") },
]

const week = (from: string) => new Date(from + "T12:00").toLocaleDateString(undefined, { day: "numeric", month: "short" })

/** One small chart for each measure, since they have different units. */
function Trends({ weeks }: { weeks: Learning["weeks"] }) {
  const shown = measures.filter((m) => weeks.some((w) => w.counts[m.key] > 0))
  if (shown.length === 0) return null
  return (
    <Section title="The last 12 weeks" aside="Quiet weeks are part of it">
      <div className="space-y-6">
        {shown.map((m) => {
          const most = Math.max(...weeks.map((w) => w.counts[m.key]))
          const total = weeks.reduce((n, w) => n + w.counts[m.key], 0)
          return (
            <figure key={m.key}>
              <figcaption className="mb-1.5 flex justify-between gap-4 text-sm"><span>{m.label}</span><span className="text-muted-foreground">{m.text(total)} in all</span></figcaption>
              <div className="flex h-14 border-b" aria-hidden>
                {weeks.map((w) => {
                  const n = w.counts[m.key]
                  return (
                    <div key={w.from} className="group relative flex h-full flex-1 items-end px-px">
                      {n > 0 && <div className="mx-auto w-full max-w-6 rounded-t bg-primary/70 group-hover:bg-primary" style={{ height: `${Math.max(6, (n / most) * 100)}%` }} />}
                      <div className="pointer-events-none absolute bottom-full left-1/2 z-10 mb-1 hidden -translate-x-1/2 rounded-md border bg-popover px-2 py-1 text-xs whitespace-nowrap group-hover:block">{m.text(n)}, week of {week(w.from)}</div>
                    </div>
                  )
                })}
              </div>
            </figure>
          )
        })}
        <div className="flex justify-between text-xs text-muted-foreground" aria-hidden><span>Week of {week(weeks[0].from)}</span><span>This week</span></div>
      </div>
      <details className="mt-4 text-sm">
        <summary className="w-fit cursor-pointer text-muted-foreground hover:text-foreground">Show as a table</summary>
        <div className="mt-3 overflow-x-auto" tabIndex={0} role="region" aria-label="The last 12 weeks as a table">
          <table className="w-full text-left tabular-nums">
            <thead><tr className="text-muted-foreground"><th className="py-1 pr-4 font-normal">Week of</th>{shown.map((m) => <th key={m.key} className="py-1 pr-4 font-normal">{m.label}</th>)}</tr></thead>
            <tbody>{weeks.toReversed().map((w) => <tr key={w.from} className="border-t"><th className="py-1 pr-4 font-normal whitespace-nowrap">{week(w.from)}</th>{shown.map((m) => <td key={m.key} className="py-1 pr-4">{m.key.endsWith("minutes") ? duration(w.counts[m.key]) : w.counts[m.key]}</td>)}</tr>)}</tbody>
          </table>
        </div>
      </details>
    </Section>
  )
}
