"use client"

import { useState } from "react"
import { toast } from "sonner"

import { KeyField } from "@/components/integrations-view"
import { Section } from "@/components/page"
import { NumberField } from "@/components/settings-view"
import { Field } from "@/components/task-row"
import { Button } from "@/components/ui/button"
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select"
import { Switch } from "@/components/ui/switch"
import { useApi } from "@/lib/api"
import { ago } from "@/lib/format"
import type { AIRequest, AIStatus, Settings, Status } from "@/lib/types"

type Save = (body: Partial<Settings>, done?: string) => Promise<boolean>

export function AISettings({ settings, save }: { settings: Settings; save: Save }) {
  const { data: ai } = useApi<AIStatus>("/ai")
  const { data: status } = useApi<Status>("/status")
  const [live, setLive] = useState<string[] | null>(null)
  if (!ai || !status) return null
  const provider = ai.providers.find((p) => p.name === settings.ai_provider) ?? ai.providers[0]
  const hasKey = status.keys[provider.name]
  const models = [...new Set([settings.ai_model || provider.models[0], ...(live ?? provider.models)])]
  async function load() {
    try {
      setLive(await fetchModels(provider.name))
    } catch (e) {
      toast.error((e as Error).message)
    }
  }
  return (
    <Section title="AI, if you want it">
      <p className="mb-5 max-w-prose text-muted-foreground">Everything in Orbit works without this. With it, Orbit can sort messy thoughts better, cut a task into smaller steps, suggest milestones, and answer questions in full sentences. It can only suggest. You decide what is kept.</p>
      <div role="group" aria-label="AI service" className="mb-5 flex gap-1">
        {ai.providers.map((p) => (
          <Button key={p.name} variant={p.name === provider.name ? "secondary" : "ghost"} aria-pressed={p.name === provider.name} onClick={() => { setLive(null); void save({ ai_provider: p.name }, `${p.label} is chosen, and off until you turn it on.`) }}>{p.label}</Button>
        ))}
      </div>
      <div className="mb-5 max-w-prose border-l-2 border-time pl-4">
        <p className="font-medium">What {provider.label} does with what you send</p>
        <ul className="mt-1.5 list-disc space-y-1 pl-5">{provider.terms.map((t) => <li key={t}>{t}</li>)}</ul>
        <p className="mt-2 text-sm text-muted-foreground">{provider.limits} <a href={provider.terms_url} target="_blank" rel="noreferrer" className="underline underline-offset-4">Read the full terms</a></p>
      </div>
      <div className="mb-5">
        <p className="mb-2">{hasKey ? null : <>Get a free key at <a href={provider.key_url} target="_blank" rel="noreferrer" className="underline underline-offset-4">{provider.key_url.replace("https://", "")}</a> and paste it here.</>}</p>
        <KeyField key={provider.name} name={provider.name} label={`Your ${provider.label} key`} saved={hasKey} placeholder="Key" />
      </div>
      <label className="flex items-center gap-3">
        <Switch checked={settings.ai} disabled={!hasKey && !settings.ai} onCheckedChange={(on) => void save({ ai: on }, on ? `${provider.label} is on.` : "AI is off.")} /> I&apos;ve read this. Use {provider.label}
      </label>
      {settings.ai && (
        <div className="mt-6 space-y-5">
          <label className="flex items-center gap-3">
            <Switch checked={settings.ai_preview} onCheckedChange={(v) => void save({ ai_preview: v })} /> Show me what will be sent, every time
          </label>
          <label className="flex items-center gap-3">
            <Switch checked={settings.ai_auto_sort} onCheckedChange={(v) => void save({ ai_auto_sort: v })} /> Sort new thoughts on its own, without showing me first
          </label>
          <Field id="model" label="Model" hint="Free models come and go. If one stops working, load the list and choose another.">
            <div className="flex gap-2">
              <Select value={models[0]} onValueChange={(v) => void save({ ai_model: v })}>
                <SelectTrigger id="model" className="min-w-0 flex-1"><SelectValue /></SelectTrigger>
                <SelectContent>{models.map((m) => <SelectItem key={m} value={m}>{m}</SelectItem>)}</SelectContent>
              </Select>
              <Button variant="secondary" onClick={() => void load()}>Load the list</Button>
            </div>
          </Field>
          <div className="grid gap-5 sm:grid-cols-2">
            <NumberField id="ai-req" label="Most requests a day" hint={`${ai.requests_today} today`} value={settings.ai_requests} min={0} max={1000} onSave={(n) => save({ ai_requests: n })} />
            <NumberField id="ai-tok" label="Most tokens a day" hint={`${ai.tokens_today.toLocaleString()} today. A token is about four letters.`} value={settings.ai_tokens} min={0} max={5_000_000} onSave={(n) => save({ ai_tokens: n })} />
          </div>
        </div>
      )}
      <Log />
    </Section>
  )
}

async function fetchModels(provider: string): Promise<string[]> {
  const res = await fetch(`/api/v1/ai/models?provider=${provider}`)
  const data = await res.json()
  if (!res.ok) throw new Error(data.error?.message ?? "The list can't be loaded.")
  return data
}

function Log() {
  const [open, setOpen] = useState(false)
  const { data } = useApi<AIRequest[]>(open ? "/ai/requests" : null)
  return (
    <details className="mt-6" onToggle={(e) => setOpen(e.currentTarget.open)}>
      <summary className="w-fit cursor-pointer text-muted-foreground hover:text-foreground">What was sent before</summary>
      {data?.length === 0 && <p className="mt-3">Nothing has been sent.</p>}
      <ul className="mt-3 space-y-3">
        {data?.map((r) => (
          <li key={r.id}>
            <details>
              <summary className="cursor-pointer">{r.purpose[0].toUpperCase() + r.purpose.slice(1)}, {ago(r.at)}{r.error && <span className="text-muted-foreground">. {r.error}</span>}</summary>
              <pre tabIndex={0} className="mt-2 max-h-60 overflow-auto rounded-md bg-muted p-3 font-mono text-xs whitespace-pre-wrap">{r.sent}{r.answer && `\n\nAnswer:\n${r.answer}`}</pre>
            </details>
          </li>
        ))}
      </ul>
      <p className="mt-3 text-sm text-muted-foreground">Kept for 30 days, on this computer only.</p>
    </details>
  )
}

