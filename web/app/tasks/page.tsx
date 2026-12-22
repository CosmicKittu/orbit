import type { Metadata } from "next"
import { TasksView } from "@/components/tasks-view"

export const metadata: Metadata = { title: "Tasks" }

export default function Page() {
  return <TasksView />
}
