// These mirror the JSON written by internal/core and internal/brief.

export type ProjectState = "noticed" | "active" | "parked" | "completed"

export type Project = {
  id: string
  name: string
  state: ProjectState
  state_source: "auto" | "user"
  importance: 1 | 2 | 3
  why: string
  problem: string
  learn: string
  outcome: string
  done_when: string
  objective: string
  milestones_done: number
  milestones_total: number
  progress: number | null
  open_tasks: number
  last_activity_at: string | null
  completed_at: string | null
}

export type Milestone = {
  id: string
  project_id: string
  title: string
  position: number
  completed_at: string | null
}

export type Task = {
  id: string
  project_id: string | null
  project_name: string
  title: string
  notes: string
  status: "open" | "done" | "dropped"
  starting_step: string
  estimate_minutes: number | null
  due_on: string | null
  completed_at: string | null
}

export type Idea = {
  id: string
  title: string
  notes: string
  kind: "idea" | "learning" | "goal"
  project_id: string | null
  project_name: string
  created_at: string
}

export type SuggestionKind = "task" | "idea" | "reminder" | "learning" | "project" | "goal"

export type Suggestion = {
  id: string
  kind: SuggestionKind
  title: string
  due_on: string | null
  method: string
  status: "pending" | "accepted" | "dismissed"
}

export type Capture = {
  id: string
  body: string
  created_at: string
  suggestions: Suggestion[]
}

export type Commit = { hash: string; subject: string; at: string }

export type Repository = {
  id: string
  path: string
  name: string
  remote_url: string
  project_id: string | null
  ignored: boolean
  has_my_work: boolean
  snapshot: {
    branch: string
    upstream: string
    ahead: number
    behind: number
    changed_count: number
    changed: { path: string; status: string; modified_at: string | null }[] | null
    last_commit: Commit | null
    my_commits: Commit[] | null
  }
  last_activity_at: string | null
  scanned_at: string | null
  scan_error: string
  missing_since: string | null
}

export type ActivityEvent = {
  id: string
  source: string
  kind: string
  occurred_at: string
  title: string
  project_id: string | null
  project_name: string
}

export type Action = {
  key: string
  kind: "task" | "milestone" | "repo" | "practice" | "inbox"
  title: string
  small_step: string
  reason: string
  minutes: number
  estimated: boolean
  project_id: string | null
  project_name: string
  url?: string
}

export type FocusSession = {
  id: string
  action_key: string
  title: string
  goal: string
  project_id: string | null
  project_name: string
  planned_minutes: number
  started_at: string
  ended_at: string | null
}

export type EnergyLevel = "low" | "medium" | "high"
export type Difficulty = "" | "easy" | "medium" | "hard"

export type Problem = {
  id: string
  slug: string
  title: string
  difficulty: Difficulty
  topics: string[]
  notes: string
  review_stage: number
  review_on: string | null
  last_tried_at: string | null
  attempts: number
}

export type SuggestedProblem = { slug: string; title: string; difficulty: Difficulty; topic: string }

export type PracticeSummary = {
  next: SuggestedProblem | null
  due: Problem[]
  due_total: number
  this_week: number
  per_week: number
  today: boolean
  solved: Partial<Record<Difficulty, number>>
  problems: Problem[]
  enabled: boolean
  path_done: number
  path_total: number
}

export type Moment = {
  at: string
  kind: string
  text: string
  project: string
  project_id: string | null
}

export type Reminder = {
  kind: "deadline" | "quiet" | "unpushed" | "uncommitted" | "idea" | "github" | "event" | "decision"
  text: string
  detail: string
  project_id: string | null
  url?: string
}

export type Counts = { problems: number; focus_minutes: number; commits: number; tasks: number; milestones: number; coding_minutes: number; learning_minutes: number }

export type WorkSession = {
  from: string
  to: string
  project_id: string
  project: string
  minutes: number
  commits: string[]
  files: number
  apps: string[]
  pages: string[]
  focus_minutes: number
}

export type Day = {
  date: string
  counts: Counts
  sessions: WorkSession[]
  moments: Moment[]
  apps: { app: string; category: string; minutes: number }[]
  phone: PhoneDay | null
}

export type Hit = {
  kind: string
  ref: string
  at: string
  project_id: string | null
  project_name: string
  title: string
  body: string
}

export type Home = {
  now: Action | null
  left_off: {
    project: Project
    repository: Repository | null
    files: string[]
    files_from: "changes" | "commit" | ""
    commits: Commit[]
    tasks: Task[]
    next_step: string
    pages: { title: string; url: string }[]
  } | null
  today: Counts
  week: Counts
  wins: Moment[]
  remember: Reminder[]
  projects: Project[]
  timeline: Moment[]
  inbox: number
  active_limit: number
  focus: FocusSession | null
  energy: { level: EnergyLevel; set_at: string } | null
  practice: { enabled: boolean; today: boolean; this_week: number; per_week: number; due: Problem | null; next: SuggestedProblem | null }
  away_days: number
  switching: { projects: number; name: string; objective: string; project_id: string | null } | null
  break: string
  coming: { title: string; at: string; minutes: number } | null
}

export type ProjectDetail = {
  project: Project
  milestones: Milestone[]
  tasks: Task[]
  repositories: Repository[]
  activity: ActivityEvent[]
}

export type Settings = {
  scan_roots: string[]
  git_tracking: boolean
  git_emails: string[]
  active_limit: number
  quiet_after_days: number
  practice: boolean
  practice_per_week: number
  leetcode_username: string
  breaks: string[]
  app_tracking: boolean
  excluded_apps: string[]
  github_username: string
  keep_days: number
  editor: string
  focus_bell: boolean
  copy_url: string
  phone_sync: boolean
  learning_sites: string[]
  learning_words: string[]
  paused_until: string | null
  ai: boolean
  ai_provider: string
  ai_model: string
  ai_preview: boolean
  ai_auto_sort: boolean
  ai_requests: number
  ai_tokens: number
}

export type Health = { enabled: boolean; ok: boolean; message: string; last_sync_at: string | null }

export type Device = { id: string; name: string; kind: "browser" | "phone"; created_at: string; last_seen_at: string | null }

export type PhoneDay = {
  minutes: number
  distracting_minutes: number
  pickups: number
  launches: number
  went_back: number
  opened: number
  apps: { app: string; minutes: number }[]
}

export type Status = {
  version: string
  started_at: string
  database: string
  database_bytes: number
  integrations: {
    git: {
      enabled: boolean
      ok: boolean
      message: string
      last_scan_at: string | null
      repositories: number
      failing: number
    }
    leetcode: Health
    activitywatch: Health
    github: Health
    calendar: Health
    copy: Health
  }
  copy_of: string | null
  keys: Record<string, boolean>
  editors: { command: string; name: string }[]
  jobs: { name: string; every: string; running: boolean; last_run_at: string | null; last_error: string }[]
}

export type AIPayload = { provider: string; label: string; model: string; messages: { role: string; content: string }[] }

export type AIStatus = {
  providers: { name: string; label: string; key_url: string; models: string[]; limits: string; terms: string[]; terms_url: string }[]
  requests_today: number
  tokens_today: number
}

export type AIRequest = { id: string; at: string; provider: string; model: string; purpose: string; sent: string; answer: string; error: string; tokens: number }

export type JournalEntry = {
  day: string
  facts: { counts: Counts; worked_on: string[]; finished: string[]; learned: string[]; unfinished: string[]; noticed: string[]; next: string[] }
  note: string
  reflection: string
  reflection_by: string
}

export type Changelog = {
  from: string
  to: string
  shipped: string[]
  learned: string[]
  fixed: string[]
  started: string[]
  continued: string[]
  parked: string[]
  next: string[]
  counts: Counts
}

export type Decision = {
  id: string
  project_id: string | null
  project_name: string
  title: string
  why: string
  options: string
  revisit_on: string | null
  outcome: string
  created_at: string
}

export type Skill = { name: string; count: number; due: number; last_at: string | null; projects: { id: string; name: string }[]; examples: { title: string; url: string }[] }

export type Learning = { languages: Skill[]; topics: Skill[]; sources: Skill[]; want: Idea[]; weeks: { from: string; counts: Counts }[] }
