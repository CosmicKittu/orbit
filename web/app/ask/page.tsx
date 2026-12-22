import type { Metadata } from "next"
import { AskView } from "@/components/ask-view"

export const metadata: Metadata = { title: "Ask Orbit" }

export default function Page() {
  return <AskView />
}
