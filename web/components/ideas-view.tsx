"use client"

import { useMemo, useState } from "react"
import { ArrowRightIcon } from "lucide-react"
import { toast } from "sonner"

import { AIButton } from "@/components/ai"
import { CaptureBox } from "@/components/capture"
import { Empty, LoadError, Page, Section, Skeleton } from "@/components/page"
import { EditableText } from "@/components/project-view"
import { MoreButton } from "@/components/shell"
import { Button } from "@/components/ui/button"
import { DropdownMenuItem } from "@/components/ui/dropdown-menu"
import { Input } from "@/components/ui/input"
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select"
import { send, useApi } from "@/lib/api"
import { ago, dueLabel } from "@/lib/format"
import type { Capture, Idea, Project, Suggestion, SuggestionKind } from "@/lib/types"

const kinds: Record<SuggestionKind, string> = { task: "Task", reminder: "Reminder", idea: "Idea", learning: "To learn", goal: "Goal", project: "Project" }
const fail = (e: Error) => { toast.error(e.message) }

export function IdeasView() {
  const { data: captures, error } = useApi<Capture[]>("/captures?pending=true")
  const { data: ideas } = useApi<Idea[]>("/ideas")
  const [query, setQuery] = useState("")
  const found = useMemo(() => {
    const q = query.trim().toLowerCase()
    return (ideas ?? []).filter((i) => !q || `${i.title} ${i.notes} ${i.project_name}`.toLowerCase().includes(q))
  }, [ideas, query])

  return (
    <Page title="Ideas" intro="A safe place for thoughts, so they don't have to become projects today." narrow>
      <LoadError error={error} />
      <CaptureBox className="mb-10" />
      {captures && captures.length > 0 && (
        <Section title="To sort" className="mb-12">
          <p className="-mt-2 mb-4 text-sm text-muted-foreground">Orbit guessed what each part is. Nothing counts until you keep it.</p>
          <ul className="space-y-6">{captures.map((c) => <CaptureCard key={c.id} capture={c} />)}</ul>
        </Section>
      )}
      <Section title="Parked ideas" aside={ideas && ideas.length > 0 ? ideas.length : undefined}>
        {!ideas && !error && <Skeleton className="h-24" />}
        {ideas?.length === 0 && <Empty>Nothing parked yet. Ideas, things to learn and goals you keep from your thoughts end up here. One comes back to you on Home each week.</Empty>}
        {ideas && ideas.length > 5 && <Input value={query} onChange={(e) => setQuery(e.target.value)} placeholder="Search ideas" aria-label="Search ideas" className="mb-3" />}
        <ul className="divide-y">{found.map((i) => <IdeaRow key={i.id} idea={i} />)}</ul>
        {query && found.length === 0 && <p className="text-muted-foreground">No idea matches &ldquo;{query}&rdquo;.</p>}
      </Section>
    </Page>
  )
}

function CaptureCard({ capture }: { capture: Capture }) {
  const pending = capture.suggestions.filter((s) => s.status === "pending")
  const single = capture.suggestions.length === 1
  async function keepAll() {
    for (const s of pending) await send("POST", `/suggestions/${s.id}/accept`)
  }
  return (
    <li className="rounded-lg border bg-card">
      <div className="flex items-start gap-3 px-4 pt-3.5 pb-3">
        <p className="min-w-0 flex-1 break-words whitespace-pre-wrap text-muted-foreground">{capture.body} <span className="text-sm whitespace-nowrap">({ago(capture.created_at)})</span></p>
        {capture.suggestions.some((s) => s.status === "pending" && s.method === "rules") && <AIButton job="sort" id={capture.id} onResult={() => toast("Sorted again. Your words are unchanged.")}>Sort with AI</AIButton>}
        {!single && pending.length > 1 && <Button size="sm" variant="ghost" onClick={() => void keepAll().catch(fail)}>Keep all</Button>}
      </div>
      <ul className="divide-y border-t">{pending.map((s) => <SuggestionRow key={s.id} s={s} />)}</ul>
    </li>
  )
}

function SuggestionRow({ s }: { s: Suggestion }) {
  const [kind, setKind] = useState(s.kind)
  const [title, setTitle] = useState(s.title)
  const isTask = kind === "task" || kind === "reminder"
  return (
    <li className="flex flex-wrap items-center gap-x-3 gap-y-2 px-4 py-2.5">
      <Select value={kind} onValueChange={(v) => setKind(v as SuggestionKind)}>
        <SelectTrigger size="sm" aria-label="Kind" className="w-28"><SelectValue /></SelectTrigger>
        <SelectContent>{Object.entries(kinds).map(([k, label]) => <SelectItem key={k} value={k}>{label}</SelectItem>)}</SelectContent>
      </Select>
      <div className="min-w-40 flex-1">
        <EditableText value={title} label="Title" onSave={async (v) => setTitle(v)} required />
        {s.due_on && isTask && <span className="text-sm text-time">{dueLabel(s.due_on)}</span>}
      </div>
      <div className="ml-auto flex gap-1">
        <Button size="sm" variant="ghost" className="text-muted-foreground" onClick={() => void send("POST", `/suggestions/${s.id}/dismiss`).catch(fail)}>Not needed</Button>
        <Button size="sm" variant="secondary" onClick={() => void send("POST", `/suggestions/${s.id}/accept`, { kind, title, due_on: isTask ? s.due_on : "" }).catch(fail)}>Keep</Button>
      </div>
    </li>
  )
}

function IdeaRow({ idea }: { idea: Idea }) {
  async function become(what: "task" | "project") {
    try {
      if (what === "task") await send("POST", "/tasks", { title: idea.title, notes: idea.notes, project_id: idea.project_id })
      else await send<Project>("POST", "/projects", { name: idea.title, why: idea.notes, state: "parked" })
      await send("DELETE", `/ideas/${idea.id}`)
      toast(what === "task" ? "It's a task now." : "It's a parked project now.")
    } catch (e) {
      fail(e as Error)
    }
  }
  return (
    <li className="flex items-start gap-3 py-2.5">
      <div className="min-w-0 flex-1">
        <EditableText value={idea.title} label="Idea" onSave={(title) => send("PATCH", `/ideas/${idea.id}`, { title }).catch(fail)} required />
        <p className="text-sm text-muted-foreground">{[kinds[idea.kind], idea.project_name, ago(idea.created_at)].filter(Boolean).join(", ")}</p>
      </div>
      <MoreButton label={`More for ${idea.title}`}>
        <DropdownMenuItem onSelect={() => void become("task")}><ArrowRightIcon /> Turn into a task</DropdownMenuItem>
        <DropdownMenuItem onSelect={() => void become("project")}><ArrowRightIcon /> Turn into a project</DropdownMenuItem>
        <DropdownMenuItem variant="destructive" onSelect={() => void send("DELETE", `/ideas/${idea.id}`).catch(fail)}>Delete</DropdownMenuItem>
      </MoreButton>
    </li>
  )
}
