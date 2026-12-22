"use client"

import { useEffect, useRef, useState } from "react"
import Link from "next/link"
import { usePathname, useRouter } from "next/navigation"
import { CircleDotIcon, GraduationCapIcon, CodeXmlIcon, HistoryIcon, FolderGit2Icon, HouseIcon, LightbulbIcon, ListChecksIcon, NotebookPenIcon, PauseIcon, TelescopeIcon, MoreHorizontalIcon, PlugIcon, PlusIcon, SearchIcon, SettingsIcon } from "lucide-react"
import { toast } from "sonner"

import { AIProvider } from "@/components/ai"
import { ActivateProvider } from "@/components/activate"
import { CaptureBox } from "@/components/capture"
import { Button } from "@/components/ui/button"
import { CommandDialog, CommandEmpty, CommandGroup, CommandInput, CommandItem, CommandList, CommandShortcut } from "@/components/ui/command"
import { Dialog, DialogContent, DialogDescription, DialogHeader, DialogTitle } from "@/components/ui/dialog"
import { DropdownMenu, DropdownMenuContent, DropdownMenuItem, DropdownMenuTrigger } from "@/components/ui/dropdown-menu"
import { Toaster } from "@/components/ui/sonner"
import { isUnreachable, send, useApi } from "@/lib/api"
import { ago, plural } from "@/lib/format"
import { flush, waiting } from "@/lib/outbox"
import type { Project, Status } from "@/lib/types"
import { cn } from "@/lib/utils"

const main = [
  { href: "/", label: "Home", icon: HouseIcon, hotkey: "h" },
  { href: "/projects/", label: "Projects", icon: FolderGit2Icon, hotkey: "p" },
  { href: "/tasks/", label: "Tasks", icon: ListChecksIcon, hotkey: "t" },
  { href: "/ideas/", label: "Ideas", icon: LightbulbIcon, hotkey: "i" },
  { href: "/practice/", label: "LeetCode", icon: CodeXmlIcon, hotkey: "l" },
  { href: "/learning/", label: "Learning", icon: GraduationCapIcon, hotkey: "e" },
  { href: "/timeline/", label: "Timeline", icon: HistoryIcon, hotkey: "y" },
  { href: "/journal/", label: "Journal", icon: NotebookPenIcon, hotkey: "j" },
  { href: "/ask/", label: "Ask Orbit", icon: TelescopeIcon, hotkey: "a" },
]
const more = [
  { href: "/integrations/", label: "Integrations", icon: PlugIcon, hotkey: "n" },
  { href: "/settings/", label: "Settings", icon: SettingsIcon, hotkey: "s" },
]
const pages = [...main, ...more]
const onPhone = main.slice(0, 4)
const inMenu = [...main.slice(4), ...more]

export function Shell({ children }: { children: React.ReactNode }) {
  const path = usePathname()
  const router = useRouter()
  const [palette, setPalette] = useState(false)
  const [capturing, setCapturing] = useState(false)
  const down = useDaemonWatch()
  useShortcuts({
    palette: () => setPalette((v) => !v),
    capture: () => setCapturing(true),
    go: (href) => router.push(href),
  })

  useEffect(() => {
    if ("serviceWorker" in navigator && process.env.NODE_ENV === "production") {
      navigator.serviceWorker.register("/sw.js").catch(() => {}) // Orbit works without it
    }
  }, [])

  if (path === "/capture/") return <>{children}<Toaster position="bottom-center" /></>

  return (
    <div className="md:grid md:min-h-dvh md:grid-cols-[13rem_1fr]">
      <a href="#main" className="sr-only focus:not-sr-only focus:fixed focus:top-3 focus:left-3 focus:z-50 focus:rounded-md focus:bg-primary focus:px-3 focus:py-2 focus:text-primary-foreground">
        Skip to content
      </a>

      <aside className="sticky top-0 hidden h-dvh flex-col border-r px-3 py-5 md:flex">
        <Link href="/" className="mb-6 flex items-center gap-2 px-2.5 text-lg font-medium tracking-tight">
          <CircleDotIcon className="size-5 text-primary" aria-hidden /> Orbit
        </Link>
        <nav aria-label="Main" className="flex flex-1 flex-col gap-0.5">
          {main.map((p) => <NavLink key={p.href} {...p} here={isHere(path, p.href)} />)}
          <div className="flex-1" />
          <button onClick={() => setPalette(true)} className="flex items-center gap-2.5 rounded-md px-2.5 py-1.5 text-muted-foreground transition-colors hover:text-foreground">
            <SearchIcon className="size-4" /> Go to <Kbd className="ml-auto">Ctrl K</Kbd>
          </button>
          {more.map((p) => <NavLink key={p.href} {...p} here={isHere(path, p.href)} />)}
        </nav>
      </aside>

      <div className="min-w-0">
        {down && <Stopped />}
        <CopyNote />
        <main id="main"><AIProvider><ActivateProvider>{children}</ActivateProvider></AIProvider></main>
      </div>

      <nav aria-label="Main" className="fixed inset-x-0 bottom-0 z-40 grid grid-cols-6 border-t bg-background/95 pb-[env(safe-area-inset-bottom)] backdrop-blur md:hidden">
        {onPhone.slice(0, 2).map((p) => <Tab key={p.href} {...p} here={isHere(path, p.href)} />)}
        <button onClick={() => setCapturing(true)} className="flex flex-col items-center gap-1 py-2.5 text-xs text-primary">
          <PlusIcon className="size-5" /> Thought
        </button>
        {onPhone.slice(2).map((p) => <Tab key={p.href} {...p} here={isHere(path, p.href)} />)}
        <DropdownMenu>
          <DropdownMenuTrigger className="flex flex-col items-center gap-1 py-2.5 text-xs text-muted-foreground">
            <MoreHorizontalIcon className="size-5" /> More
          </DropdownMenuTrigger>
          <DropdownMenuContent align="end" side="top">
            {inMenu.map((p) => <DropdownMenuItem key={p.href} asChild><Link href={p.href}><p.icon /> {p.label}</Link></DropdownMenuItem>)}
          </DropdownMenuContent>
        </DropdownMenu>
      </nav>

      <Palette open={palette} onOpenChange={setPalette} onCapture={() => setCapturing(true)} />
      <Dialog open={capturing} onOpenChange={setCapturing}>
        <DialogContent className="top-[30%] sm:max-w-xl" showCloseButton={false}>
          <DialogHeader>
            <DialogTitle className="font-medium">Get it out of your head</DialogTitle>
            <DialogDescription>Orbit keeps your exact words. You can sort them later, or never.</DialogDescription>
          </DialogHeader>
          <CaptureBox autoFocus tall onSaved={() => setCapturing(false)} />
        </DialogContent>
      </Dialog>
      <Toaster position="bottom-right" />
    </div>
  )
}

function isHere(path: string, href: string) {
  if (href === "/") return path === "/"
  return path.startsWith(href) || (href === "/projects/" && path.startsWith("/project/"))
}

type PageLink = (typeof pages)[number]

function NavLink({ href, label, icon: Icon, here }: PageLink & { here: boolean }) {
  return (
    <Link
      href={href}
      aria-current={here ? "page" : undefined}
      className={cn("flex items-center gap-2.5 rounded-md px-2.5 py-1.5 transition-colors", here ? "bg-accent text-foreground" : "text-muted-foreground hover:text-foreground")}
    >
      <Icon className="size-4" aria-hidden /> {label}
    </Link>
  )
}

function Tab({ href, label, icon: Icon, here }: PageLink & { here: boolean }) {
  return (
    <Link href={href} aria-current={here ? "page" : undefined} className={cn("flex flex-col items-center gap-1 py-2.5 text-xs", here ? "text-foreground" : "text-muted-foreground")}>
      <Icon className="size-5" aria-hidden /> {label}
    </Link>
  )
}

export function Kbd({ children, className }: { children: React.ReactNode; className?: string }) {
  return <kbd className={cn("rounded border bg-muted px-1.5 py-0.5 font-sans text-xs text-muted-foreground", className)}>{children}</kbd>
}

function Stopped() {
  return (
    <div role="status" className="border-b bg-card px-5 py-3 text-sm sm:px-8">
      <span className="font-medium">Orbit isn&apos;t running right now.</span>{" "}
      <span className="text-muted-foreground">
        You can still save thoughts. To start it, run <code className="font-mono text-foreground">systemctl --user start orbit</code>
      </span>
    </div>
  )
}

/** Notices when the service stops, and delivers waiting thoughts when it returns. */
/** Says so when this is the copy on the web rather than the laptop. */
function CopyNote() {
  const { data } = useApi<Status>("/status")
  if (!data?.copy_of) return null
  return <p className="border-b px-5 py-2.5 text-sm text-muted-foreground sm:px-8">A copy from your laptop, sent {ago(data.copy_of)}. You can read everything and save thoughts here.</p>
}

function useDaemonWatch() {
  const { data, error } = useApi<{ status: string }>("/health", 15_000)
  const down = isUnreachable(error)
  const up = Boolean(data) && !down
  useEffect(() => {
    if (!up || waiting().length === 0) return
    void flush().then((n) => {
      if (n > 0) toast(`${plural(n, "waiting thought")} moved into Orbit.`)
    })
  }, [up])
  return down
}

function useShortcuts(actions: { palette: () => void; capture: () => void; go: (href: string) => void }) {
  const latest = useRef(actions)
  const pending = useRef(0) // when "g" was pressed
  useEffect(() => {
    latest.current = actions
  })
  useEffect(() => {
    function onKey(e: KeyboardEvent) {
      if ((e.ctrlKey || e.metaKey) && e.key.toLowerCase() === "k") {
        e.preventDefault()
        latest.current.palette()
        return
      }
      const el = e.target as HTMLElement
      if (e.ctrlKey || e.metaKey || e.altKey || el.closest("input, textarea, select, [contenteditable], [role=dialog], [role=menu], [role=listbox]")) return
      if (e.key === "g") {
        pending.current = Date.now()
        return
      }
      if (Date.now() - pending.current < 1200) {
        pending.current = 0
        const page = pages.find((p) => p.hotkey === e.key)
        if (page) {
          e.preventDefault()
          latest.current.go(page.href)
        }
        return
      }
      if (e.key === "c") {
        e.preventDefault()
        latest.current.capture()
      }
    }
    window.addEventListener("keydown", onKey)
    return () => window.removeEventListener("keydown", onKey)
  }, [])
}

function Palette({ open, onOpenChange, onCapture }: { open: boolean; onOpenChange: (v: boolean) => void; onCapture: () => void }) {
  const router = useRouter()
  const { data: projects } = useApi<Project[]>(open ? "/projects" : null)
  const run = (fn: () => void) => () => {
    onOpenChange(false)
    fn()
  }
  return (
    <CommandDialog open={open} onOpenChange={onOpenChange} title="Go to" description="Find a page, project or action" showCloseButton={false}>
      <CommandInput placeholder="Go to a page or project" />
      <CommandList>
        <CommandEmpty>Nothing matches that.</CommandEmpty>
        <CommandGroup heading="Actions">
          <CommandItem onSelect={run(onCapture)}><PlusIcon /> Save a thought <CommandShortcut>C</CommandShortcut></CommandItem>
          <CommandItem
            onSelect={run(() => {
              toast.promise(send("POST", "/scan"), { loading: "Looking at your repositories", success: "Up to date.", error: (e) => (e as Error).message })
            })}
          >
            <FolderGit2Icon /> Check my repositories now
          </CommandItem>
          <CommandItem
            onSelect={run(() => {
              toast.promise(send("POST", "/pause", { minutes: 60 }), { loading: "Pausing", success: "Tracking rests for an hour. Settings can end it sooner.", error: (e) => (e as Error).message })
            })}
          >
            <PauseIcon /> Pause tracking for an hour
          </CommandItem>
        </CommandGroup>
        <CommandGroup heading="Pages">
          {pages.map((p) => (
            <CommandItem key={p.href} onSelect={run(() => router.push(p.href))}>
              <p.icon /> {p.label} <CommandShortcut>G {p.hotkey.toUpperCase()}</CommandShortcut>
            </CommandItem>
          ))}
        </CommandGroup>
        {projects && projects.length > 0 && (
          <CommandGroup heading="Projects">
            {projects.map((p) => (
              <CommandItem key={p.id} value={`${p.name} ${p.id}`} onSelect={run(() => router.push(`/project/?id=${p.id}`))}>
                <CircleDotIcon /> {p.name}
              </CommandItem>
            ))}
          </CommandGroup>
        )}
      </CommandList>
    </CommandDialog>
  )
}

export function MoreButton({ label, children }: { label: string; children: React.ReactNode }) {
  return (
    <DropdownMenu>
      <DropdownMenuTrigger asChild>
        <Button variant="ghost" size="icon-sm" aria-label={label} className="text-muted-foreground"><MoreHorizontalIcon /></Button>
      </DropdownMenuTrigger>
      <DropdownMenuContent align="end">{children}</DropdownMenuContent>
    </DropdownMenu>
  )
}
