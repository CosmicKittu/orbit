package gitwatch

import (
	"slices"
	"strings"
	"testing"
)

func TestLanguages(t *testing.T) {
	names := []string{"main.go", "a/b.go", "web/x.TSX", "web/node_modules/a.js", "web/node_modules/b.js", "README.md", "vendor/x.c"}
	if got := languages(strings.Join(names, "\x00")); !slices.Equal(got, []string{"Go", "TypeScript"}) {
		t.Error(got)
	}
	for range 60 {
		names = append(names, "y.go")
	}
	if got := languages(strings.Join(names, "\x00")); !slices.Equal(got, []string{"Go"}) {
		t.Error("one file among many isn't what it is written in:", got)
	}
	if got := languages(""); got == nil || len(got) != 0 {
		t.Error("an empty list, so that it isn't read again and again:", got)
	}
}
