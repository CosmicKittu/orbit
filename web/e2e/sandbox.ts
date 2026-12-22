// SAMPLE DATA. Builds a throwaway home folder with real Git repositories and
// runs the real Orbit binary against it. Nothing here touches your own data.
import { execFileSync, spawn, type ChildProcess } from "node:child_process"
import fs from "node:fs"
import os from "node:os"
import path from "node:path"

const BINARY = path.resolve(__dirname, "../../bin/orbit")

export type Sandbox = { url: string; home: string; env: NodeJS.ProcessEnv; start: () => Promise<void>; stop: () => Promise<void>; orbit: (...args: string[]) => string; remove: () => void }

export function sandbox(port: number): Sandbox {
  const home = fs.mkdtempSync(path.join(os.tmpdir(), "orbit-sample-"))
  const url = `http://127.0.0.1:${port}`
  const env: NodeJS.ProcessEnv = {
    PATH: path.join(home, "bin") + ":" + process.env.PATH, HOME: home, TZ: "Asia/Kolkata", NODE_ENV: "test",
    ORBIT_LISTEN: `127.0.0.1:${port}`, ORBIT_DATA_DIR: path.join(home, "data"), GIT_CONFIG_NOSYSTEM: "1",
    ORBIT_TEST_AI: `http://127.0.0.1:${port + 200}`,
    ORBIT_ACTIVITYWATCH: `http://127.0.0.1:${port + 100}`, // nothing listens there unless a test starts it
  }
  fs.writeFileSync(path.join(home, ".gitconfig"), "[user]\n\temail = sample@example.com\n\tname = Sample Person\n[init]\n\tdefaultBranch = main\n")
  // Stands in for an editor: it only writes down which folder it was given.
  fs.mkdirSync(path.join(home, "bin"))
  fs.writeFileSync(path.join(home, "bin", "code"), '#!/bin/sh\necho "$1" > "$HOME/opened"\n', { mode: 0o755 })
  let child: ChildProcess | null = null

  return {
    url, home, env,
    async start() {
      child = spawn(BINARY, ["daemon"], { env, stdio: ["ignore", "ignore", fs.openSync(path.join(home, "log"), "a")] })
      for (let i = 0; i < 100; i++) {
        const s = await fetch(url + "/api/v1/status").then((r) => r.json(), () => null)
        if (s && (s.integrations.git.last_scan_at || s.integrations.git.message)) return
        await new Promise((r) => setTimeout(r, 100))
      }
      throw new Error("Orbit did not start: " + fs.readFileSync(path.join(home, "log"), "utf8"))
    },
    async stop() {
      const c = child
      child = null
      if (!c || c.exitCode !== null) return
      const gone = new Promise((r) => c.once("exit", r))
      c.kill("SIGTERM")
      await gone
    },
    orbit: (...args) => execFileSync(BINARY, args, { env, encoding: "utf8" }),
    remove: () => fs.rmSync(home, { recursive: true, force: true }),
  }
}

type Commit = { message: string; daysAgo: number; hour?: number; files: Record<string, string> }

export function repo(box: Sandbox, name: string, commits: Commit[], edited: Record<string, string> = {}) {
  const dir = path.join(box.home, "Projects", name)
  fs.mkdirSync(dir, { recursive: true })
  const git = (args: string[], date?: string) =>
    execFileSync("git", ["-C", dir, ...args], { env: { ...box.env, ...(date ? { GIT_AUTHOR_DATE: date, GIT_COMMITTER_DATE: date } : {}) } })
  const write = (files: Record<string, string>) => {
    for (const [f, body] of Object.entries(files)) {
      fs.mkdirSync(path.dirname(path.join(dir, f)), { recursive: true })
      fs.writeFileSync(path.join(dir, f), body)
    }
  }
  git(["init", "-q"])
  for (const c of commits) {
    write(c.files)
    git(["add", "-A"])
    git(["commit", "-qm", c.message], new Date(Date.now() - c.daysAgo * 86_400_000 - (c.hour ?? 1) * 3_600_000).toISOString())
  }
  write(edited)
}

export async function api(box: Sandbox, method: string, p: string, body?: unknown) {
  const res = await fetch(`${box.url}/api/v1${p}`, { method, headers: { "Content-Type": "application/json" }, body: body === undefined ? undefined : JSON.stringify(body) })
  if (!res.ok) throw new Error(`${method} ${p}: ${res.status} ${await res.text()}`)
  return res.status === 204 ? null : res.json()
}

/** A believable few weeks of work. */
export async function fill(box: Sandbox) {
  repo(box, "tasklane-api", [
    { message: "Set up router and config", daysAgo: 24, files: { "main.go": "package main\n" } },
    { message: "Add user model and migrations", daysAgo: 20, files: { "internal/user/model.go": "package user\n" } },
    { message: "Fix panic on empty body", daysAgo: 1, files: { "internal/http/decode.go": "package http\n" } },
    { message: "Add password hashing", daysAgo: 0, hour: 3, files: { "internal/auth/hash.go": "package auth\n" } },
  ], { "internal/auth/session.go": "package auth\n", "internal/auth/hash.go": "package auth // wip\n" })
  repo(box, "portfolio-site", [{ message: "New landing layout", daysAgo: 6, files: { "index.html": "<h1>hi</h1>" } }])
  repo(box, "ros-notes", [{ message: "Notes on nodes and topics", daysAgo: 40, files: { "nodes.md": "# Nodes" } }], { "nodes.md": "# Nodes, edited" })
  await box.start()
  const projects: { id: string; name: string }[] = await api(box, "GET", "/projects")
  const main = projects.find((p) => p.name === "tasklane-api")!.id
  await api(box, "PATCH", `/projects/${main}`, { why: "I want to understand how real backends handle login, not just follow a tutorial.", objective: "Get login working with sessions" })
  for (const title of ["Users can sign up", "Users can log in", "Tasks can be created and listed", "Deployed somewhere a friend can use it"]) {
    const m = await api(box, "POST", `/projects/${main}/milestones`, { title })
    if (title === "Users can sign up") await api(box, "PATCH", `/milestones/${m.id}`, { completed: true })
  }
  await api(box, "POST", "/tasks", { title: "Implement session cookies for login", project_id: main, estimate_minutes: 40, starting_step: "Open session.go and write the Session struct." })
  const day = (n: number) => new Date(Date.now() + n * 86_400_000).toLocaleDateString("en-CA", { timeZone: "Asia/Kolkata" })
  await api(box, "POST", "/tasks", { title: "Submit the OS assignment", due_on: day(3), estimate_minutes: 60 })
  const done = await api(box, "POST", "/tasks", { title: "Write tests for password hashing", project_id: main })
  await api(box, "PATCH", `/tasks/${done.id}`, { status: "done" })
  await api(box, "POST", "/captures", { body: "Learn ROS 2 after finishing Go. Maybe build a robot simulator. Also need to revise binary trees tomorrow." })
}
