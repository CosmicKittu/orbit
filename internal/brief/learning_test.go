package brief

import "testing"

func TestWebAddress(t *testing.T) {
	for remote, want := range map[string]string{
		"git@github.com:me/x.git":        "https://github.com/me/x",
		"https://github.com/me/x.git":    "https://github.com/me/x",
		"ssh://git@gitlab.com/me/x.git":  "https://gitlab.com/me/x",
		"git@work.internal:secret/x.git": "",
		"/home/me/x":                     "",
		"":                               "",
	} {
		if got := webAddress(remote); got != want {
			t.Errorf("%q: %q, want %q", remote, got, want)
		}
	}
}
