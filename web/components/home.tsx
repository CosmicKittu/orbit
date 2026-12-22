"use client"

import { useEffect, useState } from "react"
import Link from "next/link"
import { toast } from "sonner"
import { BookOpenIcon, CheckIcon, CodeXmlIcon, FlagIcon, GitCommitHorizontalIcon, GitMergeIcon, GitPullRequestIcon, PencilIcon, PlayIcon, TimerIcon, Undo2Icon, WrenchIcon } from "lucide-react"

import { Button } from "@/components/ui/button"
import { CaptureBox } from "@/components/capture"
import { EnergyPicker } from "@/components/energy"
import { Focus } from "@/components/focus"
import { Now } from "@/components/now"
import { describe, OrbitRing } from "@/components/orbit-ring"
import { LoadError, Section, Skeleton } from "@/components/page"
import { PracticeLine } from "@/components/practice-line"
import { isUnreachable, send, useApi } from "@/lib/api"
import { ago, clock, duration, plural } from "@/lib/format"
import type { Counts, Home, Moment, Project, Reminder, Settings, Status } from "@/lib/types"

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
  const [everything, setEverything] = useState(false)
  if (home.focus) return <Focusing home={home} />
  if (home.away_days > 0 && !everything) return <WelcomeBack home={home} onShowAll={() => setEverything(true)} />
  return (
    <>
      <section aria-labelledby="now">
        <div className="mb-3 flex flex-wrap items-center justify-between gap-x-6 gap-y-2">
          <h2 id="now" className="text-muted-foreground">Do this next</h2>
          <EnergyPicker value={home.energy?.level ?? null} />
        </div>
        <Now action={home.now} breakIdea={home.break} />
        {home.coming && <p className="mt-6 text-muted-foreground"><span className="text-foreground">{home.coming.title}</span> {home.coming.minutes < 1 ? "is starting." : <>at {clock(home.coming.at)}, <span className="text-time">in {duration(home.coming.minutes)}</span>.</>}</p>}
      </section>

      {home.switching && (
        <p className="mt-8 border-l-2 border-time pl-4 text-muted-foreground">
          You&apos;ve moved between {home.switching.projects} projects in the last three hours. You began with{" "}
          <Link href={`/project/?id=${home.switching.project_id}`} className="text-foreground underline-offset-4 hover:underline">{home.switching.name}</Link>
          {home.switching.objective ? `: ${home.switching.objective}.` : "."} Switching is fine if you meant to.
        </p>
      )}

      <CaptureBox className="mt-12" />
      {home.inbox > 0 && home.now?.kind !== "inbox" && (
        <p className="mt-2 pl-4 text-sm text-muted-foreground">
          <Link href="/ideas/" className="underline-offset-4 hover:underline">{plural(home.inbox, "thought")} to sort</Link>, whenever you like.
        </p>
      )}
      {home.now?.kind !== "practice" && <PracticeLine data={home.practice} />}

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

/** During a session there is only the session, and a place for stray thoughts. */
function Focusing({ home }: { home: Home }) {
  if (!home.focus) return null
  return (
    <>
      <h2 className="sr-only">Focus session</h2>
      <div className="md:py-10"><Focus session={home.focus} breakIdea={home.break} /></div>
      <CaptureBox className="mt-14" />
      <p className="mt-2 pl-4 text-sm text-muted-foreground">Something else on your mind? Park it here and stay with this.</p>
    </>
  )
}

/** After a week or more away: no backlog, no dates, one small step. */
function WelcomeBack({ home, onShowAll }: { home: Home; onShowAll: () => void }) {
  return (
    <>
      <p className="mb-10 max-w-prose text-lg">
        Welcome back. <span className="text-muted-foreground">It&apos;s been {home.away_days} days, and everything is where you left it. Start with something tiny.</span>
      </p>
      <section aria-labelledby="now">
        <h2 id="now" className="mb-3 text-muted-foreground">A small way back in</h2>
        <Now action={home.now} breakIdea={home.break} gentle />
      </section>
      <div className="mt-14"><LeftOff data={home.left_off} /></div>
      <Button variant="ghost" className="mt-12 -ml-4 text-muted-foreground" onClick={onShowAll}>Show everything else</Button>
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
  const { project, repository: repo, files, commits, tasks, pages } = data
  const changed = repo?.snapshot.changed_count ?? 0
  return (
    <Section title="Where you left off">
      <Link href={`/project/?id=${project.id}`} className="text-xl font-medium tracking-tight underline-offset-4 hover:underline">{project.name}</Link>
      <p className="mt-0.5 text-sm text-muted-foreground">
        {project.last_activity_at && ago(project.last_activity_at)}
        {repo?.snapshot.branch && <>, on <span className="font-mono text-[0.92em]">{repo.snapshot.branch}</span></>}
        {changed > 0 && <>, <span className="text-time">{plural(changed, "file")} not committed</span></>}
      </p>

      {data.next_step && <p className="mt-4 max-w-prose border-l-2 border-primary pl-4"><span className="block text-sm text-muted-foreground">Your note for coming back</span>{data.next_step}</p>}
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
        {pages.length > 0 && (
          <div>
            <dt className="mb-1 text-sm text-muted-foreground">You were reading</dt>
            {pages.map((p) => <dd key={p.url} className="truncate leading-7"><a href={p.url} target="_blank" rel="noreferrer" className="underline-offset-4 hover:underline">{p.title}</a></dd>)}
          </div>
        )}
      </dl>
      {repo && !repo.missing_since && <ResumeButton project={project.id} />}
    </Section>
  )
}

export function ResumeButton({ project }: { project: string }) {
  const { data: status } = useApi<Status>("/status")
  const { data: settings } = useApi<Settings>("/settings")
  const editor = status?.editors.find((e) => e.command === settings?.editor) ?? status?.editors[0]
  if (!editor) return null
  const open = () => send<{ name: string }>("POST", `/projects/${project}/open`).then((e) => { toast(`Opening it in ${e.name}.`) }, (e: Error) => { toast.error(e.message) })
  return <Button variant="secondary" className="mt-6" onClick={() => void open()}><PlayIcon /> Resume in {editor.name.split(",")[0]}</Button>
}

function Remember({ items }: { items: Reminder[] }) {
  return (
    <Section title="Worth remembering">
      {items.length === 0 ? (
        <p className="text-muted-foreground">Nothing is slipping away.</p>
      ) : (
        <ul className="space-y-3.5">
          {items.map((r, i) => {
            const href = r.url ? r.url : r.kind === "idea" ? "/ideas/" : r.kind === "decision" ? "/journal/" : r.kind === "event" ? "/integrations/" : r.project_id ? `/project/?id=${r.project_id}` : "/tasks/"
            return (
              <li key={i}>
                <Link href={href} target={r.url ? "_blank" : undefined} rel={r.url ? "noreferrer" : undefined} className="group block">
                  <span className="underline-offset-4 group-hover:underline">{r.text}</span>
                  <span className={`block text-sm ${r.kind === "deadline" || r.kind === "event" ? "text-time" : "text-muted-foreground"}`}>{r.detail}</span>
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
  problem: CodeXmlIcon,
  focus: TimerIcon,
  merge: GitMergeIcon,
  pr_merged: GitMergeIcon,
  pr_opened: GitPullRequestIcon,
  pr_reviewed: GitPullRequestIcon,
  page_read: BookOpenIcon,
}

export function MomentRow({ m, when }: { m: Moment; when: string }) {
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

export function summary(c: Counts) {
  const parts = [
    c.milestones > 0 && plural(c.milestones, "milestone"),
    c.tasks > 0 && plural(c.tasks, "task"),
    c.problems > 0 && plural(c.problems, "LeetCode problem"),
    c.commits > 0 && plural(c.commits, "commit"),
    c.focus_minutes > 0 && `${duration(c.focus_minutes)} of focus`,
    c.coding_minutes > 0 && `${duration(c.coding_minutes)} in code`,
    c.learning_minutes > 0 && `${duration(c.learning_minutes)} on learning pages`,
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
    <Section title="Today" aside={<Link href="/timeline/" className="underline-offset-4 hover:underline">Timeline</Link>}>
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
