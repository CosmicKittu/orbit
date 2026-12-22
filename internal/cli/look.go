package cli

import (
	"errors"
	"flag"
	"fmt"
	"strings"

	"orbit/internal/brief"
	"orbit/internal/core"
	"orbit/internal/opener"
)

// flags parses the options of a command that takes no other words. It returns
// an exit code, or -1 to go on.
func (a *app) flags(fs *flag.FlagSet, args []string) int {
	fs.SetOutput(a.err)
	fs.Usage = func() { fmt.Fprint(a.err, usage) }
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	if fs.NArg() > 0 {
		fmt.Fprintf(a.err, "orbit %s: %q isn't expected here\n", fs.Name(), fs.Arg(0))
		return 2
	}
	return -1
}

func count(n int, noun string) string {
	if n != 1 {
		noun += "s"
	}
	return fmt.Sprintf("%d %s", n, noun)
}

func duration(minutes int) string {
	if minutes < 60 {
		return fmt.Sprintf("%d min", minutes)
	}
	if minutes%60 == 0 {
		return fmt.Sprintf("%d h", minutes/60)
	}
	return fmt.Sprintf("%d h %d min", minutes/60, minutes%60)
}

func (a *app) today(args []string) int {
	if code := a.flags(flag.NewFlagSet("today", flag.ContinueOnError), args); code >= 0 {
		return code
	}
	var d brief.Day
	if err := a.client.get("/api/v1/timeline", &d); err != nil {
		return a.fail(err)
	}
	c := d.Counts
	var parts []string
	for _, x := range []struct {
		n    int
		noun string
	}{{c.Milestones, "milestone"}, {c.Tasks, "task"}, {c.Problems, "LeetCode problem"}, {c.Commits, "commit"}} {
		if x.n > 0 {
			parts = append(parts, count(x.n, x.noun))
		}
	}
	if c.Focus > 0 {
		parts = append(parts, duration(c.Focus)+" of focus")
	}
	if c.Coding > 0 {
		parts = append(parts, duration(c.Coding)+" in code")
	}
	if len(parts) == 0 && len(d.Moments) == 0 {
		fmt.Fprintln(a.out, "Nothing recorded yet today. That's fine. One small thing: orbit now --small")
		return 0
	}
	if len(parts) > 0 {
		fmt.Fprintln(a.out, a.bold(strings.Join(parts, ", ")))
	}
	for i, m := range d.Moments {
		if i == 15 {
			fmt.Fprintln(a.out, a.dim(fmt.Sprintf("and %d more on %s/timeline/", len(d.Moments)-i, a.cfg.URL())))
			break
		}
		line := m.Text
		if m.Project != "" {
			line += a.dim("  " + m.Project)
		}
		fmt.Fprintf(a.out, "%s  %s\n", a.dim(m.At.Local().Format("15:04")), line)
	}
	return 0
}

func (a *app) resume(args []string) int {
	fs := flag.NewFlagSet("resume", flag.ContinueOnError)
	open := fs.Bool("open", false, "")
	if code := a.flags(fs, args); code >= 0 {
		return code
	}
	var h brief.Home
	if err := a.client.get("/api/v1/home", &h); err != nil {
		return a.fail(err)
	}
	l := h.LeftOff
	if l == nil {
		fmt.Fprintln(a.out, "Orbit hasn't seen you work on anything yet.")
		return 0
	}
	fmt.Fprint(a.out, a.bold(l.Project.Name))
	if l.Project.LastActivityAt != nil {
		fmt.Fprint(a.out, a.dim("  "+ago(*l.Project.LastActivityAt)))
	}
	fmt.Fprintln(a.out)
	show := func(label, text string) {
		if text != "" {
			fmt.Fprintf(a.out, "%s %s\n", a.dim(label), text)
		}
	}
	show("Your note for coming back:", l.NextStep)
	show("You were trying to:", l.Project.Objective)
	show("You started it because:", l.Project.Why)
	list := func(label string, items []string) {
		if len(items) > 0 {
			fmt.Fprintln(a.out, a.dim(label))
			for _, i := range items {
				fmt.Fprintln(a.out, "  "+i)
			}
		}
	}
	files := "Files you were editing"
	if l.FilesFrom == "commit" {
		files = "Files in your last commit"
	}
	list(files, l.Files)
	var commits, tasks []string
	for _, c := range l.Commits {
		commits = append(commits, c.Subject)
	}
	for _, t := range l.Tasks {
		tasks = append(tasks, t.Title)
	}
	list("Your last commits", commits)
	list("Still open", tasks)
	if l.Repository == nil {
		return 0
	}
	if !*open {
		fmt.Fprintf(a.out, "\ncd %s\n%s\n", quote(l.Repository.Path), a.dim("Open it in your editor: orbit resume --open"))
		return 0
	}
	var e opener.Editor
	if err := a.client.send("POST", "/api/v1/projects/"+l.Project.ID+"/open", map[string]any{}, &e); err != nil {
		return a.fail(err)
	}
	fmt.Fprintf(a.out, "\nOpening it in %s.\n", e.Name)
	return 0
}

// quote makes a path safe to paste into a shell.
func quote(s string) string {
	if strings.IndexFunc(s, func(r rune) bool {
		return !strings.ContainsRune("/._-+@", r) && (r < '0' || r > '9') && (r < 'A' || r > 'Z') && (r < 'a' || r > 'z')
	}) < 0 {
		return s
	}
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

func (a *app) projects(args []string) int {
	if code := a.flags(flag.NewFlagSet("projects", flag.ContinueOnError), args); code >= 0 {
		return code
	}
	var all []core.Project
	if err := a.client.get("/api/v1/projects", &all); err != nil {
		return a.fail(err)
	}
	others, active := 0, 0
	for _, p := range all {
		if p.State != core.Active {
			if p.State != core.Completed {
				others++
			}
			continue
		}
		active++
		progress := "not estimated"
		if p.Progress != nil {
			progress = fmt.Sprintf("%d%%, %d of %d milestones", *p.Progress, p.MilestonesDone, p.MilestonesTotal)
		}
		last := "no activity yet"
		if p.LastActivityAt != nil {
			last = ago(*p.LastActivityAt)
		}
		fmt.Fprintf(a.out, "%s  %s\n", a.bold(p.Name), a.dim(progress+", "+last))
	}
	if active == 0 {
		fmt.Fprintln(a.out, "No active projects.")
	}
	if others > 0 {
		fmt.Fprintln(a.out, a.dim(fmt.Sprintf("%d more, parked or noticed: %s/projects/", others, a.cfg.URL())))
	}
	return 0
}

func (a *app) pause(args []string) int {
	fs := flag.NewFlagSet("pause", flag.ContinueOnError)
	minutes := fs.Int("minutes", 60, "")
	end := fs.Bool("end", false, "")
	if code := a.flags(fs, args); code >= 0 {
		return code
	}
	var set core.Settings
	if *end {
		if err := a.client.send("DELETE", "/api/v1/pause", nil, &set); err != nil {
			return a.fail(err)
		}
		fmt.Fprintln(a.out, "Tracking again.")
		return 0
	}
	if err := a.client.send("POST", "/api/v1/pause", map[string]int{"minutes": *minutes}, &set); err != nil {
		return a.fail(err)
	}
	fmt.Fprintf(a.out, "Tracking is paused until %s. It starts again by itself.\n", set.PausedUntil.Local().Format("Mon 15:04"))
	fmt.Fprintln(a.out, a.dim("Sooner? orbit pause --end"))
	return 0
}
