# Orbit

Orbit remembers what you were working on and suggests one thing to do next. It learns from your Git repositories, apps, LeetCode, browser and phone, so you don't have to keep it up to date.

It runs on your own Linux laptop as one small background program with a website and a command. Your data stays in one file on that laptop. There is no account and no telemetry.

## What it answers

- **What should I do now?** One action, with a reason. If you don't feel like it, a two-minute version of the same thing.
- **Where did I leave off?** The project, branch, files you were editing, last commits, and why you started it.
- **What have I done?** Finished tasks, milestones and commits. Progress is counted from milestones you name, never from hours or commits.
- **What did I learn?** Languages from your code, topics from solved problems, pages you read, and the last 12 weeks.
- **What am I forgetting?** At most four things, worded without blame.

## Install

On CachyOS or Arch:

```sh
sudo pacman -S --needed go nodejs npm make git kdialog libnotify
git clone https://github.com/CosmicKittu/orbit && cd orbit
./install.sh
```

Then open <http://127.0.0.1:4747>. Orbit starts by itself after every login.

It looks for repositories in the usual places, such as `~/Projects` and `~/Code`. If yours live elsewhere, add the folder in Settings.

To update: `git pull && REBUILD=1 ./install.sh`. To remove: `./install.sh --uninstall`, which keeps your data.

## What it does

- **Focus sessions** that start with 2 or 25 minutes, and an energy setting that changes what is suggested.
- **LeetCode** along a path of 54 common problems, with reviews just before you'd forget.
- **Timeline, journal, weekly changelog, decisions and search** that write themselves from your records. You can add a line of your own.
- **Ask Orbit**: "What did I do on Friday?", answered from your records.
- **Browser extension** that notices docs, courses and learning videos, and saves a thought from any page.
- **Android app** that puts ten seconds between you and the apps that pull you in, and never blocks them.
- **Optional AI** through a free NVIDIA or Google Gemini key. Off at first. It can only suggest, and shows you what it will send.
- **Optional copy on the web**, so you can read Orbit from anywhere.

Everything except Git is optional. [Setup](docs/setup.md) says how to turn each one on. Orbit isn't a medical tool. [Research](docs/research.md) lists the published studies behind it.

## Use

| Command | What it does |
| --- | --- |
| `orbit now` | Shows the one thing to do. Add `--small`, `--start`, `--skip` or `--done` |
| `orbit dump "call the bank tomorrow"` | Saves a thought, even when Orbit isn't running |
| `orbit focus "write tests"` | Starts a focus session. `--stop "next step"` puts it down |
| `orbit today` | What you did today |
| `orbit resume` | Where you left off. Add `--open` for your editor |
| `orbit projects` | Active projects and how far they are |
| `orbit pause` | Stops tracking for an hour |
| `orbit capture` | The small window behind `Meta+Shift+Space` |
| `orbit status` | Tells you whether everything works |

On the website, `C` saves a thought from anywhere, `Ctrl+K` finds any page or project, and `G` then a letter jumps to a page.

## More

- [Setup, configuration and troubleshooting](docs/setup.md)
- [A copy on the web, for example on Render](docs/copy.md)
- [What to check on your own laptop](docs/verify.md)
- [Architecture and decisions](docs/architecture.md)
- [Progress: what works, what is untested, what is next](PROGRESS.md)

## Develop

```sh
make build         # website, then the binary in bin/orbit
make test          # Go and website unit tests, type checks, lint
make extension     # the browser extension in extension/dist
make test-browser  # the real binary in a real browser, with sample data
```

The browser tests need a Chromium: `cd web && npx playwright install chromium`, or set `CHROMIUM_PATH`.
