"use client"

import { useEffect, useState } from "react"
import Link from "next/link"
import { CheckIcon } from "lucide-react"
import { toast } from "sonner"

import { Button } from "@/components/ui/button"
import { Input } from "@/components/ui/input"
import { send } from "@/lib/api"
import type { FocusSession } from "@/lib/types"

/** The running session: one thing, the time left, and two ways out. */
export function Focus({ session, breakIdea }: { session: FocusSession; breakIdea: string }) {
  const now = useNow()
  const [stopping, setStopping] = useState(false)
  const [next, setNext] = useState("")
  const [busy, setBusy] = useState(false)
  const started = new Date(session.started_at).getTime()
  const total = session.planned_minutes * 60
  const spent = Math.max(0, Math.floor((now - started) / 1000))
  const left = Math.max(0, total - spent)
  const over = left === 0
  const practice = session.action_key.startsWith("practice:")
  const link = practice ? `https://leetcode.com/problems/${session.action_key.slice("practice:".length)}/` : null

  useEffect(() => {
    const before = document.title
    document.title = over ? "Time's up · Orbit" : `${Math.ceil(left / 60)} min · Orbit`
    return () => { document.title = before }
  }, [left, over])

  async function run(fn: () => Promise<unknown>) {
    setBusy(true)
    try {
      await fn()
    } catch (e) {
      toast.error((e as Error).message)
    } finally {
      setBusy(false)
    }
  }
  const minutes = Math.floor(spent / 60)
  const rest = () => (minutes >= 15 && breakIdea ? { description: `A real break, if you want one: ${lower(breakIdea)}.`, duration: 12_000 } : undefined)
  const finish = (result?: string) => run(async () => {
    await send("POST", "/focus/end", { outcome: "done", result })
    toast(`Done: ${session.title}`, rest())
  })
  const stop = () => run(async () => {
    await send("POST", "/focus/end", { outcome: "stopped", next_step: next })
    toast(next.trim() ? "Noted. Orbit will show you that when you're back." : "Put down. It'll be here when you're back.", rest())
  })
  const didStep = () => run(async () => {
    await send("POST", "/focus/end", { outcome: "stopped" })
    toast("That counts. Starting is the hard part.")
  })
  const extend = (m: number) => run(() => send("POST", "/focus/extend", { minutes: m }))

  return (
    <div className="flex flex-col-reverse items-start gap-8 sm:flex-row sm:items-center sm:gap-12">
      <div className="min-w-0 flex-1">
        <p className="max-w-[24ch] text-3xl leading-[1.15] font-medium tracking-tight text-balance break-words sm:text-[2.6rem]">{session.title}</p>
        <p className="mt-4 max-w-prose text-muted-foreground">
          {session.project_name && <><Link href={`/project/?id=${session.project_id}`} className="text-foreground underline-offset-4 hover:underline">{session.project_name}</Link>. </>}
          {over
            ? session.goal
              ? "That's what you set out to do. Stop here with a clear conscience, or ride the momentum."
              : "The time you planned is done. Stop here, or keep going if it's flowing."
            : session.goal ? <>Only this. It&apos;s the first step of: {session.goal}</> : "Only this. Everything else is safe in Orbit."}
        </p>
        {link && <p className="mt-1"><a href={link} target="_blank" rel="noreferrer" className="text-primary underline underline-offset-4">Open it on LeetCode</a></p>}

        {stopping ? (
          <form
            onSubmit={(e) => {
              e.preventDefault()
              void stop()
            }}
            className="mt-7 max-w-md"
          >
            <label htmlFor="next-step" className="block">What&apos;s the first thing to do when you come back?</label>
            <p className="mt-0.5 mb-2.5 text-sm text-muted-foreground">A few words now make it much easier to return. You can leave it empty.</p>
            <Input id="next-step" value={next} onChange={(e) => setNext(e.target.value)} autoFocus placeholder="Check why the cookie is missing" />
            <div className="mt-3 flex gap-2">
              <Button type="submit" disabled={busy}>Stop here</Button>
              <Button type="button" variant="ghost" onClick={() => setStopping(false)}>Keep going</Button>
            </div>
          </form>
        ) : (
          <div className="mt-7 flex flex-wrap items-center gap-2">
            {session.goal ? (
              <>
                <Button size="lg" onClick={() => void didStep()} disabled={busy}><CheckIcon /> Did it</Button>
                <Button size="lg" variant="secondary" onClick={() => void extend(20)} disabled={busy}>Keep going for 20 minutes</Button>
              </>
            ) : practice ? (
              <>
                <Button size="lg" onClick={() => void finish("solved")} disabled={busy}><CheckIcon /> Solved it</Button>
                <Button size="lg" variant="secondary" onClick={() => void finish("struggled")} disabled={busy}>Solved it with hints</Button>
                <Button size="lg" variant="secondary" onClick={() => void finish("failed")} disabled={busy}>Read the answer</Button>
              </>
            ) : (
              <Button size="lg" onClick={() => void finish()} disabled={busy}><CheckIcon /> Done</Button>
            )}
            {over && !session.goal && <Button size="lg" variant="secondary" onClick={() => void extend(15)} disabled={busy}>Keep going for 15 minutes</Button>}
            <Button size="lg" variant="ghost" onClick={() => setStopping(true)} disabled={busy}>Stop here</Button>
          </div>
        )}
      </div>
      <Dial fraction={Math.min(1, spent / total)} label={over ? "Time's up" : left >= 60 ? `${Math.ceil(left / 60)} minutes left` : "Less than a minute left"} big={over ? "0" : String(Math.ceil(left / 60))} />
    </div>
  )
}

function lower(s: string) {
  return s ? s[0].toLowerCase() + s.slice(1) : s
}

function useNow() {
  const [now, setNow] = useState(() => Date.now())
  useEffect(() => {
    const t = setInterval(() => setNow(Date.now()), 1000)
    return () => clearInterval(t)
  }, [])
  return now
}

/** One trip around is the planned time. No seconds, so it doesn't nag. */
function Dial({ fraction, label, big }: { fraction: number; label: string; big: string }) {
  const r = 88
  const c = 2 * Math.PI * r
  const angle = fraction * 2 * Math.PI - Math.PI / 2
  return (
    <svg viewBox="0 0 200 200" className="size-40 shrink-0 sm:size-56" role="timer" aria-label={label}>
      <circle cx="100" cy="100" r={r} fill="none" strokeWidth="5" className="stroke-border" />
      <circle cx="100" cy="100" r={r} fill="none" strokeWidth="5" strokeLinecap="round" className="stroke-primary transition-[stroke-dashoffset] duration-1000 ease-linear" strokeDasharray={c} strokeDashoffset={c * (1 - fraction)} transform="rotate(-90 100 100)" />
      <circle cx={100 + r * Math.cos(angle)} cy={100 + r * Math.sin(angle)} r="9" className="fill-time" />
      <text x="100" y="108" textAnchor="middle" className="fill-foreground text-[3.4rem] font-medium tabular-nums">{big}</text>
      <text x="100" y="132" textAnchor="middle" className="fill-muted-foreground text-[0.8rem]">{fraction >= 1 ? "time's up" : "min left"}</text>
    </svg>
  )
}
