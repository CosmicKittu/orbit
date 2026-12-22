"use client"

import { createContext, useCallback, useContext, useRef, useState } from "react"
import { SparklesIcon } from "lucide-react"
import { toast } from "sonner"

import { Button } from "@/components/ui/button"
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from "@/components/ui/dialog"
import { send, useApi } from "@/lib/api"
import type { AIPayload, Settings } from "@/lib/types"

type Ask = <T extends { preview?: AIPayload }>(path: string, body: object) => Promise<T | null>

const Context = createContext<Ask>(async () => null)

/** Sends something to the AI service, after showing it when you want that. */
export const useAI = () => useContext(Context)

export function AIProvider({ children }: { children: React.ReactNode }) {
  const [preview, setPreview] = useState<AIPayload | null>(null)
  const decide = useRef<(yes: boolean) => void>(() => {})
  const ask = useCallback<Ask>(async (path, body) => {
    try {
      let res = await send<{ preview?: AIPayload }>("POST", path, body)
      if (res.preview) {
        const payload = res.preview
        const yes = await new Promise<boolean>((resolve) => {
          decide.current = resolve
          setPreview(payload)
        })
        setPreview(null)
        if (!yes) return null
        res = await send("POST", path, { ...body, agreed: true })
      }
      return res as never
    } catch (e) {
      toast.error((e as Error).message)
      return null
    }
  }, [])
  return (
    <Context.Provider value={ask}>
      {children}
      <Dialog open={preview !== null} onOpenChange={(v) => !v && decide.current(false)}>
        <DialogContent className="sm:max-w-xl">
          <DialogHeader>
            <DialogTitle>Send this to {preview?.label}?</DialogTitle>
            <DialogDescription>This is everything that leaves your computer. Orbit already removed what looks like a secret, an email address or a phone number, but it can miss things.</DialogDescription>
          </DialogHeader>
          <pre tabIndex={0} aria-label="What will be sent" className="max-h-72 overflow-auto rounded-md bg-muted p-3 font-mono text-xs break-words whitespace-pre-wrap">{preview && readable(preview)}</pre>
          <DialogFooter>
            <Button variant="ghost" onClick={() => decide.current(false)}>Don&apos;t send</Button>
            <Button onClick={() => decide.current(true)}>Send</Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>
    </Context.Provider>
  )
}

function readable(p: AIPayload) {
  return p.messages.map((m) => {
    if (m.role !== "user") return `Instructions:\n${m.content}`
    try {
      return `Your data:\n${JSON.stringify(JSON.parse(m.content), null, 2)}`
    } catch {
      return `Your data:\n${m.content}`
    }
  }).reverse().join("\n\n")
}

/** A button that only exists while AI is turned on. */
export function AIButton<T>({ job, id, onResult, children, size = "sm" }: { job: string; id: string; onResult: (r: T & { by?: string }) => void; children: React.ReactNode; size?: "sm" | "default" }) {
  const { data: settings } = useApi<Settings>("/settings")
  const ask = useAI()
  const [busy, setBusy] = useState(false)
  if (!settings?.ai) return null
  return (
    <Button
      type="button" size={size} variant="ghost" className="text-muted-foreground" disabled={busy}
      onClick={async () => {
        setBusy(true)
        const res = await ask<T & { by?: string; preview?: AIPayload }>(`/ai/${job}`, { id })
        setBusy(false)
        if (res) onResult(res)
      }}
    >
      <SparklesIcon className={busy ? "animate-pulse" : ""} /> {busy ? "Thinking" : children}
    </Button>
  )
}
