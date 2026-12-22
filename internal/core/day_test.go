package core

import (
	"testing"
	"time"
)

func TestADayBeginsAtFour(t *testing.T) {
	loc, err := time.LoadLocation("Europe/Berlin")
	if err != nil {
		t.Fatal(err)
	}
	for now, want := range map[string]string{
		"2026-12-23 03:59": "2026-12-22 04:00", // still the evening before
		"2026-12-23 04:00": "2026-12-23 04:00",
		"2026-03-29 12:00": "2026-03-29 04:00", // the clock changed that night
		"2026-10-25 12:00": "2026-10-25 04:00",
	} {
		at, _ := time.ParseInLocation("2006-01-02 15:04", now, loc)
		if got := StartOfDay(at, loc).Format("2006-01-02 15:04"); got != want {
			t.Errorf("%s: %s, want %s", now, got, want)
		}
	}
	if d, err := ParseDay("2026-03-29", loc); err != nil || d.Format("2006-01-02 15:04") != "2026-03-29 04:00" {
		t.Error(d, err)
	}
}
