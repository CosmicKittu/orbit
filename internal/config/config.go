// Package config reads the few options that are needed before the database is
// open. Everything else is a setting in the app.
package config

import (
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"net"
	"net/url"
	"os"
	"path/filepath"

	"github.com/BurntSushi/toml"
)

type Config struct {
	Listen   string     `toml:"listen"`
	DataDir  string     `toml:"data_dir"`
	LogLevel slog.Level `toml:"log_level"`

	// Where ActivityWatch listens. Only needed when its port was changed.
	ActivityWatch string `toml:"activitywatch"`

	PhonePort int `toml:"phone_port"` // only used while phone sync is on

	// TestAI replaces every AI service with a stand-in on this computer. Only
	// the tests set it, through ORBIT_TEST_AI.
	TestAI string `toml:"-"`
}

func (c Config) Database() string { return filepath.Join(c.DataDir, "orbit.db") }
func (c Config) Spool() string    { return filepath.Join(c.DataDir, "spool") }
func (c Config) Backups() string  { return filepath.Join(c.DataDir, "backups") }
func (c Config) Secrets() string  { return filepath.Join(c.DataDir, "keys.json") }
func (c Config) URL() string      { return "http://" + c.Listen }

// Path is where the config file is looked for.
func Path() (string, error) {
	if p := os.Getenv("ORBIT_CONFIG"); p != "" {
		return p, nil
	}
	dir, err := os.UserConfigDir()
	return filepath.Join(dir, "orbit", "config.toml"), err
}

// Load merges defaults, the optional file, and ORBIT_LISTEN / ORBIT_DATA_DIR.
func Load() (Config, error) {
	c := Config{Listen: "127.0.0.1:4747", ActivityWatch: "http://127.0.0.1:5600", PhonePort: 4748}
	path, err := Path()
	if err != nil {
		return c, err
	}
	meta, err := toml.DecodeFile(path, &c)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return c, fmt.Errorf("%s: %w", path, err)
	}
	if extra := meta.Undecoded(); len(extra) > 0 {
		return c, fmt.Errorf("%s: unknown option %q", path, extra[0].String())
	}
	if v := os.Getenv("ORBIT_LISTEN"); v != "" {
		c.Listen = v
	}
	if v := os.Getenv("ORBIT_DATA_DIR"); v != "" {
		c.DataDir = v
	}
	if v := os.Getenv("ORBIT_ACTIVITYWATCH"); v != "" {
		c.ActivityWatch = v
	}
	if u, err := url.Parse(c.ActivityWatch); err != nil || u.Scheme != "http" || !local(u.Hostname()) {
		return c, fmt.Errorf("activitywatch must be a local address such as http://127.0.0.1:5600, not %q", c.ActivityWatch)
	}
	if v := os.Getenv("ORBIT_TEST_AI"); v != "" {
		if u, err := url.Parse(v); err != nil || !local(u.Hostname()) {
			return c, errors.New("ORBIT_TEST_AI must be a local address")
		}
		c.TestAI = v
	}
	if c.DataDir == "" {
		base := os.Getenv("XDG_DATA_HOME")
		if base == "" {
			home, err := os.UserHomeDir()
			if err != nil {
				return c, err
			}
			base = filepath.Join(home, ".local", "share")
		}
		c.DataDir = filepath.Join(base, "orbit")
	}
	if c.DataDir, err = filepath.Abs(c.DataDir); err != nil {
		return c, err
	}
	host, _, err := net.SplitHostPort(c.Listen)
	if err != nil {
		return c, fmt.Errorf("listen must look like 127.0.0.1:4747: %w", err)
	}
	// The API has no login, so it may only be reachable from this computer.
	if !local(host) {
		return c, fmt.Errorf("listen must be a local address such as 127.0.0.1, not %q", host)
	}
	return c, nil
}

func local(host string) bool {
	ip := net.ParseIP(host)
	return host == "localhost" || ip != nil && ip.IsLoopback()
}
