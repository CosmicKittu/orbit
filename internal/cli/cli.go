// Package cli is the orbit command. Apart from "daemon", every command is a
// short conversation with the running daemon.
package cli

import (
	"bufio"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/exec"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"orbit/internal/capture"
	"orbit/internal/config"
	"orbit/internal/core"
	"orbit/internal/daemon"
	"orbit/internal/gitwatch"
	"orbit/internal/recommend"
	"orbit/internal/schedule"
)

const usage = `Orbit remembers what you were doing and suggests one thing to do next.

Usage:
  orbit now                 What should I do now?
      --small               a two-minute version of it
      --start               start it
      --skip                show something else
      --done                mark it finished
      --minutes 20          only what fits in the time you have
  orbit focus "write tests"  Start a focus session. Without words, on the suggestion
      --minutes 25
      --stop "next step"    put it down, with a note on where to pick up
  orbit today               What you did today
  orbit resume              Where you left off
      --open                and open it in your editor
  orbit projects            Active projects and how far they are
  orbit pause               Stop tracking for an hour
      --minutes 30          or for as long as you say
      --end                 track again now
  orbit dump "a thought"    Save a thought. Works even when Orbit isn't running
  orbit capture             Save a thought from a small window, for a shortcut
  orbit status              Is everything working?
  orbit daemon              Run the service in this terminal
  orbit serve-copy          Run the copy on your own server (docs/copy.md)
  orbit version
`

// Exit codes: 0 fine, 1 something failed, 2 wrong usage, 3 not running.
func Run(args []string, version string) int {
	if len(args) == 0 {
		fmt.Print(usage)
		return 0
	}
	app := &app{out: os.Stdout, err: os.Stderr, in: os.Stdin}
	switch args[0] {
	case "help", "-h", "--help":
		fmt.Print(usage)
		return 0
	case "version", "--version":
		fmt.Println("orbit " + version)
		return 0
	}
	cfg, err := config.Load()
	if err != nil {
		return app.fail(err)
	}
	app.cfg, app.client = cfg, newClient(cfg.URL())
	info, _ := os.Stdout.Stat()
	app.style = info != nil && info.Mode()&os.ModeCharDevice != 0 && os.Getenv("NO_COLOR") == ""

	switch args[0] {
	case "daemon":
		return app.daemon(version)
	case "serve-copy":
		return serveCopy(version)
	case "now":
		return app.now(args[1:])
	case "focus":
		return app.focus(args[1:])
	case "today":
		return app.today(args[1:])
	case "resume":
		return app.resume(args[1:])
	case "projects":
		return app.projects(args[1:])
	case "pause":
		return app.pause(args[1:])
	case "dump":
		return app.dump(args[1:])
	case "capture":
		return app.capture()
	case "status":
		return app.status()
	}
	fmt.Fprintf(os.Stderr, "orbit: there is no command %q\n\n%s", args[0], usage)
	return 2
}

type app struct {
	cfg      config.Config
	client   *client
	out, err io.Writer
	in       *os.File
	style    bool
}

func (a *app) fail(err error) int {
	if errors.Is(err, errNotRunning) {
		fmt.Fprintln(a.err, "Orbit isn't running. Start it with: systemctl --user start orbit")
		return 3
	}
	fmt.Fprintln(a.err, "orbit: "+err.Error())
	return 1
}

func (a *app) bold(s string) string { return a.ansi("1", s) }
func (a *app) dim(s string) string  { return a.ansi("2", s) }
func (a *app) ansi(code, s string) string {
	if !a.style {
		return s
	}
	return "\x1b[" + code + "m" + s + "\x1b[0m"
}

func (a *app) daemon(version string) int {
	log := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: a.cfg.LogLevel}))
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := daemon.Run(ctx, a.cfg, version, log); err != nil {
		log.Error("orbit stopped", "error", err)
		return 1
	}
	return 0
}

// serveCopy runs on a server, where there is no laptop to talk to.
func serveCopy(version string) int {
	log := slog.New(slog.NewTextHandler(os.Stderr, nil))
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := daemon.ServeCopy(ctx, version, log); err != nil {
		log.Error("the copy stopped", "error", err)
		return 1
	}
	return 0
}

func (a *app) now(args []string) int {
	fs := flag.NewFlagSet("now", flag.ContinueOnError)
	fs.SetOutput(a.err)
	fs.Usage = func() { fmt.Fprint(a.err, usage) }
	small := fs.Bool("small", false, "")
	start := fs.Bool("start", false, "")
	skip := fs.Bool("skip", false, "")
	done := fs.Bool("done", false, "")
	minutes := fs.Int("minutes", 0, "")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	response, chosen := "", 0
	for name, on := range map[string]bool{"smaller": *small, "start": *start, "skip": *skip, "done": *done} {
		if on {
			response = name
			chosen++
		}
	}
	if chosen > 1 || fs.NArg() > 0 {
		fmt.Fprintln(a.err, "orbit now: use one option at a time")
		return 2
	}

	path := "/api/v1/now"
	if *minutes != 0 {
		path += fmt.Sprintf("?minutes=%d", *minutes)
	}
	var res nowAnswer
	if err := a.client.get(path, &res); err != nil {
		return a.fail(err)
	}
	if res.Focus != nil && (response == "" || response == "done") {
		if response == "" {
			a.printFocus(*res.Focus)
			return 0
		}
		if err := a.client.send("POST", "/api/v1/focus/end", map[string]string{"outcome": "done"}, &struct{}{}); err != nil {
			return a.fail(err)
		}
		fmt.Fprintf(a.out, "Finished: %s\n", a.bold(res.Focus.Title))
		return 0
	}
	if res.Action != nil && response != "" {
		current := *res.Action
		if err := a.client.send("POST", "/api/v1/now/feedback", map[string]any{"key": current.Key, "response": response, "minutes": current.Minutes}, &res); err != nil {
			return a.fail(err)
		}
		switch response {
		case "smaller":
			fmt.Fprintf(a.out, "%s\n%s\n", a.bold(current.SmallStep), a.dim("Two minutes is enough. It leads into: "+current.Title))
			return 0
		case "start":
			fmt.Fprintf(a.out, "Started: %s\n%s\n", a.bold(current.Title), a.dim(current.SmallStep))
			return 0
		case "done":
			fmt.Fprintf(a.out, "Finished: %s\n\n", a.bold(current.Title))
		}
	}
	a.printAction(res.Action)
	return 0
}

type nowAnswer struct {
	Focus  *core.FocusSession `json:"focus"`
	Action *recommend.Action  `json:"action"`
}

func (a *app) printFocus(f core.FocusSession) {
	left := time.Until(f.StartedAt.Add(time.Duration(f.PlannedMinutes) * time.Minute)).Round(time.Minute)
	fmt.Fprintf(a.out, "You are on: %s\n", a.bold(f.Title))
	if left > 0 {
		fmt.Fprintf(a.out, "%d min left\n", int(left.Minutes()))
	} else {
		fmt.Fprintln(a.out, "The time you planned is over. Keep going, or stop here.")
	}
	fmt.Fprintln(a.out, a.dim(`Finished? orbit now --done   Stopping? orbit focus --stop "where to pick up"`))
}

func (a *app) focus(args []string) int {
	fs := flag.NewFlagSet("focus", flag.ContinueOnError)
	fs.SetOutput(a.err)
	fs.Usage = func() { fmt.Fprint(a.err, usage) }
	minutes := fs.Int("minutes", 0, "")
	stop := fs.Bool("stop", false, "")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	words := strings.TrimSpace(strings.Join(fs.Args(), " "))
	var res nowAnswer
	if err := a.client.get("/api/v1/now", &res); err != nil {
		return a.fail(err)
	}
	if *stop {
		if res.Focus == nil {
			fmt.Fprintln(a.out, "No focus session is running.")
			return 0
		}
		var ended core.FocusSession
		if err := a.client.send("POST", "/api/v1/focus/end", map[string]string{"outcome": "stopped", "next_step": words}, &ended); err != nil {
			return a.fail(err)
		}
		fmt.Fprintf(a.out, "Put down: %s\n", ended.Title)
		if words != "" {
			fmt.Fprintln(a.out, a.dim("Next time you start with: "+words))
		}
		return 0
	}
	if words == "" {
		if res.Focus != nil {
			a.printFocus(*res.Focus)
			return 0
		}
		if res.Action == nil {
			fmt.Fprintln(a.err, `orbit focus: say what you want to focus on, like orbit focus "write tests"`)
			return 2
		}
		if *minutes == 0 {
			*minutes = res.Action.Minutes
		}
		body := map[string]any{"key": res.Action.Key, "response": "start", "minutes": *minutes}
		if err := a.client.send("POST", "/api/v1/now/feedback", body, &res); err != nil {
			return a.fail(err)
		}
		if res.Focus != nil {
			a.printFocus(*res.Focus)
		}
		return 0
	}
	var started core.FocusSession
	if err := a.client.send("POST", "/api/v1/focus", map[string]any{"title": words, "minutes": *minutes}, &started); err != nil {
		return a.fail(err)
	}
	a.printFocus(started)
	return 0
}

func (a *app) printAction(x *recommend.Action) {
	if x == nil {
		fmt.Fprintln(a.out, "Nothing is waiting for you right now.")
		fmt.Fprintln(a.out, a.dim(`Save whatever is on your mind with: orbit dump "..."`))
		return
	}
	fmt.Fprintln(a.out, a.bold(x.Title))
	about := fmt.Sprintf("about %d min", x.Minutes)
	if !x.Estimated {
		about = fmt.Sprintf("no estimate, try %d min", x.Minutes)
	}
	if x.ProjectName != "" {
		about = x.ProjectName + ", " + about
	}
	fmt.Fprintln(a.out, about)
	fmt.Fprintln(a.out, a.dim(x.Reason))
	if x.URL != "" {
		fmt.Fprintln(a.out, x.URL)
	}
	fmt.Fprintln(a.out, a.dim("Too much? orbit now --small"))
}

func (a *app) dump(args []string) int {
	body := strings.TrimSpace(strings.Join(args, " "))
	if body == "" {
		if info, err := a.in.Stat(); err == nil && info.Mode()&os.ModeCharDevice != 0 {
			fmt.Fprint(a.out, "What's on your mind? ")
			line, _ := bufio.NewReader(a.in).ReadString('\n')
			body = strings.TrimSpace(line)
		} else {
			raw, err := io.ReadAll(io.LimitReader(a.in, 1<<20))
			if err != nil {
				return a.fail(err)
			}
			body = strings.TrimSpace(string(raw))
		}
	}
	if body == "" {
		fmt.Fprintln(a.err, `orbit dump: write the thought after the command, like orbit dump "call the bank tomorrow"`)
		return 2
	}
	saved, err := a.save(body, "cli")
	if err != nil {
		return a.fail(err)
	}
	if saved == nil {
		fmt.Fprintln(a.out, "Saved on disk. Orbit will pick it up when it is running again.")
		return 0
	}
	fmt.Fprintln(a.out, "Saved.")
	for _, g := range saved.Suggestions {
		line := fmt.Sprintf("  %-9s %s", g.Kind, g.Title)
		if g.DueOn != nil {
			line += " (" + *g.DueOn + ")"
		}
		fmt.Fprintln(a.out, a.dim(line))
	}
	return 0
}

// save stores a thought in the daemon, or in the spool folder if the daemon
// can't take it. The result is nil when it went to the spool. Both use one id,
// so a thought that reached the daemon just before a timeout isn't doubled.
func (a *app) save(body, source string) (*core.Capture, error) {
	c := core.Capture{ID: core.NewID(), Body: body, Source: source, CreatedAt: time.Now()}
	var stored core.Capture
	err := a.client.send("POST", "/api/v1/captures", map[string]any{"id": c.ID, "body": body, "source": source, "created_at": c.CreatedAt}, &stored)
	if err == nil {
		return &stored, nil
	}
	if spoolErr := (capture.Spool{Dir: a.cfg.Spool()}).Write(c); spoolErr != nil {
		return nil, fmt.Errorf("the thought was NOT saved: %w", errors.Join(err, spoolErr))
	}
	return nil, nil
}

// capture asks for a thought in a small desktop window. Without kdialog or
// zenity it opens the capture page of the website.
func (a *app) capture() int {
	var cmd *exec.Cmd
	if p, err := exec.LookPath("kdialog"); err == nil {
		cmd = exec.Command(p, "--title", "Orbit", "--inputbox", "What's on your mind?")
	} else if p, err := exec.LookPath("zenity"); err == nil {
		cmd = exec.Command(p, "--entry", "--title=Orbit", "--text=What's on your mind?", "--width=480")
	} else {
		if err := exec.Command("xdg-open", a.cfg.URL()+"/capture/").Start(); err != nil {
			return a.fail(fmt.Errorf("install kdialog to use the capture window: %w", err))
		}
		return 0
	}
	out, err := cmd.Output()
	var exit *exec.ExitError
	if errors.As(err, &exit) && exit.ExitCode() == 1 {
		return 0 // cancelled
	}
	if err != nil {
		return a.fail(fmt.Errorf("could not show the capture window: %w", err))
	}
	body := strings.TrimSpace(string(out))
	if body == "" {
		return 0
	}
	if _, err := a.save(body, "window"); err != nil {
		// The terminal isn't visible here, so say it in a window and give the
		// words back.
		if p, lookErr := exec.LookPath("kdialog"); lookErr == nil {
			_ = exec.Command(p, "--title", "Orbit", "--error", "Orbit could not save this:\n\n"+body).Run()
		}
		return a.fail(err)
	}
	return 0
}

func (a *app) status() int {
	waiting := 0
	if entries, err := os.ReadDir(a.cfg.Spool()); err == nil {
		for _, e := range entries {
			if strings.HasSuffix(e.Name(), ".json") {
				waiting++
			}
		}
	}
	var s struct {
		Version       string    `json:"version"`
		StartedAt     time.Time `json:"started_at"`
		Database      string    `json:"database"`
		DatabaseBytes int64     `json:"database_bytes"`
		Integrations  struct {
			Git gitwatch.Status `json:"git"`
		} `json:"integrations"`
		Jobs []schedule.Status `json:"jobs"`
	}
	err := a.client.get("/api/v1/status", &s)
	if waiting > 0 {
		defer fmt.Fprintf(a.out, "Waiting   %d saved on disk, not imported yet\n", waiting)
	}
	if err != nil {
		return a.fail(err)
	}
	fmt.Fprintf(a.out, "Orbit     running since %s, version %s\n", s.StartedAt.Local().Format("2 Jan 15:04"), s.Version)
	fmt.Fprintf(a.out, "Website   %s\n", a.cfg.URL())
	fmt.Fprintf(a.out, "Database  %s (%.1f MB)\n", s.Database, float64(s.DatabaseBytes)/1e6)
	git := s.Integrations.Git
	line := "starting"
	switch {
	case git.Message != "":
		line = git.Message
	case git.LastScanAt != nil:
		noun := "repositories"
		if git.Repositories == 1 {
			noun = "repository"
		}
		line = fmt.Sprintf("watching %d %s, checked %s", git.Repositories, noun, ago(*git.LastScanAt))
	}
	fmt.Fprintf(a.out, "Git       %s\n", line)
	code := 0
	for _, j := range s.Jobs {
		if j.LastError != "" {
			first, _, _ := strings.Cut(j.LastError, "\n")
			fmt.Fprintf(a.out, "Problem   %s: %s\n", j.Name, first)
			code = 1
		}
	}
	return code
}

func ago(t time.Time) string {
	d := time.Since(t)
	switch {
	case d < time.Minute:
		return "just now"
	case d < time.Hour:
		return fmt.Sprintf("%d min ago", int(d.Minutes()))
	case d < 48*time.Hour:
		return fmt.Sprintf("%d h ago", int(d.Hours()))
	}
	return fmt.Sprintf("%d days ago", int(d.Hours()/24))
}
