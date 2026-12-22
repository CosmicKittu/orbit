"use client"

import { useEffect, useRef, useState } from "react"
import { CornerDownLeftIcon } from "lucide-react"
import { toast } from "sonner"

import { Button } from "@/components/ui/button"
import { capture } from "@/lib/outbox"
import { plural } from "@/lib/format"
import { cn } from "@/lib/utils"

/**
 * The brain dump. Enter saves, Shift+Enter adds a line. The words stay in the
 * box until they are safe somewhere.
 */
export function CaptureBox({ autoFocus, onSaved, tall, className }: { autoFocus?: boolean; onSaved?: () => void; tall?: boolean; className?: string }) {
  const [body, setBody] = useState("")
  const [busy, setBusy] = useState(false)
  const ref = useRef<HTMLTextAreaElement>(null)

  useEffect(() => {
    if (autoFocus) ref.current?.focus()
  }, [autoFocus])

  async function save() {
    if (!body.trim() || busy) return
    setBusy(true)
    let saved = false
    try {
      const result = await capture(body)
      saved = true
      setBody("")
      if (!result) toast("Saved in this browser. It moves to Orbit when it's running again.")
      else if (result.suggestions.length > 1) toast(`Saved. Orbit sees ${plural(result.suggestions.length, "separate thought")} in it.`)
      else toast("Saved.")
    } catch (e) {
      toast.error((e as Error).message)
    } finally {
      setBusy(false)
      if (saved && onSaved) onSaved()
      else ref.current?.focus()
    }
  }

  return (
    <form
      onSubmit={(e) => {
        e.preventDefault()
        void save()
      }}
      className={cn("flex items-end gap-2 rounded-lg border bg-card p-1.5 pl-4 transition-colors focus-within:border-input", className)}
    >
      <textarea
        ref={ref}
        value={body}
        onChange={(e) => setBody(e.target.value)}
        onKeyDown={(e) => {
          if (e.key === "Enter" && !e.shiftKey && !e.nativeEvent.isComposing) {
            e.preventDefault()
            void save()
          }
        }}
        rows={tall ? 5 : 1}
        aria-label="What's on your mind?"
        placeholder="What's on your mind? Messy is fine."
        className="field-sizing-content max-h-60 min-h-9 flex-1 resize-none bg-transparent py-1.5 outline-none placeholder:text-muted-foreground"
      />
      <Button type="submit" variant="ghost" size="sm" disabled={!body.trim() || busy}>
        Save <CornerDownLeftIcon className="opacity-60" />
      </Button>
    </form>
  )
}
