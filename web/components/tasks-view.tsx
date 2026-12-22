"use client"

import { useState } from "react"
import { PlusIcon } from "lucide-react"

import { Empty, LoadError, Page, Section, Skeleton } from "@/components/page"
import { TaskDialog, TaskRow } from "@/components/task-row"
import { Button } from "@/components/ui/button"
import { useApi } from "@/lib/api"
import { daysBetween } from "@/lib/format"
import type { Task } from "@/lib/types"

const FEW = 7

export function TasksView() {
  const { data, error } = useApi<Task[]>("/tasks")
  const [adding, setAdding] = useState(false)
  const [all, setAll] = useState(false)
  const open = data?.filter((t) => t.status === "open") ?? []
  const soon = open.filter((t) => t.due_on && daysBetween(new Date(), new Date(t.due_on + "T00:00")) <= 7)
  const rest = open.filter((t) => !soon.includes(t))
  const done = data?.filter((t) => t.status === "done").slice(0, 8) ?? []

  return (
    <Page title="Tasks" intro="You don't have to work through this list. Home picks one for you." actions={<Button onClick={() => setAdding(true)}><PlusIcon /> New task</Button>} narrow>
      <LoadError error={error} />
      {!data && !error && <Skeleton className="h-40" />}
      {data && open.length === 0 && (
        <Empty>No open tasks. Type a thought anywhere with <strong className="font-medium text-foreground">C</strong>, and Orbit will spot the tasks in it.</Empty>
      )}
      {soon.length > 0 && <Section title="This week" className="mb-10"><ul className="divide-y">{soon.map((t) => <TaskRow key={t.id} task={t} />)}</ul></Section>}
      {rest.length > 0 && (
        <Section title={soon.length > 0 ? "Later" : "Open"} className="mb-10">
          <ul className="divide-y">{(all ? rest : rest.slice(0, FEW)).map((t) => <TaskRow key={t.id} task={t} />)}</ul>
          {rest.length > FEW && !all && <Button variant="ghost" className="mt-2 text-muted-foreground" onClick={() => setAll(true)}>Show {rest.length - FEW} more</Button>}
        </Section>
      )}
      {done.length > 0 && <Section title="Finished lately"><ul className="divide-y">{done.map((t) => <TaskRow key={t.id} task={t} />)}</ul></Section>}
      {adding && <TaskDialog onClose={() => setAdding(false)} />}
    </Page>
  )
}
