# Orbit architecture

This is the plan for the whole system and the contract for Phase 1. Sections marked *later* describe where a future phase plugs in; nothing in them is built yet.

## 1. The plan in short

Orbit is one Go program and one SQLite file on your laptop. The program runs as a systemd user service, watches your Git repositories on a timer, stores what it finds, and serves both a REST API and the website on `127.0.0.1:4747`. The `orbit` command is the same binary talking to that API.

```
 git repos ──▶ collector ─┐
 (later: ActivityWatch,   ├─▶ SQLite ─▶ rules engine ─▶ REST API ─┬─▶ website (static files)
  GitHub, LeetCode, ...) ─┘     ▲                                 └─▶ orbit CLI
 capture window / CLI ──────────┘
        └─ if the service is down: spool folder, imported when it returns
```

## 2. Main decisions

| Decision | Why |
| --- | --- |
| One binary for the daemon and the CLI | One thing to install and update, and the two can never disagree about versions. |
| Go standard library router, not Chi | Since Go 1.22 the standard mux handles methods and path values, which is all Orbit needs. |
| `modernc.org/sqlite` (no cgo) | Builds with only Go installed and produces a static binary. It is slower than C SQLite, which does not matter at this volume. It includes FTS5 for the Phase 2 timeline search. |
| The website is a static export embedded in the binary | No Node.js process at runtime. Project pages use `/project/?id=…` because a static export cannot have routes for ids it has not seen. |
| The `git` command, not a Go Git library | Same answers you see in the terminal, for every repository format. Orbit only reads: optional locks are off so it cannot collide with a commit you are making, and repository-configured fsmonitor commands are disabled. |
| Polling, not file watching | A recursive watch over every project costs thousands of inotify handles. Recently used repositories are checked every 5 minutes, quiet ones hourly. |
| Rules decide the recommendation | It works offline, answers instantly, and can always explain itself. In Phase 4, AI may reword or refine a result but not choose alone. |
| Suggestions and confirmed items are different tables | A guess cannot turn into a commitment by a bug in a filter. Something has to copy it across, and only an accept does. |
| No Redis, queue, or ORM | One user, one process, one file. |

### Keeping the active list short without asking you to manage it

Repositories that contain your own work become projects by themselves, in the state `noticed`. Orbit fills free active slots (three by default) with the ones you touched in the last 14 days, and lets them drop back when you stop. The first time you edit a project, it becomes yours and Orbit never changes its state again. Clones of other people's code are recorded but do not become projects.

## 3. Repository structure

```
cmd/orbit/              entry point
internal/
  core/                 domain types and the Store interfaces, no dependencies
  store/sqlite/         the SQLite implementation and numbered migrations
  gitwatch/             finding repositories, reading them, turning them into activity
  capture/              the brain dump rules and the offline spool
  recommend/            the scoring engine, pure functions
  brief/                assembles the homepage answers
  schedule/             background jobs that never overlap
  api/                  HTTP handlers
  daemon/               wiring, startup and shutdown
  cli/                  terminal commands
  webui/                embeds the built website
web/                    Next.js source
packaging/              systemd unit, KDE shortcut
docs/                   this file, setup, verification
```

Dependencies point inward: `core` knows nothing about SQLite, HTTP or Git. A PostgreSQL store later means implementing `core.Store`.

## 4. Database

The exact schema is [`0001_foundation.sql`](../internal/store/sqlite/migrations/0001_foundation.sql). Migrations are numbered SQL files, each applied in its own transaction and recorded in `schema_migrations`. The database is backed up before a migration changes an existing file.

| Layer | Tables | Written by |
| --- | --- | --- |
| Raw activity | `activity_events`, `repositories` | collectors only |
| Sessions *(Phase 2)* | `work_sessions` | the grouping job, can be rebuilt from raw activity |
| Your words | `captures` | you, never rewritten |
| Suggestions | `suggestions` (Phase 4 adds AI output, labelled by `method`) | rules, later AI |
| Confirmed | `projects`, `milestones`, `tasks`, `ideas` | you, or your accept |
| Behaviour | `recommendation_feedback`, `settings` | you |

**The event model.** Every integration produces the same record: `source, kind, external_id, occurred_at, ended_at, project_id, title, payload`. `(source, external_id)` is unique, so reading the same history twice changes nothing. A commit's `external_id` is built from its author email and author time rather than its hash, because rebasing or amending changes the hash and would otherwise count the same work twice.

Instants are UTC milliseconds. Deadlines are plain calendar dates, so "due Friday" stays Friday when you travel.

**Preparing for sync.** Ids are UUIDv7 generated by the app, and rows carry `updated_at`. Deletes are real deletes. The `deletions` table keeps the id and time of each, so a copy elsewhere can tell "deleted" from "not received yet".

## 5. API

Base path `/api/v1`, JSON only. Errors are `{"error":{"code":"…","message":"…"}}` with codes `invalid`, `not_found`, `active_limit`, `forbidden`, `internal`. In `PATCH`, a field you leave out is unchanged.

| Method and path | Purpose |
| --- | --- |
| `GET /health` | Alive, version |
| `GET /status` | Jobs, integrations, database size, counts |
| `GET /home` | Everything the homepage shows, in one request |
| `GET /now` | The single recommendation, or `null` |
| `POST /now/feedback` | `{key, response}` with `start`, `skip`, `smaller`, `done` or `stop`. Returns the next recommendation |
| `GET /captures?pending=true` · `POST /captures` · `DELETE /captures/{id}` | Brain dump. `POST` takes an optional client `id`, so a retry cannot save a thought twice |
| `POST /suggestions/{id}/accept` · `/dismiss` | Accept may override `kind`, `title`, `project_id`, `due_on` |
| `GET /projects` · `POST /projects` | List with progress, create |
| `GET /projects/{id}` · `PATCH` · `DELETE` | Detail includes milestones, tasks, repositories and recent activity |
| `POST /projects/{id}/milestones` · `PATCH /milestones/{id}` · `DELETE /milestones/{id}` | Milestones |
| `GET /tasks?status=open` · `POST /tasks` · `PATCH /tasks/{id}` · `DELETE /tasks/{id}` | Tasks |
| `GET /ideas` · `POST /ideas` · `PATCH /ideas/{id}` · `DELETE /ideas/{id}` | Idea parking lot |
| `GET /repositories` · `PATCH /repositories/{id}` | Discovered repositories. `{"ignored":true}` or `{"track":true}` |
| `POST /scan` | Look at the repositories now |
| `GET /settings` · `PATCH /settings` | Settings |
| `GET /export` | Everything as one JSON file |

Making a fourth project active returns `409 active_limit`. The website then asks which one to park.

## 6. How the parts communicate

- **Website and CLI to the daemon:** HTTP on localhost. The website loads from the daemon itself, so there is no cross-origin traffic to allow.
- **Collectors to the core:** Go function calls inside the process. A failing collector records its error in `/status` and the rest keeps working.
- **Capture when the daemon is down:** the CLI and capture window write a small file into the spool folder. The daemon imports it and only then removes it. The website keeps unsent thoughts in the browser until the daemon answers.
- **Android** *(Phase 3)*: a separate listener with its own port, TLS and per-device tokens, off by default. It will never share the unauthenticated localhost API.
- **Browser extension** *(Phase 4)*: posts to localhost with a pairing token, because extension origins are otherwise refused.
- **AI** *(Phase 4)*: the daemon calls the provider. Keys never reach the website.

### The laptop is the main copy, Render is for access

Decided on 2026-12-22. The laptop holds the real database, because only it can see your Git folders and apps. A later, optional copy on Render lets you open Orbit from anywhere, behind a login. Render's free tier wipes local files on restart, so that copy can never be the only one: the laptop pushes changes to it, and thoughts or edits made there come back on the next sync. This is not built yet. What it needs from today's design is in place: ids that never collide, `updated_at` on everything you can edit, recorded deletions, and a website that only ever talks to the server it came from.

## 7. What can be tracked automatically

| Signal | Automatic? | Phase |
| --- | --- | --- |
| Commits, branches, uncommitted files, last activity | Yes, from local Git | 1 |
| Files edited outside Git, or ignored by Git | No | – |
| Coding time, active app, idle time | Yes, through ActivityWatch and awatcher | 2 |
| Pull requests and issues | Yes, with a GitHub token | 2 |
| LeetCode solves | Usually, through an unofficial API that can break. Manual entry is the fallback | 2 |
| Phone screen time, app launches, unlocks | Yes, after you grant usage access | 3 |
| YouTube Shorts apart from the rest of YouTube | No. Android reports the app, not the screen within it | 3 |
| Pages and videos you learn from | Yes, on sites you allow | 4 |
| Whether you understood something | No. Orbit can show time and output, never claim learning | – |
| Why you started a project, what "done" means | No. Orbit asks for it once and only if you want to | 1 |
| Milestones | No. You define them, so progress is always real | 1 |

## 8. Limits and risks

| Risk | What it means | Plan |
| --- | --- | --- |
| Localhost has no login | Any program running as you can read the API, as it can already read the database file. Websites cannot: requests with a foreign `Host` or `Origin` are refused | Accept for Phase 1, tokens for anything that is not local |
| Polling delay | Work can take up to 5 minutes to appear, or up to an hour in a quiet repository | Opening the homepage asks for a fresh look |
| KDE shortcut | Plasma reads `X-KDE-Shortcuts` from a desktop file. If another action already owns the keys, you choose in System Settings | Documented, needs checking on your laptop |
| Active window on Plasma Wayland | KWin offers no protocol for it. awatcher uses a KWin script instead, and its own table marks KDE as partial | Phase 2 keeps working from Git alone if it fails |
| "Resume" cannot restore everything | Wayland does not let one app place another's windows, and editors restore their own state | Phase 2 opens the project folder, editor and links. It will not promise window layout |
| LeetCode has no official API | It can change or block without notice | Isolated collector, visible health, manual entry |
| Android overlays and background limits | Overlay permission can be refused and recent versions restrict background starts. Vendors also stop background services | Phase 3 checks each permission and falls back to a notification |
| Free AI access | NVIDIA's limits are per account and can change | Off by default, daily caps, never switches provider by itself |

## 9. Phase 1 boundary

Built: daemon, service, database, API, website, brain dump with rule-based sorting, projects, milestones, tasks, ideas, Git tracking, rule-based recommendation with the "I don't feel like it" step, and `orbit now`, `orbit dump`, `orbit status`.

Left out on purpose, and not shown as if they existed: coding and learning time, LeetCode, focus sessions, the energy selector, the Resume button, search, the journal and everything AI.
