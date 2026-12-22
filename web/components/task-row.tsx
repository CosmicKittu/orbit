"use client"

import { useState } from "react"
import Link from "next/link"
import { toast } from "sonner"

import { AIButton } from "@/components/ai"
import { MoreButton } from "@/components/shell"
import { Button } from "@/components/ui/button"
import { Checkbox } from "@/components/ui/checkbox"
import { Dialog, DialogContent, DialogFooter, DialogHeader, DialogTitle } from "@/components/ui/dialog"
import { DropdownMenuItem } from "@/components/ui/dropdown-menu"
import { Input } from "@/components/ui/input"
import { Label } from "@/components/ui/label"
import { ProjectSelect } from "@/components/project-select"
import { send } from "@/lib/api"
import { dueLabel } from "@/lib/format"
import type { Task } from "@/lib/types"
import { cn } from "@/lib/utils"

export function TaskRow({ task, hideProject }: { task: Task; hideProject?: boolean }) {
  const [editing, setEditing] = useState(false)
  const done = task.status === "done"

  const patch = (body: Partial<Record<keyof Task, unknown>>) =>
    send("PATCH", `/tasks/${task.id}`, body).catch((e: Error) => { toast.error(e.message) })

  async function toggle() {
    await patch({ status: done ? "open" : "done" })
    if (!done) toast(`Done: ${task.title}`, { action: { label: "Undo", onClick: () => void patch({ status: "open" }) } })
  }

  async function drop() {
    await patch({ status: "dropped" })
    toast("Let go of it.", { action: { label: "Undo", onClick: () => void patch({ status: "open" }) } })
  }

  return (
    <li className="group flex items-start gap-3 py-2.5">
      <Checkbox checked={done} onCheckedChange={() => void toggle()} aria-label={`Finish ${task.title}`} className="mt-1" />
      <button onClick={() => setEditing(true)} className="min-w-0 flex-1 text-left">
        <span className={cn("block break-words", done && "text-muted-foreground line-through decoration-1")}>{task.title}</span>
        <span className="block text-sm text-muted-foreground">
          {[
            task.due_on && !done && <span key="d" className="text-time">{dueLabel(task.due_on)}</span>,
            !hideProject && task.project_name && <span key="p">{task.project_name}</span>,
            task.estimate_minutes && <span key="e">{task.estimate_minutes} min</span>,
          ]
            .filter(Boolean)
            .flatMap((x, i) => (i ? [", ", x] : [x]))}
        </span>
      </button>
      <MoreButton label={`More for ${task.title}`}>
        <DropdownMenuItem onSelect={() => setEditing(true)}>Edit</DropdownMenuItem>
        {task.project_id && <DropdownMenuItem asChild><Link href={`/project/?id=${task.project_id}`}>Open project</Link></DropdownMenuItem>}
        {!done && <DropdownMenuItem onSelect={() => void drop()}>Let go of it</DropdownMenuItem>}
      </MoreButton>
      {editing && <TaskDialog task={task} onClose={() => setEditing(false)} />}
    </li>
  )
}

/** Creates or edits a task. Only the title is needed. */
export function TaskDialog({ task, projectId, onClose }: { task?: Task; projectId?: string; onClose: () => void }) {
  const [title, setTitle] = useState(task?.title ?? "")
  const [step, setStep] = useState(task?.starting_step ?? "")
  const [due, setDue] = useState(task?.due_on ?? "")
  const [minutes, setMinutes] = useState(task?.estimate_minutes?.toString() ?? "")
  const [project, setProject] = useState(task?.project_id ?? projectId ?? "")
  const [busy, setBusy] = useState(false)

  async function save(e: React.FormEvent) {
    e.preventDefault()
    setBusy(true)
    const body = { title, starting_step: step, due_on: due, estimate_minutes: Number(minutes) || 0, project_id: project }
    try {
      if (task) await send("PATCH", `/tasks/${task.id}`, body)
      else await send("POST", "/tasks", body)
      onClose()
    } catch (err) {
      toast.error((err as Error).message)
      setBusy(false)
    }
  }

  return (
    <Dialog open onOpenChange={(v) => !v && onClose()}>
      <DialogContent aria-describedby={undefined}>
        <DialogHeader><DialogTitle>{task ? "Edit task" : "New task"}</DialogTitle></DialogHeader>
        <form onSubmit={save} className="grid gap-4">
          <Field label="What needs doing?" id="t-title"><Input id="t-title" value={title} onChange={(e) => setTitle(e.target.value)} autoFocus required /></Field>
          <Field label="A tiny first step" id="t-step" hint="Shown when you don't feel like it. Leave it empty and Orbit suggests one.">
            <Input id="t-step" value={step} onChange={(e) => setStep(e.target.value)} placeholder="Open the file and read the first function" />
          </Field>
          {task && <Smaller task={task} onFirst={setStep} />}
          <div className="grid grid-cols-2 gap-4">
            <Field label="Due" id="t-due"><Input id="t-due" type="date" value={due} onChange={(e) => setDue(e.target.value)} /></Field>
            <Field label="Minutes, roughly" id="t-min"><Input id="t-min" type="number" min={1} max={999} inputMode="numeric" value={minutes} onChange={(e) => setMinutes(e.target.value)} /></Field>
          </div>
          <Field label="Project" id="t-project"><ProjectSelect id="t-project" value={project} onChange={setProject} /></Field>
          <DialogFooter>
            <Button type="button" variant="ghost" onClick={onClose}>Cancel</Button>
            <Button type="submit" disabled={busy || !title.trim()}>Save task</Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  )
}

/** Cuts a task into steps. Each one is only added when you choose it. */
function Smaller({ task, onFirst }: { task: Task; onFirst: (s: string) => void }) {
  const [steps, setSteps] = useState<string[]>([])
  async function add(title: string) {
    await send("POST", "/tasks", { title, project_id: task.project_id }).then(() => setSteps((s) => s.filter((x) => x !== title)), (e: Error) => { toast.error(e.message) })
  }
  return (
    <div className="-mt-2">
      <AIButton<{ steps: { first: string; steps: string[] } }> job="steps" id={task.id} onResult={(r) => { onFirst(r.steps.first); setSteps(r.steps.steps) }}>Make it smaller</AIButton>
      {steps.length > 0 && (
        <ul className="mt-2 divide-y border-y" aria-label="Suggested steps">
          {steps.map((s) => <li key={s} className="flex items-center gap-3 py-1.5"><span className="min-w-0 flex-1 break-words">{s}</span><Button type="button" size="sm" variant="secondary" onClick={() => void add(s)}>Add as task</Button></li>)}
        </ul>
      )}
    </div>
  )
}

export function Field({ label, id, hint, children }: { label: string; id: string; hint?: string; children: React.ReactNode }) {
  return (
    <div className="grid gap-1.5">
      <Label htmlFor={id}>{label}</Label>
      {children}
      {hint && <p className="text-sm text-muted-foreground">{hint}</p>}
    </div>
  )
}
