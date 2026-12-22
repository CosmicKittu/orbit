"use client"

import { useState } from "react"
import Link from "next/link"
import { useRouter, useSearchParams } from "next/navigation"
import { PlusIcon } from "lucide-react"
import { toast } from "sonner"

import { AIButton } from "@/components/ai"
import { useActivate } from "@/components/activate"
import { momentIcon } from "@/components/home"
import { describe, OrbitRing } from "@/components/orbit-ring"
import { LoadError, Section, Skeleton } from "@/components/page"
import { MoreButton } from "@/components/shell"
import { TaskDialog, TaskRow } from "@/components/task-row"
import { Button } from "@/components/ui/button"
import { Checkbox } from "@/components/ui/checkbox"
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from "@/components/ui/dialog"
import { DropdownMenuItem, DropdownMenuSeparator } from "@/components/ui/dropdown-menu"
import { Input } from "@/components/ui/input"
import { send, useApi } from "@/lib/api"
import { ago, plural } from "@/lib/format"
import type { ActivityEvent, Milestone, Project, ProjectDetail, Repository } from "@/lib/types"

const stateLabel = { active: "Active", noticed: "Noticed by Orbit", parked: "Parked", completed: "Completed" }

export function ProjectView() {
  const id = useSearchParams().get("id")
  const { data, error } = useApi<ProjectDetail>(id ? `/projects/${encodeURIComponent(id)}` : null)
  if (!id || error?.code === "not_found") {
    return <Frame><p>This project doesn&apos;t exist any more. <Link href="/projects/" className="underline underline-offset-4">See all projects</Link></p></Frame>
  }
  if (!data) return <Frame><LoadError error={error} />{!error && <><Skeleton className="h-9 w-64" /><Skeleton className="mt-8 h-60" /></>}</Frame>
  return <Loaded key={data.project.id} data={data} />
}

function Frame({ children }: { children: React.ReactNode }) {
  return <div className="mx-auto w-full max-w-4xl px-5 pt-8 pb-28 sm:px-8 md:pt-12 md:pb-20">{children}</div>
}

function Loaded({ data }: { data: ProjectDetail }) {
  const { project, milestones, tasks, repositories, activity } = data
  const { activate } = useActivate()
  const [adding, setAdding] = useState(false)
  const [deleting, setDeleting] = useState(false)
  const open = tasks.filter((t) => t.status === "open")
  const patch = (body: Partial<Project>) => send("PATCH", `/projects/${project.id}`, body).catch((e: Error) => { toast.error(e.message) })
  const allReached = project.milestones_total > 0 && project.milestones_done === project.milestones_total && project.state !== "completed"

  return (
    <Frame>
      <header className="flex items-start gap-5">
        <OrbitRing done={project.milestones_done} total={project.milestones_total} size={72} />
        <div className="min-w-0 flex-1">
          <EditableText value={project.name} label="Project name" onSave={(name) => patch({ name })} className="text-2xl font-medium tracking-tight" required />
          <p className="mt-1 text-muted-foreground">
            {stateLabel[project.state]}
            {project.last_activity_at && `, last worked on ${ago(project.last_activity_at)}`}
          </p>
        </div>
        {project.state !== "active" && <Button variant="secondary" onClick={() => void activate(project)}>Make active</Button>}
        <MoreButton label="More for this project">
          {project.state !== "parked" && <DropdownMenuItem onSelect={() => void patch({ state: "parked" })}>Park it</DropdownMenuItem>}
          {project.state !== "completed" && <DropdownMenuItem onSelect={() => void patch({ state: "completed" })}>Mark as completed</DropdownMenuItem>}
          {project.importance !== 3
            ? <DropdownMenuItem onSelect={() => void patch({ importance: 3 })}>Mark as important</DropdownMenuItem>
            : <DropdownMenuItem onSelect={() => void patch({ importance: 2 })}>Remove important mark</DropdownMenuItem>}
          <DropdownMenuSeparator />
          <DropdownMenuItem variant="destructive" onSelect={() => setDeleting(true)}>Delete</DropdownMenuItem>
        </MoreButton>
      </header>

      {allReached && (
        <div className="mt-6 flex flex-wrap items-center justify-between gap-3 rounded-lg border border-primary/40 bg-card px-5 py-4">
          <p>You reached every milestone. Is {project.name} finished?</p>
          <Button size="sm" onClick={() => void patch({ state: "completed" })}>Yes, it&apos;s complete</Button>
        </div>
      )}

      <div className="mt-10 grid gap-x-14 gap-y-12 md:grid-cols-[1.35fr_1fr]">
        <div className="space-y-12">
          <Section title="What you were trying to do">
            <EditableText value={project.objective} label="Current objective" placeholder="Add the next thing you want to get working" onSave={(objective) => patch({ objective })} multiline />
          </Section>
          <Milestones project={project} list={milestones} />
          <Section title="Tasks" aside={<button className="underline-offset-4 hover:underline" onClick={() => setAdding(true)}>Add a task</button>}>
            {open.length === 0 ? <p className="text-muted-foreground">No open tasks here.</p> : <ul className="-my-1 divide-y">{open.map((t) => <TaskRow key={t.id} task={t} hideProject />)}</ul>}
          </Section>
        </div>
        <div className="space-y-12">
          <Purpose project={project} onSave={patch} />
          {repositories.map((r) => <Repo key={r.id} repo={r} />)}
          <Activity list={activity} />
        </div>
      </div>

      {adding && <TaskDialog projectId={project.id} onClose={() => setAdding(false)} />}
      {deleting && <DeleteDialog project={project} onClose={() => setDeleting(false)} />}
    </Frame>
  )
}

/** Text that turns into a field when clicked and saves when you leave it. */
export function EditableText({ value, label, placeholder, onSave, className, multiline, required }: {
  value: string; label: string; placeholder?: string; onSave: (v: string) => Promise<unknown>; className?: string; multiline?: boolean; required?: boolean
}) {
  const [draft, setDraft] = useState<string | null>(null)
  if (draft === null) {
    return (
      <button onClick={() => setDraft(value)} aria-label={`${label}: ${value || placeholder || "empty"}. Edit`} className={`-mx-2 block w-[calc(100%+1rem)] rounded-md px-2 py-1 text-left break-words whitespace-pre-wrap transition-colors hover:bg-card ${value ? "" : "text-muted-foreground"} ${className ?? ""}`}>
        {value || placeholder}
      </button>
    )
  }
  const finish = async () => {
    const next = draft.trim()
    if (next !== value && (next || !required)) await onSave(next)
    setDraft(null)
  }
  return (
    <textarea
      autoFocus
      rows={multiline ? 2 : 1}
      aria-label={label}
      value={draft}
      placeholder={placeholder}
      onFocus={(e) => e.target.setSelectionRange(e.target.value.length, e.target.value.length)}
      onChange={(e) => setDraft(e.target.value)}
      onBlur={() => void finish()}
      onKeyDown={(e) => {
        if (e.key === "Escape") setDraft(null)
        if (e.key === "Enter" && !e.shiftKey) {
          e.preventDefault()
          e.currentTarget.blur()
        }
      }}
      className={`-mx-2 field-sizing-content block w-[calc(100%+1rem)] resize-none rounded-md bg-card px-2 py-1 ring-1 ring-input outline-none ${className ?? ""}`}
    />
  )
}

function SuggestedMilestones({ project }: { project: Project }) {
  const [list, setList] = useState<string[]>([])
  const drop = (title: string) => setList((l) => l.filter((x) => x !== title))
  return (
    <div className="mt-2 -ml-3">
      <AIButton<{ milestones: string[] }> job="milestones" id={project.id} onResult={(r) => setList(r.milestones)}>Suggest milestones</AIButton>
      {list.length > 0 && (
        <ul className="mt-1 divide-y border-y pl-3" aria-label="Suggested milestones">
          {list.map((m) => (
            <li key={m} className="flex items-center gap-2 py-1.5">
              <span className="min-w-0 flex-1 break-words">{m}</span>
              <Button size="sm" variant="ghost" className="text-muted-foreground" onClick={() => drop(m)}>No</Button>
              <Button size="sm" variant="secondary" onClick={() => void send("POST", `/projects/${project.id}/milestones`, { title: m }).then(() => drop(m), (e: Error) => { toast.error(e.message) })}>Add</Button>
            </li>
          ))}
        </ul>
      )}
    </div>
  )
}

function Milestones({ project, list }: { project: Project; list: Milestone[] }) {
  const [title, setTitle] = useState("")
  const fail = (e: Error) => { toast.error(e.message) }
  async function add(e: React.FormEvent) {
    e.preventDefault()
    if (!title.trim()) return
    await send("POST", `/projects/${project.id}/milestones`, { title }).then(() => setTitle("")).catch(fail)
  }
  return (
    <Section title="Milestones" aside={project.progress === null ? "Not estimated" : `${project.progress}%, ${describe(project.milestones_done, project.milestones_total)}`}>
      {list.length === 0 && <p className="mb-3 max-w-prose text-muted-foreground">Name two or three points where you could say &ldquo;this part works&rdquo;. Progress is counted from these and nothing else.</p>}
      <ol className="space-y-1">
        {list.map((m) => (
          <li key={m.id} className="flex items-center gap-3">
            <Checkbox
              checked={m.completed_at !== null}
              aria-label={`Reached ${m.title}`}
              onCheckedChange={(v) => void send("PATCH", `/milestones/${m.id}`, { completed: v === true }).then(() => v === true && toast(`Milestone reached: ${m.title}`)).catch(fail)}
            />
            <div className="min-w-0 flex-1">
              <EditableText value={m.title} label="Milestone" onSave={(t) => send("PATCH", `/milestones/${m.id}`, { title: t }).catch(fail)} className={m.completed_at ? "text-muted-foreground" : ""} required />
            </div>
            <MoreButton label={`More for ${m.title}`}>
              {m.position > 1 && <DropdownMenuItem onSelect={() => void send("PATCH", `/milestones/${m.id}`, { position: list.indexOf(m) }).catch(fail)}>Move up</DropdownMenuItem>}
              <DropdownMenuItem variant="destructive" onSelect={() => void send("DELETE", `/milestones/${m.id}`).catch(fail)}>Delete</DropdownMenuItem>
            </MoreButton>
          </li>
        ))}
      </ol>
      <form onSubmit={add} className="mt-3 flex gap-2">
        <Input value={title} onChange={(e) => setTitle(e.target.value)} placeholder="Add a milestone" aria-label="New milestone" />
        <Button type="submit" variant="secondary" size="icon" aria-label="Add milestone" disabled={!title.trim()}><PlusIcon /></Button>
      </form>
      <SuggestedMilestones project={project} />
    </Section>
  )
}

const questions = [
  { key: "why", label: "Why you started" },
  { key: "outcome", label: "What you want at the end" },
  { key: "done_when", label: "How you'll know it's finished" },
  { key: "learn", label: "What you want to learn" },
  { key: "problem", label: "What problem it solves" },
] as const

function Purpose({ project, onSave }: { project: Project; onSave: (body: Partial<Project>) => Promise<unknown> }) {
  const [all, setAll] = useState(false)
  // Show what is answered plus the first question, not a form of five.
  const shown = questions.filter((q, i) => all || i === 0 || project[q.key])
  return (
    <Section title="Purpose">
      <dl className="space-y-4">
        {shown.map((q) => (
          <div key={q.key}>
            <dt className="text-sm text-muted-foreground">{q.label}</dt>
            <dd><EditableText value={project[q.key]} label={q.label} placeholder="Add a few words" onSave={(v) => onSave({ [q.key]: v })} multiline /></dd>
          </div>
        ))}
      </dl>
      {shown.length < questions.length && <button onClick={() => setAll(true)} className="mt-3 text-sm text-muted-foreground underline-offset-4 hover:underline">More questions, if they help</button>}
    </Section>
  )
}

function Repo({ repo }: { repo: Repository }) {
  const s = repo.snapshot
  const files = s.changed ?? []
  return (
    <Section title="Git" aside={s.branch && <span className="font-mono text-xs">{s.branch}</span>}>
      <p className="font-mono text-sm break-all text-muted-foreground">{repo.path}</p>
      {repo.missing_since && <p className="mt-2 text-time">This folder isn&apos;t there any more. Everything here is kept.</p>}
      {repo.scan_error && <p className="mt-2 text-destructive">Orbit couldn&apos;t read it: {repo.scan_error}</p>}
      <p className="mt-2">
        {s.changed_count === 0 ? "Everything is committed" : `${plural(s.changed_count, "file")} not committed`}
        {s.ahead > 0 && `, ${plural(s.ahead, "commit")} not pushed`}
        {s.behind > 0 && `, ${plural(s.behind, "commit")} to pull`}.
      </p>
      {files.length > 0 && (
        <ul className="mt-2">{files.slice(0, 6).map((f) => <li key={f.path} className="truncate font-mono text-sm leading-6" title={`${f.path}, ${f.status}`}>{f.path} <span className="text-muted-foreground">{f.status}</span></li>)}</ul>
      )}
    </Section>
  )
}

function Activity({ list }: { list: ActivityEvent[] }) {
  const commits = list.filter((e) => e.kind === "commit").slice(0, 8)
  if (commits.length === 0) return null
  const Icon = momentIcon.commit
  return (
    <Section title="Recent commits">
      <ul className="space-y-2.5">
        {commits.map((e) => (
          <li key={e.id} className="flex gap-3">
            <Icon className="mt-1 size-4 shrink-0 text-muted-foreground" aria-hidden />
            <span className="min-w-0"><span className="block break-words">{e.title}</span><span className="text-sm text-muted-foreground">{ago(e.occurred_at)}</span></span>
          </li>
        ))}
      </ul>
    </Section>
  )
}

function DeleteDialog({ project, onClose }: { project: Project; onClose: () => void }) {
  const router = useRouter()
  return (
    <Dialog open onOpenChange={(v) => !v && onClose()}>
      <DialogContent>
        <DialogHeader>
          <DialogTitle>Delete {project.name}?</DialogTitle>
          <DialogDescription>Its milestones and purpose are deleted from Orbit for good. Tasks stay, without a project. Your files and Git history aren&apos;t touched. If you only need a break from it, park it instead.</DialogDescription>
        </DialogHeader>
        <DialogFooter>
          <Button variant="ghost" onClick={onClose}>Keep it</Button>
          <Button variant="destructive" onClick={() => void send("DELETE", `/projects/${project.id}`).then(() => router.push("/projects/")).catch((e: Error) => toast.error(e.message))}>Delete project</Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}
