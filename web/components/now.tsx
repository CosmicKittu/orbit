"use client"

import { useState } from "react"
import Link from "next/link"
import { CheckIcon, PlayIcon } from "lucide-react"
import { toast } from "sonner"

import { Button } from "@/components/ui/button"
import { send } from "@/lib/api"
import { ago } from "@/lib/format"
import type { Action } from "@/lib/types"

/** The one thing to do now. Never a list. */
export function Now({ action }: { action: Action | null }) {
  const [smallFor, setSmallFor] = useState<string | null>(null)
  const [busy, setBusy] = useState(false)

  if (!action) {
    return (
      <div>
        <p className="text-3xl font-medium tracking-tight sm:text-4xl">Nothing is waiting for you.</p>
        <p className="mt-3 max-w-prose text-muted-foreground">
          Rest counts too. When something comes to mind, put it in the box below. Work in your Git folders shows up here by itself.
        </p>
      </div>
    )
  }

  const small = smallFor === action.key
  async function respond(response: string) {
    if (!action) return
    setBusy(true)
    try {
      await send("POST", "/now/feedback", { key: action.key, response })
      if (response === "done") toast(`Done: ${action.title}`)
      setSmallFor(response === "smaller" ? action.key : null)
    } catch (e) {
      toast.error((e as Error).message)
    } finally {
      setBusy(false)
    }
  }

  const minutes = small ? "2 minutes" : action.estimated ? `about ${action.minutes} minutes` : `try ${action.minutes} minutes`
  const timeText = !action.project_id ? minutes[0].toUpperCase() + minutes.slice(1) : minutes
  return (
    <div>
      <p className="max-w-[24ch] text-3xl leading-[1.15] font-medium tracking-tight text-balance break-words sm:text-[2.6rem]" aria-live="polite">
        {small ? action.small_step : action.title}
      </p>
      <p className="mt-4 text-muted-foreground">
        {action.project_id && <><Link href={`/project/?id=${action.project_id}`} className="text-foreground underline-offset-4 hover:underline">{action.project_name}</Link>, </>}
        <span className="text-time">{timeText}</span>
        {action.started_at && <>, started {ago(action.started_at)}</>}
      </p>
      <p className="mt-1 max-w-prose text-muted-foreground">
        {small ? "That's the whole task. Stop after it if you want to." : action.reason}
      </p>

      <div className="mt-7 flex flex-wrap items-center gap-2">
        {action.started_at ? (
          <>
            {action.kind !== "inbox" && <Button size="lg" onClick={() => respond("done")} disabled={busy}><CheckIcon /> Done</Button>}
            {action.kind === "inbox" && <Button size="lg" asChild><Link href="/ideas/">Sort them</Link></Button>}
            <Button size="lg" variant="ghost" onClick={() => respond("stop")} disabled={busy}>Put it down for now</Button>
          </>
        ) : (
          <>
            <StartButton action={action} busy={busy} onStart={() => respond("start")} />
            {small ? (
              <Button size="lg" variant="secondary" onClick={() => setSmallFor(null)}>Show the full task</Button>
            ) : (
              <Button size="lg" variant="secondary" onClick={() => respond("smaller")} disabled={busy}>I don&apos;t feel like it</Button>
            )}
            <Button size="lg" variant="ghost" className="text-muted-foreground" onClick={() => respond("skip")} disabled={busy}>Skip</Button>
          </>
        )}
      </div>
    </div>
  )
}

function StartButton({ action, busy, onStart }: { action: Action; busy: boolean; onStart: () => void }) {
  if (action.kind === "inbox") return <Button size="lg" asChild><Link href="/ideas/">Start</Link></Button>
  return <Button size="lg" onClick={onStart} disabled={busy}><PlayIcon /> Start</Button>
}
