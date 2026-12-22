"use client"

import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select"
import { useApi } from "@/lib/api"
import type { Project } from "@/lib/types"

const NONE = "none" // the select component can't hold an empty value

export function ProjectSelect({ id, value, onChange, className }: { id?: string; value: string; onChange: (id: string) => void; className?: string }) {
  const { data } = useApi<Project[]>("/projects")
  const list = (data ?? []).filter((p) => p.state === "active" || p.state === "parked" || p.id === value)
  return (
    <Select value={value || NONE} onValueChange={(v) => onChange(v === NONE ? "" : v)}>
      <SelectTrigger id={id} aria-label="Project" className={className ?? "w-full"}><SelectValue /></SelectTrigger>
      <SelectContent>
        <SelectItem value={NONE}>No project</SelectItem>
        {list.map((p) => <SelectItem key={p.id} value={p.id}>{p.name}</SelectItem>)}
      </SelectContent>
    </Select>
  )
}
