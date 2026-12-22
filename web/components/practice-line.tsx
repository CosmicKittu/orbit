"use client"

import Link from "next/link"
import { toast } from "sonner"

import { Button } from "@/components/ui/button"
import { send } from "@/lib/api"
import type { Home } from "@/lib/types"

export function WeekDots({ done, planned }: { done: number; planned: number }) {
  return (
    <span role="img" aria-label={`${done} of ${planned} planned problems this week`} className="flex gap-1.5">
      {Array.from({ length: Math.max(planned, done) }, (_, i) => <span key={i} className={`size-2.5 rounded-full ${i < done ? "bg-primary" : "border border-input"}`} />)}
    </span>
  )
}

export function startProblem(slug: string, minutes: number, step?: string) {
  window.open(`https://leetcode.com/problems/${slug}/`, "_blank", "noopener")
  void send("POST", "/now/feedback", { key: `practice:${slug}`, response: "start", minutes, step }).catch((e: Error) => toast.error(e.message))
}

/** One quiet line about practice, for days when the main suggestion is something else. */
export function PracticeLine({ data }: { data: Home["practice"] }) {
  if (!data.enabled) return null
  const reached = data.this_week >= data.per_week
  const problem = data.due ?? data.next
  return (
    <div className="mt-5 flex flex-wrap items-center gap-x-4 gap-y-2 px-4">
      <Link href="/practice/" className="font-medium underline-offset-4 hover:underline">LeetCode</Link>
      <WeekDots done={data.this_week} planned={data.per_week} />
      <p className="min-w-0 text-muted-foreground">
        {reached ? "That's your plan for the week. Anything more is a bonus." : data.today ? "One solved today. That's enough." : problem ? <>{data.due ? "Worth another look: " : "Next up: "}<span className="text-foreground">{problem.title}</span>{problem.difficulty && `, ${problem.difficulty}`}</> : "You've been through the whole path."}
      </p>
      {!reached && !data.today && problem && <Button size="sm" variant="secondary" onClick={() => startProblem(problem.slug, 25)}>Try it</Button>}
    </div>
  )
}
