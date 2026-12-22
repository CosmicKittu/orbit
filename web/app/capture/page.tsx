import type { Metadata } from "next"
import { CaptureWindow } from "@/components/capture-window"

export const metadata: Metadata = { title: "Save a thought" }

export default function Page() {
  return <CaptureWindow />
}
