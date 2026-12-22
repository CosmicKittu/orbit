// Package opener starts the user's editor on a project folder. Only the
// editors listed here can be started, and only when the user asks.
package opener

import (
	"os/exec"
	"path/filepath"
	"syscall"

	"orbit/internal/core"
)

type Editor struct {
	Command string `json:"command"`
	Name    string `json:"name"`
}

var known = []Editor{
	{"code", "VS Code"}, {"codium", "VSCodium"}, {"code-oss", "Code OSS"}, {"cursor", "Cursor"}, {"zeditor", "Zed"}, {"zed", "Zed"},
	{"goland", "GoLand"}, {"idea", "IntelliJ IDEA"}, {"pycharm", "PyCharm"}, {"webstorm", "WebStorm"}, {"clion", "CLion"},
	{"studio", "Android Studio"}, {"subl", "Sublime Text"}, {"kate", "Kate"}, {"dolphin", "Dolphin, the file manager"},
}

// Editors lists what is installed, in order of preference.
func Editors() []Editor {
	out := []Editor{}
	for _, e := range known {
		if _, err := exec.LookPath(e.Command); err == nil {
			out = append(out, e)
		}
	}
	return out
}

// Choose returns the preferred editor, or the first installed one.
func Choose(preferred string) *Editor {
	all := Editors()
	for _, e := range all {
		if e.Command == preferred {
			return &e
		}
	}
	if len(all) == 0 {
		return nil
	}
	return &all[0]
}

// Open starts the editor as its own systemd unit, so that restarting Orbit
// doesn't close it.
func Open(preferred, dir string) (*Editor, error) {
	e := Choose(preferred)
	if e == nil {
		return nil, core.InvalidError("Orbit found no editor it knows. Install one, such as VS Code or Kate.")
	}
	if !filepath.IsAbs(dir) {
		return nil, core.InvalidError("That project has no folder on this computer.")
	}
	bin, err := exec.LookPath(e.Command)
	if err != nil {
		return nil, err
	}
	if run, err := exec.LookPath("systemd-run"); err == nil {
		if exec.Command(run, "--user", "--quiet", "--collect", "--", bin, dir).Run() == nil {
			return e, nil
		}
	}
	cmd := exec.Command(bin, dir) // no user systemd, such as in a container
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if err := cmd.Start(); err != nil {
		return nil, core.InvalidError("Orbit couldn't start " + e.Name + ".")
	}
	go cmd.Wait()
	return e, nil
}
