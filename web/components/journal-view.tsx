"use client"

import { useState } from "react"
import { ChevronLeftIcon, ChevronRightIcon, CopyIcon } from "lucide-react"
import { toast } from "sonner"

import { AIButton } from "@/components/ai"
import { summary } from "@/components/home"
import { Empty, LoadError, Page, Skeleton } from "@/components/page"
import { ProjectSelect } from "@/components/project-select"
import { EditableText } from "@/components/project-view"
import { MoreButton } from "@/components/shell"
import { Field } from "@/components/task-row"
import { Button } from "@/components/ui/button"
import { Dialog, DialogContent, DialogFooter, DialogHeader, DialogTitle } from "@/components/ui/dialog"
import { DropdownMenuItem } from "@/components/ui/dropdown-menu"
import { Input } from "@/components/ui/input"
import { Textarea } from "@/components/ui/textarea"
import { send, useApi } from "@/lib/api"
import { ago, dueLabel } from "@/lib/format"
import type { Changelog, Decision, JournalEntry } from "@/lib/types"

const tabs = ["Days", "Week", "Decisions"] as const
const fail = (e: Error) => { toast.error(e.message) }

export function JournalView() {
  const [tab, setTab] = useState<(typeof tabs)[number]>("Days")
  return (
    <Page title="Journal" intro="Orbit writes down what happened. You can add what it meant." narrow>
      <div role="group" aria-label="Show" className="mb-10 flex gap-1">
        {tabs.map((t) => <Button key={t} size="sm" variant={t === tab ? "secondary" : "ghost"} aria-pressed={t === tab} className={t === tab ? "" : "text-muted-foreground"} onClick={() => setTab(t)}>{t}</Button>)}
      </div>
      {tab === "Days" && <Days />}
      {tab === "Week" && <Week />}
      {tab === "Decisions" && <Decisions />}
    </Page>
  )
}

function Lines({ title, items }: { title: string; items: string[] }) {
  if (items.length === 0) return null
  return (
    <div>
      <h3 className="text-sm text-muted-foreground">{title}</h3>
      <ul>{items.map((x) => <li key={x} className="break-words">{x}</li>)}</ul>
    </div>
  )
}

function Days() {
  const { data, error } = useApi<JournalEntry[]>("/journal")
  if (!data) return error ? <LoadError error={error} /> : <Skeleton className="h-60" />
  if (data.length === 0) return <Empty>The first entry appears once Orbit has seen you do something: a commit, a focus session, a solved problem or a finished task.</Empty>
  return <ul className="space-y-14">{data.map((j) => <DayEntry key={j.day} entry={j} />)}</ul>
}

function DayEntry({ entry }: { entry: JournalEntry }) {
  const f = entry.facts
  const label = dueLabel(entry.day)
  const date = new Date(entry.day + "T12:00:00").toLocaleDateString(undefined, { weekday: "long", day: "numeric", month: "long" })
  const total = summary(f.counts)
  const patch = (body: object) => send("PATCH", `/journal/${entry.day}`, body).catch(fail)
  return (
    <li>
      <h2 className="text-lg font-medium">{label === "today" ? "Today so far" : label === "yesterday" ? "Yesterday" : date}</h2>
      {total && <p className="text-muted-foreground">{total}</p>}
      <div className="mt-4 space-y-4">
        <Lines title="Worked on" items={f.worked_on} />
        <Lines title="Finished" items={f.finished} />
        <Lines title="Learned from" items={f.learned} />
        <Lines title="Put down for later" items={f.unfinished} />
        <Lines title="Orbit noticed" items={f.noticed} />
        <Lines title="Could be next" items={f.next} />
        <div>
          <h3 className="text-sm text-muted-foreground">In your words</h3>
          <EditableText value={entry.note} label={`Your note for ${date}`} placeholder="How was it? One line is plenty." multiline onSave={(note) => patch({ note })} />
        </div>
        {entry.reflection ? (
          <div className="border-l-2 border-input pl-4">
            <h3 className="text-sm text-muted-foreground">An AI&apos;s reading of these facts, not a fact itself ({entry.reflection_by})</h3>
            <p className="mt-1 whitespace-pre-line">{entry.reflection}</p>
            <Button size="sm" variant="ghost" className="mt-1 -ml-3 text-muted-foreground" onClick={() => void patch({ reflection: "" })}>Remove</Button>
          </div>
        ) : <div className="-ml-3"><AIButton job="reflect" id={entry.day} onResult={() => {}}>What might this day show?</AIButton></div>}
      </div>
    </li>
  )
}

const parts: { key: keyof Changelog; title: string }[] = [
  { key: "shipped", title: "Shipped" }, { key: "learned", title: "Learned" }, { key: "fixed", title: "Fixed" }, { key: "started", title: "Started" },
  { key: "continued", title: "Continued" }, { key: "parked", title: "Parked" }, { key: "next", title: "Next" },
]

function day(date: string, days = 0) {
  const [y, m, d] = date.split("-").map(Number)
  return new Date(y, m - 1, d + days, 12)
}

function Week() {
  const today = new Date().toLocaleDateString("en-CA")
  const [date, setDate] = useState(today)
  const { data, error } = useApi<Changelog>(`/changelog?date=${date}`)
  if (!data) return error ? <LoadError error={error} /> : <Skeleton className="h-60" />
  const short = (d: Date) => d.toLocaleDateString(undefined, { day: "numeric", month: "short" })
  const title = `${short(day(data.from))} to ${short(day(data.to))}`
  const current = data.to >= today
  const filled = parts.filter((p) => (data[p.key] as string[]).length > 0 && (current || p.key !== "next"))
  const move = (n: number) => setDate(day(data.from, n).toLocaleDateString("en-CA"))
  const markdown = [`# ${title}`, ...filled.map((p) => `## ${p.title}\n\n${(data[p.key] as string[]).map((x) => `- ${x}`).join("\n")}`)].join("\n\n")
  return (
    <>
      <div className="mb-8 flex items-center gap-1">
        <Button variant="ghost" size="icon-sm" aria-label="The week before" onClick={() => move(-7)}><ChevronLeftIcon /></Button>
        <h2 className="min-w-40 text-center text-lg font-medium">{title}</h2>
        <Button variant="ghost" size="icon-sm" aria-label="The week after" disabled={current} onClick={() => move(7)}><ChevronRightIcon /></Button>
        {filled.length > 0 && <Button variant="ghost" size="sm" className="ml-auto text-muted-foreground" onClick={() => void navigator.clipboard.writeText(markdown).then(() => toast("Copied as Markdown."), () => toast.error("The browser didn't allow copying."))}><CopyIcon /> Copy</Button>}
      </div>
      {filled.length === 0 ? <Empty>Nothing is recorded for this week.</Empty> : (
        <div className="space-y-6">
          {filled.map((p) => <section key={p.key}><h3 className="font-medium">{p.title}</h3><ul className="mt-1 list-disc space-y-0.5 pl-5 marker:text-primary">{(data[p.key] as string[]).map((x) => <li key={x} className="break-words">{x}</li>)}</ul></section>)}
        </div>
      )}
    </>
  )
}

function Decisions() {
  const { data, error } = useApi<Decision[]>("/decisions")
  const [editing, setEditing] = useState<Partial<Decision> | null>(null)
  return (
    <>
      <LoadError error={error} />
      {data?.length === 0 ? (
        <Empty action={<Button onClick={() => setEditing({})}>Write down a decision</Button>}>When you choose something, such as a framework or which project to drop, write one line about why. Later you won&apos;t have to work it out again.</Empty>
      ) : <Button variant="secondary" className="mb-6" onClick={() => setEditing({})}>Write down a decision</Button>}
      <ul className="space-y-7">
        {data?.map((d) => (
          <li key={d.id} className="flex items-start gap-3">
            <div className="min-w-0 flex-1">
              <p className="font-medium break-words">{d.title}</p>
              {d.why && <p className="break-words"><span className="text-muted-foreground">Because: </span>{d.why}</p>}
              {d.options && <p className="break-words"><span className="text-muted-foreground">Instead of: </span>{d.options}</p>}
              {d.outcome && <p className="break-words"><span className="text-muted-foreground">How it turned out: </span>{d.outcome}</p>}
              <p className="text-sm text-muted-foreground">{[d.project_name, ago(d.created_at), !d.outcome && d.revisit_on && `look again ${dueLabel(d.revisit_on)}`].filter(Boolean).join(", ")}</p>
            </div>
            <MoreButton label={`More for ${d.title}`}>
              <DropdownMenuItem onSelect={() => setEditing(d)}>Edit</DropdownMenuItem>
              <DropdownMenuItem variant="destructive" onSelect={() => void send("DELETE", `/decisions/${d.id}`).catch(fail)}>Delete</DropdownMenuItem>
            </MoreButton>
          </li>
        ))}
      </ul>
      {editing && <DecisionDialog decision={editing} onClose={() => setEditing(null)} />}
    </>
  )
}

function DecisionDialog({ decision, onClose }: { decision: Partial<Decision>; onClose: () => void }) {
  const [d, setD] = useState({ title: decision.title ?? "", why: decision.why ?? "", options: decision.options ?? "", outcome: decision.outcome ?? "", revisit_on: decision.revisit_on ?? "", project_id: decision.project_id ?? "" })
  const set = (k: keyof typeof d) => (e: { target: { value: string } }) => setD({ ...d, [k]: e.target.value })
  async function save(e: React.FormEvent) {
    e.preventDefault()
    await send(decision.id ? "PUT" : "POST", decision.id ? `/decisions/${decision.id}` : "/decisions", d).then(onClose, fail)
  }
  return (
    <Dialog open onOpenChange={(v) => !v && onClose()}>
      <DialogContent aria-describedby={undefined}>
        <DialogHeader><DialogTitle>{decision.id ? "Edit decision" : "A decision"}</DialogTitle></DialogHeader>
        <form onSubmit={save} className="grid gap-4">
          <Field id="d-title" label="What did you decide?"><Input id="d-title" autoFocus required value={d.title} onChange={set("title")} placeholder="Use SQLite instead of PostgreSQL" /></Field>
          <Field id="d-why" label="Why?"><Textarea id="d-why" rows={2} value={d.why} onChange={set("why")} /></Field>
          <Field id="d-options" label="What else did you consider?"><Input id="d-options" value={d.options} onChange={set("options")} /></Field>
          <div className="grid gap-4 sm:grid-cols-2">
            <Field id="d-revisit" label="Look at it again on"><Input id="d-revisit" type="date" value={d.revisit_on} onChange={set("revisit_on")} /></Field>
            <Field id="d-project" label="Project"><ProjectSelect id="d-project" value={d.project_id} onChange={(project_id) => setD({ ...d, project_id })} /></Field>
          </div>
          {decision.id && <Field id="d-outcome" label="How did it turn out?"><Textarea id="d-outcome" rows={2} value={d.outcome} onChange={set("outcome")} /></Field>}
          <DialogFooter>
            <Button type="button" variant="ghost" onClick={onClose}>Cancel</Button>
            <Button type="submit" disabled={!d.title.trim()}>Save</Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  )
}
