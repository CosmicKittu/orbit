# Orbit architecture

How Orbit is put together and why. [PROGRESS.md](../PROGRESS.md) says what is tested.

## 1. The plan in short

Orbit is one Go program and one SQLite file on your laptop. The program runs as a systemd user service, watches your Git repositories on a timer, stores what it finds, and serves both a REST API and the website on `127.0.0.1:4747`. The `orbit` command is the same binary talking to that API.

```
 git repos ──▶ collector ─┐
 ActivityWatch, GitHub,   ├─▶ SQLite ─▶ rules engine ─▶ REST API ─┬─▶ website (static files)
 LeetCode, calendar ──────┘     ▲                                 └─▶ orbit CLI
 browser and phone ─────────────┤  own endpoints, own tokens
 capture window / CLI ──────────┘
        └─ if the service is down: spool folder, imported when it returns
```

## 2. Main decisions

| Decision | Why |
| --- | --- |
| One binary for the daemon and the CLI | One thing to install and update, and the two can never disagree about versions. |
| Go standard library router, not Chi | Since Go 1.22 the standard mux handles methods and path values, which is all Orbit needs. |
| `modernc.org/sqlite` (no cgo) | Builds with only Go installed and produces a static binary. It is slower than C SQLite, which does not matter at this volume. It includes FTS5 for search. |
| The website is a static export embedded in the binary | No Node.js process at runtime. Project pages use `/project/?id=…` because a static export cannot have routes for ids it has not seen. |
| The `git` command, not a Go Git library | Same answers you see in the terminal, for every repository format. Orbit only reads: optional locks are off so it cannot collide with a commit you are making, and repository-configured fsmonitor commands are disabled. |
| Polling, not file watching | A recursive watch over every project costs thousands of inotify handles. Recently used repositories are checked every 5 minutes, quiet ones hourly. |
| Rules decide the recommendation | It works offline, answers instantly, and can always explain itself. AI never chooses what to do next. |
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
  api/                  HTTP handlers, paired devices
  activitywatch/ github/ calendar/ practice/   one package for each source
  ai/                   NVIDIA and Gemini, redaction, limits, answer checks
  mirror/               the optional copy on the web
  daemon/               wiring, startup and shutdown
  cli/                  terminal commands
  webui/                embeds the built website
web/                    Next.js source
extension/              browser extension (TypeScript, Manifest V3)
android/                the phone app (Kotlin, Compose)
packaging/              systemd unit, KDE shortcut
docs/                   this file, setup, verification
```

Dependencies point inward: `core` knows nothing about SQLite, HTTP or Git. A PostgreSQL store later means implementing `core.Store`.

## 4. Database

The exact schema is in [`migrations/`](../internal/store/sqlite/migrations). Migrations are numbered SQL files, each applied in its own transaction and recorded in `schema_migrations`. The database is backed up before a migration changes an existing file.

| Layer | Tables | Written by |
| --- | --- | --- |
| Raw activity | `activity_events`, `repositories` | collectors only |
| Sessions | none: grouped from raw activity when shown, with a gap of 90 minutes | |
| Practice and focus | `problems`, `problem_attempts`, `focus_sessions` | you, LeetCode |
| Reflection | `journal`, `decisions` | facts by Orbit, words by you |
| Search | `search_docs` and its FTS5 index | triggers |
| Outside | `devices` (token hashes), `ai_requests` (30 days) | |
| Your words | `captures` | you, never rewritten |
| Suggestions | `suggestions` (AI output is labelled by `method`) | rules, AI when it is on |
| Confirmed | `projects`, `milestones`, `tasks`, `ideas` | you, or your accept |
| Behaviour | `recommendation_feedback`, `settings` | you |

**The event model.** Every integration produces the same record: `source, kind, external_id, occurred_at, ended_at, project_id, title, payload`. `(source, external_id)` is unique, so reading the same history twice changes nothing. A commit's `external_id` is built from its author email and author time rather than its hash, because rebasing or amending changes the hash and would otherwise count the same work twice.

Instants are UTC milliseconds. A day runs from four in the morning to four, so late work belongs to the evening it came from. Deadlines are plain calendar dates, so "due Friday" stays Friday when you travel.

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
| `GET /export` · `GET /export.csv` · `POST /wipe` | Everything as JSON, activity as CSV, delete everything |
| `POST /focus` · `/focus/extend` · `/focus/end` · `PUT /energy` | Focus sessions and energy |
| `GET /practice` · `POST /practice/attempts` · `PATCH /practice/problems/{slug}` | LeetCode |
| `GET /timeline?date=` · `GET /search?q=&kind=` · `POST /projects/{id}/open` · `POST /pause` | Timeline, search, resume, pause |
| `GET /journal` · `GET /changelog` · `/decisions` · `POST /ask` · `GET /learning` · `GET /portfolio?id=` | Looking back |
| `GET /ai` · `POST /ai/{sort,steps,milestones,reflect}` | AI. With `preview`, returns what would be sent |
| `PUT /keys/{name}` · `POST /sync/{name}` | Save a key, which can never be read back. Sync one source now |
| `GET /devices` · `POST /devices/code` · `DELETE /devices/{id}` | Paired devices |
| `POST /copy/key` · `DELETE /copy` | The copy on the web |

Paired devices use `/api/device/v1`: `POST /pair`, `GET /context`, `POST /sync`, `DELETE /device`. Nothing else accepts their tokens.

Making a fourth project active returns `409 active_limit`. The website then asks which one to park.

## 6. How the parts communicate

- **Website and CLI to the daemon:** HTTP on localhost. The website loads from the daemon itself, so there is no cross-origin traffic to allow.
- **Collectors to the core:** Go function calls inside the process. A failing collector records its error in `/status` and the rest keeps working.
- **Capture when the daemon is down:** the CLI and capture window write a small file into the spool folder. The daemon imports it and only then removes it. The website keeps unsent thoughts in the browser until the daemon answers.
- **Android:** a separate listener on port 4748 with TLS and per-device tokens, off by default. The QR code carries the fingerprint of the laptop's own certificate, and the phone trusts no other. The main API is not reachable there.
- **Browser extension:** posts to localhost with a pairing token, because extension origins are otherwise refused.
- **AI:** the daemon calls the provider. Keys never reach the website. Code, file names and browsing are never sent.

### The laptop is the main copy, the web is for access

The laptop holds the real database, because only it can see your Git folders and apps. Every 15 minutes it takes home the thoughts typed on the copy and then replaces the copy as a whole. That is simpler than merging two databases, and it cannot lose or invert an edit, because the copy accepts nothing but thoughts. The copy keeps its data encrypted in an outside PostgreSQL, since free servers lose their files. The laptop starts every exchange, so it never has to be reachable from the internet. See [copy.md](copy.md).

## 7. What can be tracked automatically

| Signal | Automatic? |
| --- | --- |
| Commits, branches, uncommitted files, last activity | Yes, from local Git |
| Files edited outside Git, or ignored by Git | No |
| Coding time, active app, idle time | Yes, through ActivityWatch and awatcher |
| Pull requests and issues | Yes, with a GitHub token |
| LeetCode solves | Usually, through an unofficial API that can break. Manual entry is the fallback |
| Phone screen time, app launches, unlocks | Yes, after you grant usage access |
| YouTube Shorts apart from the rest of YouTube | No. Android reports the app, not the screen within it |
| Pages and videos you learn from | Yes, on sites you allow |
| Whether you understood something | No. Orbit can show time and output, never claim learning |
| Why you started a project, what "done" means | No. Orbit asks for it once and only if you want to |
| Milestones | No. You define them, so progress is always real |

## 8. Limits and risks

| Risk | What it means | Plan |
| --- | --- | --- |
| Localhost has no login | Any program running as you can read the API, as it can already read the database file. Websites cannot: requests with a foreign `Host` or `Origin` are refused | Accepted. Anything that isn't local needs a token |
| Polling delay | Work can take up to 5 minutes to appear, or up to an hour in a quiet repository | Opening the homepage asks for a fresh look |
| KDE shortcut | Plasma reads `X-KDE-Shortcuts` from a desktop file. If another action already owns the keys, you choose in System Settings | Documented, needs checking on your laptop |
| Active window on Plasma Wayland | KWin offers no protocol for it. awatcher uses a KWin script instead, and its own table marks KDE as partial | Orbit keeps working from Git alone if it fails |
| "Resume" cannot restore everything | Wayland does not let one app place another's windows, and editors restore their own state | Orbit opens the project folder in your editor and promises no window layout |
| LeetCode has no official API | It can change or block without notice | Isolated collector, visible health, manual entry |
| Android overlays and background limits | Overlay permission can be refused and recent versions restrict background starts. Vendors also stop background services | The app checks each permission and falls back to a notification |
| Free AI access | NVIDIA's limits are per account and can change | Off by default, daily caps, never switches provider by itself |
