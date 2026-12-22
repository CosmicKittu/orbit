"use client"

import { useEffect, useState } from "react"
import Link from "next/link"
import { CheckIcon, FlagIcon, GitCommitHorizontalIcon, PencilIcon, Undo2Icon, WrenchIcon } from "lucide-react"

import { CaptureBox } from "@/components/capture"
import { Now } from "@/components/now"
import { describe, OrbitRing } from "@/components/orbit-ring"
import { LoadError, Section, Skeleton } from "@/components/page"
import { isUnreachable, useApi } from "@/lib/api"
import { ago, clock, plural } from "@/lib/format"
import type { Counts, Home, Moment, Project, Reminder } from "@/lib/types"

const LAST = "orbit.last-home"

export function HomeView() {
  const { data, error } = useApi<Home>("/home", 30_000)
  const [remembered, setRemembered] = useState<Home | null>(null)

  useEffect(() => {
    if (data) localStorage.setItem(LAST, JSON.stringify(data))
  }, [data])
  useEffect(() => {
    if (!data && isUnreachable(error)) {
      try {
        // eslint-disable-next-line react-hooks/set-state-in-effect -- browser storage can only be read after rendering
        setRemembered(JSON.parse(localStorage.getItem(LAST) ?? "null"))
      } catch {} // nothing usable was stored
    }
  }, [data, error])

  const home = data ?? remembered
  return (
    <div className="mx-auto w-full max-w-5xl px-5 pt-10 pb-28 sm:px-8 md:pt-16 md:pb-20">
      <h1 className="sr-only">Home</h1>
      <LoadError error={error} />
      {home ? <Loaded home={home} /> : <Loading />}
    </div>
  )
}

function Loading() {
  return (
    <div aria-busy="true">
      <Skeleton className="h-11 w-3/4" />
      <Skeleton className="mt-4 h-5 w-1/3" />
      <Skeleton className="mt-8 h-10 w-64" />
      <Skeleton className="mt-14 h-12 w-full" />
    </div>
  )
}

function Loaded({ home }: { home: Home }) {
  return (
    <>
      <section aria-labelledby="now">
        <h2 id="now" className="mb-3 text-muted-foreground">Do this next</h2>
        <Now action={home.now} />
      </section>

      <CaptureBox className="mt-12" />
      {home.inbox > 0 && home.now?.kind !== "inbox" && (
        <p className="mt-2 pl-4 text-sm text-muted-foreground">
          <Link href="/ideas/" className="underline-offset-4 hover:underline">{plural(home.inbox, "thought")} to sort</Link>, whenever you like.
        </p>
      )}

      <div className="mt-14 grid gap-x-14 gap-y-12 md:grid-cols-[1.35fr_1fr]">
        <LeftOff data={home.left_off} />
        <Remember items={home.remember} />
      </div>

      <div className="mt-14 grid gap-x-14 gap-y-12 border-t pt-10 md:grid-cols-[1.35fr_1fr]">
        <Done today={home.today} week={home.week} wins={home.wins} />
        <Today items={home.timeline} />
      </div>

      <Projects projects={home.projects} />
    </>
  )
}

function LeftOff({ data }: { data: Home["left_off"] }) {
  if (!data) {
    return (
      <Section title="Where you left off">
        <p className="max-w-prose text-muted-foreground">
          After you work in one of your project folders, this is where Orbit reminds you what you were doing. Check that it watches the right folders in{" "}
          <Link href="/settings/" className="text-foreground underline underline-offset-4">Settings</Link>.
        </p>
      </Section>
    )
  }
  const { project, repository: repo, files, commits, tasks } = data
  const changed = repo?.snapshot.changed_count ?? 0
  return (
    <Section title="Where you left off">
      <Link href={`/project/?id=${project.id}`} className="text-xl font-medium tracking-tight underline-offset-4 hover:underline">{project.name}</Link>
      <p className="mt-0.5 text-sm text-muted-foreground">
        {project.last_activity_at && ago(project.last_activity_at)}
        {repo?.snapshot.branch && <>, on <span className="font-mono text-[0.92em]">{repo.snapshot.branch}</span></>}
        {changed > 0 && <>, <span className="text-time">{plural(changed, "file")} not committed</span></>}
      </p>

      {project.objective && <p className="mt-4 max-w-prose"><span className="text-muted-foreground">You were trying to: </span>{project.objective}</p>}
      {project.why && <p className="mt-2 max-w-prose"><span className="text-muted-foreground">You started it because: </span>{project.why}</p>}

      <dl className="mt-5 space-y-4 text-[0.95rem]">
        {files.length > 0 && (
          <div>
            <dt className="mb-1 text-sm text-muted-foreground">{data.files_from === "changes" ? "Files you were editing" : "Files in your last commit"}</dt>
            {files.map((f) => <dd key={f} className="truncate font-mono text-sm leading-6" title={f}>{f}</dd>)}
          </div>
        )}
        {commits.length > 0 && (
          <div>
            <dt className="mb-1 text-sm text-muted-foreground">Your last commits</dt>
            {commits.map((c) => (
              <dd key={c.hash} className="flex gap-3 leading-7"><span className="min-w-0 flex-1 truncate" title={c.subject}>{c.subject}</span><span className="shrink-0 text-sm text-muted-foreground">{ago(c.at)}</span></dd>
            ))}
          </div>
        )}
        {tasks.length > 0 && (
          <div>
            <dt className="mb-1 text-sm text-muted-foreground">Still open</dt>
            {tasks.map((t) => <dd key={t.id} className="leading-7">{t.title}</dd>)}
          </div>
        )}
      </dl>
    </Section>
  )
}

function Remember({ items }: { items: Reminder[] }) {
  return (
    <Section title="Worth remembering">
      {items.length === 0 ? (
        <p className="text-muted-foreground">Nothing is slipping away.</p>
      ) : (
        <ul className="space-y-3.5">
          {items.map((r, i) => {
            const href = r.kind === "idea" ? "/ideas/" : r.project_id ? `/project/?id=${r.project_id}` : "/tasks/"
            return (
              <li key={i}>
                <Link href={href} className="group block">
                  <span className="underline-offset-4 group-hover:underline">{r.text}</span>
                  <span className={`block text-sm ${r.kind === "deadline" ? "text-time" : "text-muted-foreground"}`}>{r.detail}</span>
                </Link>
              </li>
            )
          })}
        </ul>
      )}
    </Section>
  )
}

export const momentIcon: Record<string, typeof CheckIcon> = {
  commit: GitCommitHorizontalIcon,
  edit: PencilIcon,
  task: CheckIcon,
  milestone: FlagIcon,
  fix: WrenchIcon,
  return: Undo2Icon,
}

function MomentRow({ m, when }: { m: Moment; when: string }) {
  const Icon = momentIcon[m.kind] ?? CheckIcon
  return (
    <li className="flex gap-3">
      <Icon className="mt-1 size-4 shrink-0 text-primary" aria-hidden />
      <div className="min-w-0">
        <p className="break-words">{m.text}</p>
        <p className="text-sm text-muted-foreground">{m.project ? `${m.project}, ${when}` : when}</p>
      </div>
    </li>
  )
}

function summary(c: Counts) {
  const parts = [
    c.milestones > 0 && plural(c.milestones, "milestone"),
    c.tasks > 0 && plural(c.tasks, "task"),
    c.commits > 0 && plural(c.commits, "commit"),
  ].filter(Boolean)
  return parts.join(", ")
}

function Done({ today, week, wins }: { today: Counts; week: Counts; wins: Moment[] }) {
  const t = summary(today)
  const w = summary(week)
  return (
    <Section title="What you've done">
      {!w && wins.length === 0 ? (
        <p className="max-w-prose text-muted-foreground">Finished tasks, milestones and commits collect here on their own.</p>
      ) : (
        <>
          <p>{t ? <>Today: {t}</> : null}</p>
          {w && <p className={t ? "text-muted-foreground" : ""}>Last 7 days: {w}</p>}
          {wins.length > 0 && <ul className="mt-5 space-y-3.5">{wins.map((m, i) => <MomentRow key={i} m={m} when={ago(m.at)} />)}</ul>}
        </>
      )}
    </Section>
  )
}

function Today({ items }: { items: Moment[] }) {
  return (
    <Section title="Today">
      {items.length === 0 ? (
        <p className="text-muted-foreground">Nothing recorded yet today.</p>
      ) : (
        <ul className="space-y-3.5">{items.slice(0, 6).map((m, i) => <MomentRow key={i} m={m} when={clock(m.at)} />)}</ul>
      )}
    </Section>
  )
}

function Projects({ projects }: { projects: Project[] }) {
  if (projects.length === 0) return null
  return (
    <Section title="Active projects" aside={<Link href="/projects/" className="underline-offset-4 hover:underline">All projects</Link>} className="mt-14 border-t pt-10">
      <ul className="grid gap-4 sm:grid-cols-2 lg:grid-cols-3">
        {projects.map((p) => (
          <li key={p.id}>
            <Link href={`/project/?id=${p.id}`} className="-m-2 flex items-center gap-4 rounded-lg p-2 transition-colors hover:bg-card">
              <OrbitRing done={p.milestones_done} total={p.milestones_total} size={52} />
              <span className="min-w-0">
                <span className="block truncate font-medium">{p.name}</span>
                <span className="block text-sm text-muted-foreground">{p.progress === null ? "Not estimated" : `${p.progress}%, ${describe(p.milestones_done, p.milestones_total)}`}</span>
              </span>
            </Link>
          </li>
        ))}
      </ul>
    </Section>
  )
}
