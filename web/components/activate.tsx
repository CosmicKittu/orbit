"use client"

import { createContext, use, useCallback, useMemo, useState } from "react"
import { toast } from "sonner"

import { Button } from "@/components/ui/button"
import { Dialog, DialogContent, DialogDescription, DialogHeader, DialogTitle } from "@/components/ui/dialog"
import { ApiError, send, useApi } from "@/lib/api"
import type { Project } from "@/lib/types"

type Activate = {
  /** Makes a project active, asking which one to park when places are full. */
  activate: (p: Project) => Promise<void>
  ask: (p: Project) => void
}

const Context = createContext<Activate | null>(null)

export function useActivate() {
  const value = use(Context)
  if (!value) throw new Error("ActivateProvider is missing")
  return value
}

export function ActivateProvider({ children }: { children: React.ReactNode }) {
  const [wanted, setWanted] = useState<Project | null>(null)
  const { data } = useApi<Project[]>(wanted ? "/projects" : null)
  const mine = data?.filter((p) => p.state === "active" && p.state_source === "user") ?? []

  const activate = useCallback(async (p: Project) => {
    try {
      await send("PATCH", `/projects/${p.id}`, { state: "active" })
    } catch (e) {
      if (e instanceof ApiError && e.code === "active_limit") setWanted(p)
      else toast.error((e as Error).message)
    }
  }, [])
  const value = useMemo(() => ({ activate, ask: setWanted }), [activate])

  async function swap(out: Project) {
    if (!wanted) return
    try {
      await send("PATCH", `/projects/${out.id}`, { state: "parked" })
      await send("PATCH", `/projects/${wanted.id}`, { state: "active" })
      toast(`${out.name} is parked. ${wanted.name} is active.`)
      setWanted(null)
    } catch (e) {
      toast.error((e as Error).message)
    }
  }

  return (
    <Context value={value}>
      {children}
      <Dialog open={wanted !== null} onOpenChange={(v) => !v && setWanted(null)}>
        <DialogContent>
          <DialogHeader>
            <DialogTitle>Which one can wait?</DialogTitle>
            <DialogDescription>Your active places are full. Parking keeps everything, and you can bring it back any time.</DialogDescription>
          </DialogHeader>
          <div className="grid gap-2">
            {mine.map((p) => <Button key={p.id} variant="secondary" className="justify-start" onClick={() => void swap(p)}>Park {p.name}</Button>)}
          </div>
          <Button variant="ghost" onClick={() => setWanted(null)}>Keep {wanted?.name} parked</Button>
        </DialogContent>
      </Dialog>
    </Context>
  )
}
