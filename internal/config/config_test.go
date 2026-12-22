package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLoad(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_DATA_HOME", "")
	t.Setenv("ORBIT_LISTEN", "")
	t.Setenv("ORBIT_DATA_DIR", "")
	file := filepath.Join(home, "config.toml")
	t.Setenv("ORBIT_CONFIG", file)
	c, err := Load()
	if err != nil || c.Listen != "127.0.0.1:4747" || c.DataDir != filepath.Join(home, ".local/share/orbit") {
		t.Fatalf("defaults: %+v %v", c, err)
	}
	for body, ok := range map[string]bool{
		`listen = "127.0.0.1:5000"`:   true,
		`log_level = "debug"`:         true,
		`listen = "0.0.0.0:4747"`:     false,
		`listen = "192.168.1.4:4747"`: false,
		`lissten = "x"`:               false,
		`listen = `:                   false,
	} {
		os.WriteFile(file, []byte(body), 0o600)
		if _, err := Load(); (err == nil) != ok {
			t.Errorf("%s: %v", body, err)
		}
	}
}
