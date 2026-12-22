package capture

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"orbit/internal/core"
	"orbit/internal/store/sqlite"
)

// A Tuesday.
var today = time.Date(2026, 12, 22, 23, 30, 0, 0, time.FixedZone("IST", 19800))

func TestSuggest(t *testing.T) {
	type want struct{ kind, title, due string }
	for body, wants := range map[string][]want{
		"Learn ROS 2 after finishing Go. Maybe build a robot simulator. Also need to revise binary trees tomorrow.": {
			{"learning", "Learn ROS 2 after finishing Go", ""},
			{"idea", "Build a robot simulator", ""},
			{"task", "Revise binary trees", "2026-12-23"},
		},
		"remind me to call mum on friday":        {{"reminder", "Call mum", "2026-12-25"}},
		"pay rent by 1 Jan":                      {{"task", "Pay rent", "2027-01-01"}},
		"submit the form next monday":            {{"task", "Submit the form", "2026-12-28"}},
		"finish report next friday":              {{"task", "Finish report", "2027-01-01"}},
		"renew passport in 2 weeks":              {{"task", "Renew passport", "2027-01-05"}},
		"goal: read 12 books":                    {{"goal", "Read 12 books", ""}},
		"new project: tiny shell":                {{"project", "Tiny shell", ""}},
		"upgrade to v1.2 of example.com library": {{"idea", "Upgrade to v1.2 of example.com library", ""}},
		"- fix login\n- [ ] email the professor": {{"task", "Fix login", ""}, {"task", "Email the professor", ""}},
		"tomorrow":                               {{"task", "Tomorrow", "2026-12-23"}},
		"भाषा सीखना":                             {{"idea", "भाषा सीखना", ""}},
		"party 31 Feb":                           {{"idea", "Party 31 Feb", ""}},
		"...":                                    nil,
	} {
		got := Suggest(body, today)
		if len(got) != len(wants) {
			t.Errorf("%q: got %d parts %+v", body, len(got), got)
			continue
		}
		for i, w := range wants {
			due := ""
			if got[i].DueOn != nil {
				due = *got[i].DueOn
			}
			if (want{got[i].Kind, got[i].Title, due}) != w {
				t.Errorf("%q part %d: got %s %q %q, want %+v", body, i, got[i].Kind, got[i].Title, due, w)
			}
		}
	}
}

func TestSpoolKeepsThoughtsUntilStored(t *testing.T) {
	ctx := context.Background()
	store, err := sqlite.Open(ctx, filepath.Join(t.TempDir(), "o.db"))
	if err != nil {
		t.Fatal(err)
	}
	spool := Spool{Dir: filepath.Join(t.TempDir(), "spool")}
	if n, err := spool.Import(ctx, store, time.UTC); n != 0 || err != nil {
		t.Fatal("a missing folder is not an error", n, err)
	}
	c := core.Capture{ID: core.NewID(), Body: "call the bank tomorrow", Source: "cli", CreatedAt: today}
	if err := spool.Write(c); err != nil {
		t.Fatal(err)
	}
	bad := filepath.Join(spool.Dir, "bad.json")
	if err := os.WriteFile(bad, []byte("{half"), 0o600); err != nil {
		t.Fatal(err)
	}
	// The daemon already has this thought, as after a timeout.
	if _, err := store.AddCapture(ctx, c); err != nil {
		t.Fatal(err)
	}
	if n, err := spool.Import(ctx, store, time.UTC); n != 1 || err != nil {
		t.Fatal(n, err)
	}
	all, _ := store.Captures(ctx, false, 10)
	if len(all) != 1 || all[0].Body != c.Body {
		t.Fatalf("want the thought once, got %+v", all)
	}
	if _, err := os.Stat(bad + ".unreadable"); err != nil {
		t.Error("an unreadable file must be kept:", err)
	}

	// With the database closed, the file has to survive.
	c.ID = core.NewID()
	if err := spool.Write(c); err != nil {
		t.Fatal(err)
	}
	store.Close()
	if _, err := spool.Import(ctx, store, time.UTC); err == nil {
		t.Fatal("expected an error from a closed database")
	}
	if _, err := os.Stat(filepath.Join(spool.Dir, c.ID+".json")); err != nil {
		t.Error("the thought was lost:", err)
	}
}
