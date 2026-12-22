"use client"

import { useState } from "react"
import { XIcon } from "lucide-react"
import { toast } from "sonner"

import { LoadError, Page, Section, Skeleton } from "@/components/page"
import { Field } from "@/components/task-row"
import { Button } from "@/components/ui/button"
import { Input } from "@/components/ui/input"
import { Switch } from "@/components/ui/switch"
import { send, useApi } from "@/lib/api"
import type { Settings, Status } from "@/lib/types"

export function SettingsView() {
  const { data, error } = useApi<Settings>("/settings")
  const { data: status } = useApi<Status>("/status")
  return (
    <Page title="Settings" narrow>
      <LoadError error={error} />
      {!data ? !error && <Skeleton className="h-60" /> : <Form settings={data} />}
      {status && (
        <Section title="Your data" className="mt-12">
          <p className="max-w-prose text-muted-foreground">Everything stays in one file on this computer. Orbit makes a copy every day and keeps the last seven, in a folder called backups next to it.</p>
          <p className="mt-2 font-mono text-sm break-all">{status.database}</p>
          <Button variant="secondary" className="mt-4" asChild><a href="/api/v1/export" download>Download everything as JSON</a></Button>
        </Section>
      )}
    </Page>
  )
}

function Form({ settings }: { settings: Settings }) {
  const save = async (body: Partial<Settings>, done = "Saved.") => {
    try {
      await send("PATCH", "/settings", body)
      toast(done)
      return true
    } catch (e) {
      toast.error((e as Error).message)
      return false
    }
  }
  return (
    <div className="space-y-12">
      <Section title="Project folders">
        <p className="mb-4 max-w-prose text-muted-foreground">Orbit looks for Git repositories inside these, up to four folders deep. It reads their state and never changes them.</p>
        <EditableList items={settings.scan_roots} placeholder="~/Projects" label="Folder" mono onChange={(scan_roots) => save({ scan_roots }, "Saved. Looking for repositories now.")} />
        <label className="mt-5 flex items-center gap-3">
          <Switch checked={settings.git_tracking} onCheckedChange={(git_tracking) => void save({ git_tracking }, git_tracking ? "Git tracking is on." : "Git tracking is off.")} /> Track my Git activity
        </label>
      </Section>
      <Section title="Your other Git addresses">
        <p className="mb-4 max-w-prose text-muted-foreground">Orbit already counts commits made with your Git user.email. Add older or GitHub no-reply addresses if some of your commits are missing.</p>
        <EditableList items={settings.git_emails} placeholder="you@example.com" label="Email address" onChange={(git_emails) => save({ git_emails })} />
      </Section>
      <Section title="Pace">
        <div className="grid gap-5 sm:grid-cols-2">
          <NumberField id="limit" label="Active projects at once" hint="Fewer makes it easier to finish." value={settings.active_limit} min={1} max={10} onSave={(active_limit) => save({ active_limit })} />
          <NumberField id="practice" label="LeetCode problems a week" hint="A plan you can keep on a bad week." value={settings.practice_per_week} min={1} max={30} onSave={(practice_per_week) => save({ practice_per_week })} />
          <NumberField id="quiet" label="Days until a project counts as quiet" value={settings.quiet_after_days} min={3} max={365} onSave={(quiet_after_days) => save({ quiet_after_days })} />
        </div>
        <label className="mt-5 flex items-center gap-3">
          <Switch checked={settings.practice} onCheckedChange={(practice) => void save({ practice })} /> Suggest LeetCode practice
        </label>
      </Section>
      <Section title="Real breaks">
        <p className="mb-4 max-w-prose text-muted-foreground">Orbit offers one of these when nothing appeals, or after a long stretch of focus. Keep the ones that work for you.</p>
        <EditableList items={settings.breaks} placeholder="Play one song on the guitar" label="Break" onChange={(breaks) => save({ breaks })} />
      </Section>
    </div>
  )
}

export function NumberField({ id, label, hint, value, min, max, onSave }: { id: string; label: string; hint?: string; value: number; min: number; max: number; onSave: (n: number) => Promise<boolean> }) {
  const [text, setText] = useState<string | null>(null)
  return (
    <Field id={id} label={label} hint={hint}>
      <Input
        id={id} type="number" min={min} max={max} value={text ?? value} className="w-28"
        onChange={(e) => setText(e.target.value)}
        onKeyDown={(e) => e.key === "Enter" && e.currentTarget.blur()}
        onBlur={() => {
          const n = Number(text)
          if (text !== null && text !== "" && n !== value) void onSave(n)
          setText(null)
        }}
      />
    </Field>
  )
}

export function EditableList({ items, placeholder, label, mono, onChange }: { items: string[]; placeholder: string; label: string; mono?: boolean; onChange: (items: string[]) => Promise<boolean> }) {
  const [text, setText] = useState("")
  async function add(e: React.FormEvent) {
    e.preventDefault()
    if (text.trim() && (await onChange([...items, text.trim()]))) setText("")
  }
  return (
    <div>
      {items.length > 0 && (
        <ul className="mb-3 divide-y border-y">
          {items.map((x) => (
            <li key={x} className="flex items-center gap-2 py-1.5">
              <span className={`min-w-0 flex-1 break-all ${mono ? "font-mono text-sm" : ""}`}>{x}</span>
              <Button variant="ghost" size="icon-sm" aria-label={`Remove ${x}`} className="text-muted-foreground" onClick={() => void onChange(items.filter((y) => y !== x))}><XIcon /></Button>
            </li>
          ))}
        </ul>
      )}
      <form onSubmit={add} className="flex gap-2">
        <Input value={text} onChange={(e) => setText(e.target.value)} placeholder={placeholder} aria-label={`New ${label.toLowerCase()}`} className={mono ? "font-mono" : ""} />
        <Button type="submit" variant="secondary" disabled={!text.trim()}>Add</Button>
      </form>
    </div>
  )
}
