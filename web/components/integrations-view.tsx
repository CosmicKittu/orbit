"use client"

import { useState } from "react"
import Link from "next/link"
import { RefreshCwIcon } from "lucide-react"
import { toast } from "sonner"

import { LoadError, Page, Section, Skeleton } from "@/components/page"
import { Button } from "@/components/ui/button"
import { Input } from "@/components/ui/input"
import { send, useApi } from "@/lib/api"
import { ago, plural } from "@/lib/format"
import type { Repository, Settings, Status } from "@/lib/types"

export function IntegrationsView() {
  const { data, error } = useApi<Status>("/status", 15_000)
  const problems = data?.jobs.filter((j) => j.last_error) ?? []
  return (
    <Page title="Integrations" intro="Where Orbit learns about your work, and whether it's getting through." narrow>
      <LoadError error={error} />
      {!data && !error && <Skeleton className="h-40" />}
      {data && <div className="space-y-14"><Git git={data.integrations.git} /><LeetCode status={data.integrations.leetcode} /></div>}
      {problems.length > 0 && (
        <Section title="Background problems" className="mt-12">
          <ul className="space-y-3">{problems.map((j) => <li key={j.name}><span className="font-medium">{j.name}</span><p className="text-sm break-words text-destructive">{j.last_error.split("\n")[0]}</p></li>)}</ul>
        </Section>
      )}
    </Page>
  )
}

function StatusLine({ ok, enabled, children }: { ok: boolean; enabled: boolean; children: React.ReactNode }) {
  return (
    <p className="flex items-baseline gap-2.5">
      <span aria-hidden className={`size-2 shrink-0 translate-y-[-1px] rounded-full ${!enabled ? "bg-input" : ok ? "bg-primary" : "bg-time"}`} />
      <span>{children}</span>
    </p>
  )
}

function Git({ git }: { git: Status["integrations"]["git"] }) {
  const { data: repos } = useApi<Repository[]>("/repositories")
  const [busy, setBusy] = useState(false)
  const [all, setAll] = useState(false)
  async function scan() {
    setBusy(true)
    await send("POST", "/scan").then(() => toast("Up to date."), (e: Error) => toast.error(e.message))
    setBusy(false)
  }
  const list = repos ?? []
  return (
    <Section title="Git" aside={git.last_scan_at && `Checked ${ago(git.last_scan_at)}`}>
      <StatusLine ok={git.ok && !git.message} enabled={git.enabled}>{git.message || (git.last_scan_at ? `Watching ${plural(git.repositories, "repository", "repositories")}.` : "Looking for repositories.")}</StatusLine>
      <div className="mt-4 flex gap-2">
        <Button variant="secondary" onClick={() => void scan()} disabled={busy || !git.enabled}><RefreshCwIcon className={busy ? "animate-spin" : ""} /> Check now</Button>
        <Button variant="ghost" asChild><Link href="/settings/">Choose folders</Link></Button>
      </div>
      {list.length > 0 && (
        <ul className="mt-6 divide-y border-y">{(all ? list : list.slice(0, 8)).map((r) => <RepoRow key={r.id} repo={r} />)}</ul>
      )}
      {list.length > 8 && !all && <Button variant="ghost" className="mt-2 text-muted-foreground" onClick={() => setAll(true)}>Show {list.length - 8} more</Button>}
    </Section>
  )
}

function LeetCode({ status }: { status: Status["integrations"]["leetcode"] }) {
  const { data: settings } = useApi<Settings>("/settings")
  const [name, setName] = useState<string | null>(null)
  const [busy, setBusy] = useState(false)
  async function save(e: React.FormEvent) {
    e.preventDefault()
    setBusy(true)
    try {
      if (name !== null) await send("PATCH", "/settings", { leetcode_username: name })
      const s = await send<Status["integrations"]["leetcode"]>("POST", "/practice/sync")
      if (s.ok) toast("Your solved problems are up to date.")
      setName(null)
    } catch (err) {
      toast.error((err as Error).message)
    } finally {
      setBusy(false)
    }
  }
  return (
    <Section title="LeetCode" aside={status.last_sync_at && `Checked ${ago(status.last_sync_at)}`}>
      <StatusLine ok={status.ok} enabled={status.enabled}>{status.message || (status.enabled ? "Bringing in the problems you solve." : "Not connected.")}</StatusLine>
      <form onSubmit={save} className="mt-4 flex max-w-md gap-2">
        <Input value={name ?? settings?.leetcode_username ?? ""} onChange={(e) => setName(e.target.value)} placeholder="Your LeetCode username" aria-label="Your LeetCode username" />
        <Button type="submit" variant="secondary" disabled={busy || !(name ?? settings?.leetcode_username)}>{name !== null ? "Save" : "Check now"}</Button>
      </form>
      <p className="mt-3 max-w-prose text-sm text-muted-foreground">Orbit reads your public profile, without a password. LeetCode has no official way to do this, so it can stop working. Adding problems by hand always works.</p>
    </Section>
  )
}

function RepoRow({ repo }: { repo: Repository }) {
  const patch = (body: object) => send("PATCH", `/repositories/${repo.id}`, body).catch((e: Error) => { toast.error(e.message) })
  const note = repo.ignored ? "Ignored" : repo.missing_since ? "Folder is gone" : repo.scan_error ? repo.scan_error : !repo.project_id ? "None of your commits, so not tracked" : repo.last_activity_at ? ago(repo.last_activity_at) : "No activity yet"
  return (
    <li className="flex items-center gap-3 py-2.5">
      <div className="min-w-0 flex-1">
        <p className="truncate">{repo.project_id ? <Link className="underline-offset-4 hover:underline" href={`/project/?id=${repo.project_id}`}>{repo.name}</Link> : repo.name}</p>
        <p className="truncate font-mono text-xs text-muted-foreground" title={repo.path}>{repo.path}</p>
        <p className={`text-sm ${repo.scan_error ? "text-destructive" : "text-muted-foreground"}`}>{note}</p>
      </div>
      {repo.ignored || !repo.project_id
        ? <Button size="sm" variant="ghost" onClick={() => void patch({ track: true })}>Track</Button>
        : <Button size="sm" variant="ghost" className="text-muted-foreground" onClick={() => void patch({ ignored: true })}>Ignore</Button>}
    </li>
  )
}
