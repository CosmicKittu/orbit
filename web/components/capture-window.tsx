"use client"

import { CaptureBox } from "@/components/capture"

/** Opened by the shortcut on systems without kdialog. Closes itself when it can. */
export function CaptureWindow() {
  return (
    <main className="mx-auto flex min-h-dvh max-w-xl flex-col justify-center p-4">
      <h1 className="mb-3 font-medium">Get it out of your head</h1>
      <CaptureBox autoFocus tall onSaved={() => setTimeout(() => window.close(), 700)} />
    </main>
  )
}
