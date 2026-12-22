"use client"

import { useState } from "react"
import { XIcon } from "lucide-react"
import { toast } from "sonner"

import { AISettings } from "@/components/ai-settings"
import { LoadError, Page, Section, Skeleton } from "@/components/page"
import { Field } from "@/components/task-row"
import { Button } from "@/components/ui/button"
import { Input } from "@/components/ui/input"
import { Switch } from "@/components/ui/switch"
import { send, useApi } from "@/lib/api"
import { clock, plural } from "@/lib/format"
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
          <div className="mt-4 flex flex-wrap gap-2">
            <Button variant="secondary" asChild><a href="/api/v1/export" download>Download everything as JSON</a></Button>
            <Button variant="secondary" asChild><a href="/api/v1/export.csv" download>Activity as CSV</a></Button>
          </div>
          <Wipe />
        </Section>
      )}
    </Page>
  )
}

function Wipe() {
  const [text, setText] = useState("")
  async function wipe(e: React.FormEvent) {
    e.preventDefault()
    try {
      await send("POST", "/wipe", { confirm: text.trim().toLowerCase() })
      localStorage.clear()
      setText("")
      toast("Everything is deleted.")
    } catch (err) {
      toast.error((err as Error).message)
    }
  }
  return (
    <details className="mt-8">
      <summary className="w-fit cursor-pointer text-muted-foreground hover:text-foreground">Delete everything</summary>
      <p className="mt-3 max-w-prose">This deletes all projects, tasks, thoughts, activity, saved keys and backups on this computer. It can&apos;t be undone. Your Git repositories are not touched.</p>
      <form onSubmit={wipe} className="mt-3 flex max-w-md gap-2">
        <Input value={text} onChange={(e) => setText(e.target.value)} placeholder="delete everything" aria-label='Type "delete everything" to confirm' />
        <Button type="submit" variant="destructive" disabled={text.trim().toLowerCase() !== "delete everything"}>Delete</Button>
      </form>
    </details>
  )
}

function Tracking({ settings, save }: { settings: Settings; save: (body: Partial<Settings>, done?: string) => Promise<boolean> }) {
  const paused = settings.paused_until !== null && new Date(settings.paused_until) > new Date()
  const change = (method: "POST" | "DELETE", body?: object) => send(method, "/pause", body).catch((e: Error) => { toast.error(e.message) })
  return (
    <Section title="Tracking">
      <div className="flex flex-wrap items-center gap-3">
        {paused ? (
          <><p>Paused until {clock(settings.paused_until!)}.</p><Button variant="secondary" onClick={() => void change("DELETE")}>Track again</Button></>
        ) : (
          <><Button variant="secondary" onClick={() => void change("POST", { minutes: 60 })}>Pause for an hour</Button><Button variant="ghost" onClick={() => void change("POST", { minutes: 720 })}>For 12 hours</Button></>
        )}
      </div>
      <p className="mt-2 max-w-prose text-sm text-muted-foreground">It starts again by itself, so you can&apos;t forget it. App use during a pause is never read. Commits you make then still show up later, because Git keeps them.</p>
      <label className="mt-5 flex items-center gap-3">
        <Switch checked={settings.app_tracking} onCheckedChange={(app_tracking) => void save({ app_tracking })} /> Count time in apps, through ActivityWatch
      </label>
      <p className="mt-6 mb-3">Apps Orbit should never record</p>
      <EditableList items={settings.excluded_apps} placeholder="org.keepassxc.KeePassXC" label="App" mono onChange={(excluded_apps) => save({ excluded_apps })} />
    </Section>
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
          <NumberField id="keep" label="Days to keep raw activity" hint="0 keeps it for ever. Tasks and thoughts always stay." value={settings.keep_days} min={0} max={3650} onSave={(keep_days) => save({ keep_days })} />
          <NumberField id="quiet" label="Days until a project counts as quiet" value={settings.quiet_after_days} min={3} max={365} onSave={(quiet_after_days) => save({ quiet_after_days })} />
        </div>
        <label className="mt-5 flex items-center gap-3">
          <Switch checked={settings.practice} onCheckedChange={(practice) => void save({ practice })} /> Suggest LeetCode practice
        </label>
        <label className="mt-3 flex items-center gap-3">
          <Switch checked={settings.focus_bell} onCheckedChange={(focus_bell) => void save({ focus_bell })} /> Notify me once when a focus session&apos;s time is up
        </label>
      </Section>
      <AISettings settings={settings} save={save} />
      <Tracking settings={settings} save={save} />
      <Section title="What counts as learning">
        <p className="mb-4 max-w-prose text-muted-foreground">Used by the browser extension. Pages anywhere else are never sent to Orbit.</p>
        <details>
          <summary className="w-fit cursor-pointer hover:text-primary">{plural(settings.learning_sites.length, "site")}</summary>
          <div className="mt-3"><EditableList items={settings.learning_sites} placeholder="go.dev" label="Site" mono onChange={(learning_sites) => save({ learning_sites })} /></div>
        </details>
        <details className="mt-3">
          <summary className="w-fit cursor-pointer hover:text-primary">{plural(settings.learning_words.length, "word")} that make a YouTube video count</summary>
          <div className="mt-3"><EditableList items={settings.learning_words} placeholder="tutorial" label="Word" onChange={(learning_words) => save({ learning_words })} /></div>
        </details>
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
