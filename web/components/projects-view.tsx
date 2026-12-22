"use client"

import { useState } from "react"
import Link from "next/link"
import { useRouter } from "next/navigation"
import { PlusIcon } from "lucide-react"
import { toast } from "sonner"

import { describe, OrbitRing } from "@/components/orbit-ring"
import { Empty, LoadError, Page, Section, Skeleton } from "@/components/page"
import { useActivate } from "@/components/activate"
import { Field } from "@/components/task-row"
import { Button } from "@/components/ui/button"
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from "@/components/ui/dialog"
import { Input } from "@/components/ui/input"
import { ApiError, send, useApi } from "@/lib/api"
import { ago } from "@/lib/format"
import type { Project, Settings } from "@/lib/types"

const FEW = 6

export function ProjectsView() {
  const { data, error } = useApi<Project[]>("/projects")
  const { data: settings } = useApi<Settings>("/settings")
  const [adding, setAdding] = useState(false)
  const by = (s: Project["state"]) => data?.filter((p) => p.state === s) ?? []

  return (
    <Page title="Projects" intro="Folders with your own Git commits show up here by themselves." actions={<div className="flex gap-2"><Button variant="ghost" asChild><Link href="/portfolio/">Portfolio</Link></Button><Button onClick={() => setAdding(true)}><PlusIcon /> New project</Button></div>}>
      <LoadError error={error} />
      {!data && !error && <Skeleton className="h-40" />}
      {data?.length === 0 && (
        <Empty action={<Button variant="secondary" asChild><Link href="/settings/">Choose project folders</Link></Button>}>
          No projects yet. Orbit looks for Git repositories in your project folders every few minutes.
        </Empty>
      )}
      <div className="space-y-12">
        <Group title="Active" aside={settings && `${by("active").length} of ${settings.active_limit} places`} list={by("active")} />
        <Group title="Noticed" note="Orbit found these. They become active when you work on them." list={by("noticed")} />
        <Group title="Parked" note="Safe here for as long as you like." list={by("parked")} />
        <Group title="Completed" list={by("completed")} />
      </div>
      {adding && <NewProject onClose={() => setAdding(false)} />}
    </Page>
  )
}

function Group({ title, note, aside, list }: { title: string; note?: string; aside?: React.ReactNode; list: Project[] }) {
  const [all, setAll] = useState(false)
  if (list.length === 0) return null
  return (
    <Section title={title} aside={aside}>
      {note && <p className="-mt-2 mb-3 text-sm text-muted-foreground">{note}</p>}
      <ul className="divide-y border-y">
        {(all ? list : list.slice(0, FEW)).map((p) => (
          <li key={p.id}>
            <Link href={`/project/?id=${p.id}`} className="flex items-center gap-4 px-1 py-3 transition-colors hover:bg-card">
              <OrbitRing done={p.milestones_done} total={p.milestones_total} size={36} />
              <span className="min-w-0 flex-1">
                <span className="block truncate font-medium">{p.name}</span>
                <span className="block truncate text-sm text-muted-foreground">{p.objective || p.why || describe(p.milestones_done, p.milestones_total)}</span>
              </span>
              <span className="shrink-0 text-sm text-muted-foreground">{p.last_activity_at ? ago(p.last_activity_at) : ""}</span>
            </Link>
          </li>
        ))}
      </ul>
      {list.length > FEW && !all && <Button variant="ghost" className="mt-2 text-muted-foreground" onClick={() => setAll(true)}>Show {list.length - FEW} more</Button>}
    </Section>
  )
}

function NewProject({ onClose }: { onClose: () => void }) {
  const router = useRouter()
  const activate = useActivate()
  const [name, setName] = useState("")
  const [why, setWhy] = useState("")
  const [busy, setBusy] = useState(false)

  async function save(e: React.FormEvent) {
    e.preventDefault()
    setBusy(true)
    const create = (state: string) => send<Project>("POST", "/projects", { name, why, state })
    try {
      let p: Project
      try {
        p = await create("active")
      } catch (err) {
        if (!(err instanceof ApiError) || err.code !== "active_limit") throw err
        p = await create("parked") // keep the project, then ask about making room
        activate.ask(p)
        toast("Your active places are full, so it's parked for now.")
      }
      router.push(`/project/?id=${p.id}`)
      if (p.state === "active") onClose()
    } catch (err) {
      toast.error((err as Error).message)
      setBusy(false)
    }
  }

  return (
    <Dialog open onOpenChange={(v) => !v && onClose()}>
      <DialogContent>
        <DialogHeader>
          <DialogTitle>New project</DialogTitle>
          <DialogDescription>For something without a Git folder yet. A name is enough.</DialogDescription>
        </DialogHeader>
        <form onSubmit={save} className="grid gap-4">
          <Field label="Name" id="p-name"><Input id="p-name" value={name} onChange={(e) => setName(e.target.value)} autoFocus required /></Field>
          <Field label="Why are you starting it?" id="p-why" hint="Orbit shows this to you when you come back after a break."><Input id="p-why" value={why} onChange={(e) => setWhy(e.target.value)} /></Field>
          <DialogFooter>
            <Button type="button" variant="ghost" onClick={onClose}>Cancel</Button>
            <Button type="submit" disabled={busy || !name.trim()}>Create project</Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  )
}
