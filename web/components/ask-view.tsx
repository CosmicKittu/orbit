"use client"

import { useState } from "react"
import Link from "next/link"
import { SparklesIcon } from "lucide-react"
import { toast } from "sonner"

import { useAI } from "@/components/ai"
import { Page } from "@/components/page"
import { hitHref, hitName } from "@/components/timeline-view"
import { Button } from "@/components/ui/button"
import { Input } from "@/components/ui/input"
import { send, useApi } from "@/lib/api"
import { ago } from "@/lib/format"
import type { AIPayload, Hit, Settings } from "@/lib/types"

type Answer = { text: string; by: string; used: number[]; records: Hit[]; preview?: AIPayload }

const examples = ["What did I do this week?", "What can I do in 20 minutes?", "Which projects are closest to completion?", "What did I learn last month?", "What skills have I practiced recently?"]

export function AskView() {
  const { data: settings } = useApi<Settings>("/settings")
  const [question, setQuestion] = useState("")
  const [asked, setAsked] = useState("")
  const [answer, setAnswer] = useState<Answer | null>(null)
  const [busy, setBusy] = useState(false)
  const askAI = useAI()

  async function ask(q: string) {
    if (!q.trim()) return
    setQuestion(q)
    setBusy(true)
    try {
      setAnswer(await send<Answer>("POST", "/ask", { question: q }))
      setAsked(q)
    } catch (e) {
      toast.error((e as Error).message)
    }
    setBusy(false)
  }
  async function deeper() {
    setBusy(true)
    const res = await askAI<Answer>("/ask", { question: asked, ai: true })
    if (res) setAnswer(res)
    setBusy(false)
  }

  const shown = answer?.by ? answer.records.map((h, i) => ({ h, n: i + 1 })).filter((x) => answer.used.includes(x.n)) : answer?.records.slice(0, 8).map((h, i) => ({ h, n: i + 1 }))
  return (
    <Page title="Ask Orbit" intro="Questions about your own history. Orbit answers from what it recorded, and says so when it doesn't know." narrow>
      <form onSubmit={(e) => { e.preventDefault(); void ask(question) }} className="flex gap-2">
        <Input autoFocus value={question} onChange={(e) => setQuestion(e.target.value)} placeholder="When did I last study binary trees?" aria-label="Your question" maxLength={500} className="h-11 text-base" />
        <Button type="submit" className="h-11" disabled={busy || !question.trim()}>Ask</Button>
      </form>
      {!answer && (
        <ul className="mt-6 space-y-1">{examples.map((x) => <li key={x}><button onClick={() => void ask(x)} className="py-1 text-left text-muted-foreground underline-offset-4 hover:text-foreground hover:underline">{x}</button></li>)}</ul>
      )}
      {answer && (
        <div className="mt-10" aria-live="polite">
          <p className="mb-2 text-sm text-muted-foreground">{asked}</p>
          <p className="max-w-prose text-lg whitespace-pre-line">{answer.text || (answer.records.length ? "These records might be what you mean." : "There is nothing about that in your records.")}</p>
          {answer.by && <p className="mt-2 text-sm text-muted-foreground">Written by {answer.by}, from the records below. It can be wrong, so check them.</p>}
          {settings?.ai && !answer.by && (answer.records.length > 0 || answer.text) && (
            <Button variant="ghost" className="mt-3 -ml-3 text-muted-foreground" disabled={busy} onClick={() => void deeper()}><SparklesIcon className={busy ? "animate-pulse" : ""} /> {busy ? "Thinking" : "Answer in full sentences with AI"}</Button>
          )}
          {shown && shown.length > 0 && (
            <ol className="mt-8 space-y-4 border-t pt-6" aria-label="Records">
              {shown.map(({ h, n }) => {
                const href = hitHref(h)
                return (
                  <li key={h.kind + h.ref} className="flex gap-3">
                    <span className="w-6 shrink-0 text-right text-muted-foreground tabular-nums">{n}</span>
                    <div className="min-w-0">
                      {href ? <Link href={href} className="line-clamp-2 break-words underline-offset-4 hover:underline">{h.title}</Link> : <p className="line-clamp-2 break-words">{h.title}</p>}
                      <p className="text-sm text-muted-foreground">{[hitName(h.kind), h.project_name, ago(h.at)].filter(Boolean).join(", ")}</p>
                    </div>
                  </li>
                )
              })}
            </ol>
          )}
        </div>
      )}
    </Page>
  )
}
