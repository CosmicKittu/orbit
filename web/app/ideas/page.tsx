import type { Metadata } from "next"
import { IdeasView } from "@/components/ideas-view"

export const metadata: Metadata = { title: "Ideas" }

export default function Page() {
  return <IdeasView />
}
