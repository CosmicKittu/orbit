"use client"

import { toast } from "sonner"

import { send } from "@/lib/api"
import type { EnergyLevel } from "@/lib/types"
import { cn } from "@/lib/utils"

const levels: { level: EnergyLevel; label: string }[] = [{ level: "low", label: "Low" }, { level: "medium", label: "Medium" }, { level: "high", label: "High" }]

/** Optional. Changes what is suggested for a few hours, then forgets itself. */
export function EnergyPicker({ value }: { value: EnergyLevel | null }) {
  return (
    <div role="group" aria-label="Your energy right now" className="flex items-center gap-1 text-sm">
      <span className="mr-1.5 text-muted-foreground">Energy</span>
      {levels.map(({ level, label }) => {
        const on = value === level
        return (
          <button
            key={level}
            aria-pressed={on}
            title={on ? "Press again to clear" : undefined}
            onClick={() => void send("PUT", "/energy", { level: on ? "" : level }).catch((e: Error) => toast.error(e.message))}
            className={cn("rounded-full px-3 py-1 transition-colors", on ? "bg-primary text-primary-foreground" : "text-muted-foreground hover:bg-accent hover:text-foreground")}
          >
            {label}
          </button>
        )
      })}
    </div>
  )
}
