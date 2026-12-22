"use client"

import { useState } from "react"
import Link from "next/link"
import { PlayIcon } from "lucide-react"
import { toast } from "sonner"

import { Button } from "@/components/ui/button"
import { send } from "@/lib/api"
import type { Action } from "@/lib/types"

/** The one thing to do now. Never a list. */
export function Now({ action, breakIdea, gentle }: { action: Action | null; breakIdea: string; gentle?: boolean }) {
  // Which action was made small or set aside, so a new one starts fresh.
  const [choice, setChoice] = useState<{ key: string; mode: "small" | "full" | "break" } | null>(null)
  const [busy, setBusy] = useState(false)

  if (!action) {
    return (
      <div>
        <p className="text-3xl font-medium tracking-tight sm:text-4xl">Nothing is waiting for you.</p>
        <p className="mt-3 max-w-prose text-muted-foreground">Rest counts too. When something comes to mind, put it in the box below.</p>
      </div>
    )
  }

  const mode = choice?.key === action.key ? choice.mode : gentle ? "small" : "full"
  const small = mode === "small"

  async function respond(response: string, minutes?: number) {
    if (!action) return
    setBusy(true)
    try {
      await send("POST", "/now/feedback", { key: action.key, response, minutes, step: response === "start" && small ? action.small_step : undefined })
      if (response === "smaller") setChoice({ key: action.key, mode: "small" })
    } catch (e) {
      toast.error((e as Error).message)
    } finally {
      setBusy(false)
    }
  }

  if (mode === "break") {
    return (
      <div>
        <p className="max-w-[24ch] text-3xl leading-[1.15] font-medium tracking-tight text-balance sm:text-[2.6rem]">{breakIdea || "Take a short break."}</p>
        <p className="mt-4 max-w-prose text-muted-foreground">Not wanting to is information, not a failure. A few minutes away from a screen helps more than scrolling does.</p>
        <div className="mt-7 flex flex-wrap gap-2">
          <Button size="lg" variant="secondary" onClick={() => setChoice({ key: action.key, mode: "small" })}>I&apos;m back</Button>
          <Button size="lg" variant="ghost" className="text-muted-foreground" onClick={() => void respond("skip")} disabled={busy}>Suggest something else</Button>
        </div>
      </div>
    )
  }

  const minutes = small ? "2 minutes" : action.estimated ? `about ${action.minutes} minutes` : `try ${action.minutes} minutes`
  const where = action.project_id
    ? <><Link href={`/project/?id=${action.project_id}`} className="text-foreground underline-offset-4 hover:underline">{action.project_name}</Link>, </>
    : action.project_name ? <><span className="text-foreground">{action.project_name}</span>, </> : null

  function start() {
    // Open the page inside the click, or the browser blocks it.
    if (action?.url) window.open(action.url, "_blank", "noopener")
    void respond("start", small ? 2 : action?.minutes)
  }

  return (
    <div>
      <p className="max-w-[24ch] text-3xl leading-[1.15] font-medium tracking-tight text-balance break-words sm:text-[2.6rem]" aria-live="polite">
        {small ? action.small_step : action.title}
      </p>
      <p className="mt-4 text-muted-foreground">
        {where}<span className="text-time">{where ? minutes : minutes[0].toUpperCase() + minutes.slice(1)}</span>
      </p>
      <p className="mt-1 max-w-prose text-muted-foreground">
        {small ? "That's the whole task. You're allowed to stop right after it." : action.reason}
      </p>
      <div className="mt-7 flex flex-wrap items-center gap-2">
        {action.kind === "inbox"
          ? <Button size="lg" asChild><Link href="/ideas/">Start</Link></Button>
          : <Button size="lg" onClick={start} disabled={busy}><PlayIcon /> {small ? "Start, just 2 minutes" : "Start"}</Button>}
        {small
          ? <Button size="lg" variant="secondary" onClick={() => setChoice({ key: action.key, mode: "break" })}>Not even that</Button>
          : <Button size="lg" variant="secondary" onClick={() => void respond("smaller")} disabled={busy}>I don&apos;t feel like it</Button>}
        {small
          ? <Button size="lg" variant="ghost" className="text-muted-foreground" onClick={() => setChoice({ key: action.key, mode: "full" })}>Show the full task</Button>
          : <Button size="lg" variant="ghost" className="text-muted-foreground" onClick={() => void respond("skip")} disabled={busy}>Skip</Button>}
      </div>
    </div>
  )
}
