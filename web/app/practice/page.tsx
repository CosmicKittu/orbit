import type { Metadata } from "next"
import { PracticeView } from "@/components/practice-view"

export const metadata: Metadata = { title: "LeetCode" }

export default function Page() {
  return <PracticeView />
}
