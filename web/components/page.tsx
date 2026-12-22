import { cn } from "@/lib/utils"

export function Page({ title, intro, actions, children, narrow }: { title: string; intro?: React.ReactNode; actions?: React.ReactNode; children: React.ReactNode; narrow?: boolean }) {
  return (
    <div className={cn("mx-auto w-full px-5 pt-8 pb-28 sm:px-8 md:pt-12 md:pb-20", narrow ? "max-w-2xl" : "max-w-4xl")}>
      <header className="mb-8 flex flex-wrap items-end justify-between gap-4">
        <div>
          <h1 className="text-2xl font-medium tracking-tight">{title}</h1>
          {intro && <p className="mt-1.5 max-w-prose text-muted-foreground">{intro}</p>}
        </div>
        {actions}
      </header>
      {children}
    </div>
  )
}

export function Section({ title, aside, children, className }: { title: string; aside?: React.ReactNode; children: React.ReactNode; className?: string }) {
  return (
    <section className={className}>
      <div className="mb-3 flex items-baseline justify-between gap-4">
        <h2 className="font-medium">{title}</h2>
        {aside && <div className="text-sm text-muted-foreground">{aside}</div>}
      </div>
      {children}
    </section>
  )
}

/** An empty state that says what will appear here and what to do, if anything. */
export function Empty({ children, action }: { children: React.ReactNode; action?: React.ReactNode }) {
  return (
    <div className="rounded-lg border border-dashed px-5 py-6 text-muted-foreground">
      <div className="max-w-prose">{children}</div>
      {action && <div className="mt-4">{action}</div>}
    </div>
  )
}

export function Skeleton({ className }: { className?: string }) {
  return <div aria-hidden className={cn("animate-pulse rounded-md bg-muted", className)} />
}

/** Shown when a read fails for a reason other than Orbit being stopped. */
export function LoadError({ error }: { error?: { message: string; code: string } }) {
  if (!error || error.code === "unreachable") return null
  return <p role="alert" className="mb-6 text-destructive">{error.message}</p>
}
