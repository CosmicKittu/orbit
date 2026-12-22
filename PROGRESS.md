# Progress

Work can resume from here. Updated with every push.

## Works and is tested

Tested means: automatic tests on every push, with the real program, a real browser and sample data.

- **Core:** service, database, API, website, brain dump, projects, milestones, tasks, ideas, Git tracking, recommendations, terminal commands.
- **Doing:** focus sessions, two-minute starts, energy, LeetCode path with reviews.
- **Looking back:** timeline, search, sessions, journal, weekly changelog, decisions, Ask Orbit, learning page, 12-week trends, portfolio.
- **Browser extension:** in Chromium.
- **Android app:** on an Android 15 emulator against a real Orbit: pairing, encryption, sync, the ten-second pause.
- **LeetCode, live:** reaching a public profile, a name that doesn't exist, and all 54 problems on the path. A profile with recent solves was only tested with sample answers.
- **Installer:** installs, starts, restarts and removes the systemd service on Ubuntu.
- **Copy on the web:** against a real PostgreSQL, and as a container.

## Tested only against stand-ins

No live account was used. The stand-ins follow each service's documentation or source code.

- NVIDIA and Gemini answers, GitHub, Google Calendar, ActivityWatch.

## Untested

- Everything in [docs/verify.md](docs/verify.md): starting at login on CachyOS, the Plasma shortcut and window, opening your editor, awatcher on Plasma, a real phone, Render itself.
- The extension in Firefox.

## Known limits

- The copy on the web is for reading and saving thoughts. Changes are made on the laptop.
- The phone can't tell YouTube Shorts from the rest of YouTube.
- The Android app has no permanent signing key, so updating means installing again.
- A session can't be moved to another project by hand.

## Not built

- **Knowledge graph as a picture.** Skills link to projects, problems and pages on the Learning page instead.
- **Semantic search.** It would send all your records to an outside service whose free terms ask you not to send personal information. Search works on words.
- **PostgreSQL as the main database.** SQLite is enough for one person. PostgreSQL only backs the web copy.
