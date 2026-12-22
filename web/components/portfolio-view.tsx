"use client"

import { useState } from "react"
import Link from "next/link"
import { toast } from "sonner"

import { Empty, LoadError, Page, Skeleton } from "@/components/page"
import { Button } from "@/components/ui/button"
import { useApi } from "@/lib/api"
import type { Project } from "@/lib/types"

export function PortfolioView() {
  const { data, error } = useApi<Project[]>("/projects")
  const [chosen, setChosen] = useState<string[]>([])
  const { data: text } = useApi<{ markdown: string }>(chosen.length ? `/portfolio?${chosen.map((id) => `id=${id}`).join("&")}` : null)
  const list = data?.filter((p) => p.state !== "noticed") ?? []
  const thin = list.filter((p) => chosen.includes(p.id) && !p.outcome && !p.problem && !p.why)
  const markdown = chosen.length ? (text?.markdown ?? "") : ""

  function download() {
    const url = URL.createObjectURL(new Blob([markdown], { type: "text/markdown" }))
    Object.assign(document.createElement("a"), { href: url, download: "portfolio.md" }).click()
    setTimeout(() => URL.revokeObjectURL(url), 1000)
  }
  return (
    <Page title="Portfolio" intro="Writes up the projects you pick, from your own words and what you finished. Nothing leaves this computer until you share it." narrow>
      <LoadError error={error} />
      {!data && !error && <Skeleton className="h-40" />}
      {data && list.length === 0 && <Empty>Your active, parked and completed projects can be written up here.</Empty>}
      {list.length > 0 && (
        <fieldset>
          <legend className="mb-3 font-medium">Which projects?</legend>
          <div className="space-y-1">
            {list.map((p) => (
              <label key={p.id} className="flex items-center gap-3 py-1">
                <input type="checkbox" className="size-4 accent-primary" checked={chosen.includes(p.id)} onChange={(e) => setChosen(e.target.checked ? [...chosen, p.id] : chosen.filter((x) => x !== p.id))} />
                <span className="min-w-0 truncate">{p.name}</span>
              </label>
            ))}
          </div>
        </fieldset>
      )}
      {thin.length > 0 && <p className="mt-6 text-muted-foreground">There is little to say about {thin.map((p, i) => <span key={p.id}>{i > 0 && ", "}<Link href={`/project/?id=${p.id}`} className="text-foreground underline underline-offset-4">{p.name}</Link></span>)} yet. Two lines about why you made it help the most.</p>}
      {markdown && (
        <div className="mt-8">
          <pre aria-label="Your portfolio" tabIndex={0} className="max-h-[32rem] overflow-auto rounded-lg bg-card p-4 font-mono text-sm whitespace-pre-wrap">{markdown}</pre>
          <div className="mt-4 flex gap-2">
            <Button onClick={download}>Download as Markdown</Button>
            <Button variant="secondary" onClick={() => void navigator.clipboard.writeText(markdown).then(() => toast("Copied."), () => toast.error("The browser didn't allow copying."))}>Copy</Button>
          </div>
        </div>
      )}
    </Page>
  )
}
