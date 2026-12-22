import type { Metadata } from "next"
import { LearningView } from "@/components/learning-view"

export const metadata: Metadata = { title: "Learning" }

export default function Page() {
  return <LearningView />
}
