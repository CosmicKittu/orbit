"use client"

import { useMemo, useState } from "react"
import Link from "next/link"
import { ExternalLinkIcon } from "lucide-react"
import { toast } from "sonner"

import { Empty, LoadError, Page, Section, Skeleton } from "@/components/page"
import { startProblem, WeekDots } from "@/components/practice-line"
import { EditableText } from "@/components/project-view"
import { MoreButton } from "@/components/shell"
import { Button } from "@/components/ui/button"
import { DropdownMenuItem } from "@/components/ui/dropdown-menu"
import { Input } from "@/components/ui/input"
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select"
import { send, useApi } from "@/lib/api"
import { ago, dueLabel, plural } from "@/lib/format"
import type { PracticeSummary, Problem, Status } from "@/lib/types"

const fail = (e: Error) => { toast.error(e.message) }
const url = (slug: string) => `https://leetcode.com/problems/${slug}/`

export function PracticeView() {
  const { data, error } = useApi<PracticeSummary>("/practice")
  const { data: status } = useApi<Status>("/status")
  return (
    <Page
      title="LeetCode"
      intro={data && <span className="flex flex-wrap items-center gap-3"><WeekDots done={data.this_week} planned={data.per_week} /> {data.this_week >= data.per_week ? "Your plan for this week is done." : `${data.this_week} of ${data.per_week} problems this week`}</span>}
      narrow
    >
      <LoadError error={error} />
      {!data && !error && <Skeleton className="h-60" />}
      {data && (
        <div className="space-y-12">
          <Next data={data} />
          {data.due.length > 0 && (
            <Section title="Worth another look" aside={data.due_total > data.due.length ? `${data.due_total - data.due.length} more can wait` : undefined}>
              <p className="-mt-2 mb-3 text-sm text-muted-foreground">Solving it again just before you&apos;d forget is what makes it stay.</p>
              <ul className="divide-y border-y">{data.due.map((p) => <Row key={p.id} p={p} due />)}</ul>
            </Section>
          )}
          <AddSolved />
          <Stuck />
          <Solved list={data.problems} />
          {status && !status.integrations.leetcode.enabled && (
            <p className="text-muted-foreground"><Link href="/integrations/" className="text-foreground underline underline-offset-4">Add your LeetCode username</Link> and solved problems arrive here by themselves.</p>
          )}
        </div>
      )}
    </Page>
  )
}

function Next({ data }: { data: PracticeSummary }) {
  const n = data.next
  if (!n) return <Empty>You&apos;ve been through all {data.path_total} problems on this path. Reviews will keep them fresh.</Empty>
  const minutes = { easy: 20, medium: 35, hard: 45, "": 25 }[n.difficulty]
  return (
    <section aria-label="Next problem">
      <p className="text-3xl font-medium tracking-tight text-balance">{n.title}</p>
      <p className="mt-2 text-muted-foreground"><span className="capitalize">{n.difficulty}</span>, {n.topic.toLowerCase()}, <span className="text-time">about {minutes} minutes</span></p>
      <div className="mt-5 flex flex-wrap gap-2">
        <Button size="lg" onClick={() => startProblem(n.slug, minutes)}>Start <ExternalLinkIcon /></Button>
        <Button size="lg" variant="secondary" onClick={() => startProblem(n.slug, 2, `Read ${n.title} and say it back in your own words.`)}>Only read it, 2 minutes</Button>
      </div>
      <p className="mt-4 text-sm text-muted-foreground">Next on a path of {data.path_total} common problems, easiest first. You&apos;ve worked on {data.path_done}.</p>
    </section>
  )
}

function Row({ p, due }: { p: Problem; due?: boolean }) {
  const [notes, setNotes] = useState(false)
  const record = (result: string, said: string) => send("POST", "/practice/attempts", { problem: p.slug, result }).then(() => { toast(said) }).catch(fail)
  const patch = (body: object) => send("PATCH", `/practice/problems/${p.slug}`, body).catch(fail)
  return (
    <li className="py-3">
      <div className="flex flex-wrap items-center gap-x-3 gap-y-2">
        <div className="min-w-0 flex-1 basis-52">
          <a href={url(p.slug)} target="_blank" rel="noreferrer" className="underline-offset-4 hover:underline">{p.title}</a>
          <p className="text-sm text-muted-foreground">
            {[p.difficulty, p.topics.slice(0, 2).join(", ").toLowerCase(), p.last_tried_at && ago(p.last_tried_at), !due && p.review_on && `again ${dueLabel(p.review_on)}`].filter(Boolean).join(", ")}
          </p>
        </div>
        {due && <Button size="sm" variant="secondary" onClick={() => startProblem(p.slug, 15)}>Start</Button>}
        <MoreButton label={`More for ${p.title}`}>
          <DropdownMenuItem onSelect={() => void record("solved", "Saved. The next look is further away now.")}>I solved it</DropdownMenuItem>
          <DropdownMenuItem onSelect={() => void record("struggled", "Saved. It comes back after the same gap.")}>I solved it with hints</DropdownMenuItem>
          <DropdownMenuItem onSelect={() => void record("failed", "Saved. It comes back tomorrow, while it's fresh.")}>I read the answer</DropdownMenuItem>
          <DropdownMenuItem onSelect={() => setNotes(true)}>Write a note</DropdownMenuItem>
          {p.review_on && <DropdownMenuItem onSelect={() => void patch({ review_on: "" })}>Stop reviewing it</DropdownMenuItem>}
          <DropdownMenuItem variant="destructive" onSelect={() => void send("DELETE", `/practice/problems/${p.slug}`).catch(fail)}>Delete</DropdownMenuItem>
        </MoreButton>
      </div>
      {(p.notes || notes) && <div className="mt-1 text-sm text-muted-foreground"><EditableText value={p.notes} label="Note" placeholder="The idea in one line" onSave={(v) => patch({ notes: v })} multiline /></div>}
    </li>
  )
}

function AddSolved() {
  const [problem, setProblem] = useState("")
  const [result, setResult] = useState("solved")
  async function save(e: React.FormEvent) {
    e.preventDefault()
    try {
      const p = await send<Problem>("POST", "/practice/attempts", { problem, result })
      setProblem("")
      toast(p.review_on ? `Saved. ${p.title} comes back ${dueLabel(p.review_on)}.` : "Saved.")
    } catch (err) {
      fail(err as Error)
    }
  }
  return (
    <Section title="Worked on something else?">
      <form onSubmit={save} className="flex flex-wrap gap-2">
        <Input value={problem} onChange={(e) => setProblem(e.target.value)} placeholder="Problem name or link" aria-label="Problem name or link" className="min-w-48 flex-1" />
        <Select value={result} onValueChange={setResult}>
          <SelectTrigger aria-label="How it went" className="w-44"><SelectValue /></SelectTrigger>
          <SelectContent>
            <SelectItem value="solved">Solved it</SelectItem>
            <SelectItem value="struggled">Solved it with hints</SelectItem>
            <SelectItem value="failed">Read the answer</SelectItem>
          </SelectContent>
        </Select>
        <Button type="submit" variant="secondary" disabled={!problem.trim()}>Save</Button>
      </form>
    </Section>
  )
}

function Stuck() {
  return (
    <details className="group rounded-lg border px-5 py-3.5">
      <summary className="cursor-pointer font-medium">Stuck on a problem?</summary>
      <ol className="mt-3 max-w-prose list-decimal space-y-1.5 pl-5 text-muted-foreground marker:text-primary">
        <li>Say the problem in your own words, then solve one small example by hand.</li>
        <li>Write the slow, obvious solution first. It counts.</li>
        <li>Ask what work you repeat. A map, a pointer or sorting often removes it.</li>
        <li>After 20 to 25 minutes, open one hint, not the whole answer.</li>
        <li>If you read the answer, close it and write it from memory. Orbit brings the problem back tomorrow.</li>
      </ol>
    </details>
  )
}

function Solved({ list }: { list: Problem[] }) {
  const [q, setQ] = useState("")
  const [all, setAll] = useState(false)
  const found = useMemo(() => list.filter((p) => `${p.title} ${p.topics.join(" ")} ${p.difficulty}`.toLowerCase().includes(q.trim().toLowerCase())), [list, q])
  if (list.length === 0) return null
  const shown = all || q ? found : found.slice(0, 6)
  return (
    <Section title="Your problems" aside={plural(list.length, "problem")}>
      {list.length > 6 && <Input value={q} onChange={(e) => setQ(e.target.value)} placeholder="Search by name or topic" aria-label="Search your problems" className="mb-2" />}
      <ul className="divide-y">{shown.map((p) => <Row key={p.id} p={p} />)}</ul>
      {found.length === 0 && <p className="py-3 text-muted-foreground">Nothing matches &ldquo;{q}&rdquo;.</p>}
      {!q && !all && found.length > 6 && <Button variant="ghost" className="mt-2 text-muted-foreground" onClick={() => setAll(true)}>Show {found.length - 6} more</Button>}
    </Section>
  )
}
