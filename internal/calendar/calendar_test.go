package calendar

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"orbit/internal/store/sqlite"
)

// SAMPLE DATA in the shape Google Calendar exports.
const sample = `BEGIN:VCALENDAR
PRODID:-//Google Inc//Google Calendar 70.9054//EN
BEGIN:VEVENT
DTSTART;TZID=Asia/Kolkata:20260302T100000
DTEND;TZID=Asia/Kolkata:20260302T110000
RRULE:FREQ=WEEKLY;BYDAY=MO
EXDATE;TZID=Asia/Kolkata:20260316T100000
UID:lecture@sample
SUMMARY:Operating Systems lecture
BEGIN:VALARM
SUMMARY:Not this
END:VALARM
END:VEVENT
BEGIN:VEVENT
DTSTART;TZID=Asia/Kolkata:20260323T140000
DTEND;TZID=Asia/Kolkata:20260323T150000
RECURRENCE-ID;TZID=Asia/Kolkata:20260323T100000
UID:lecture@sample
SUMMARY:Operating Systems lecture\, moved
END:VEVENT
BEGIN:VEVENT
DTSTART;VALUE=DATE:20260312
DTEND;VALUE=DATE:20260313
UID:exam@sample
SUMMARY:Physics
  midterm
END:VEVENT
BEGIN:VEVENT
DTSTART:20260311T093000Z
DTEND:20260311T100000Z
UID:gone@sample
STATUS:CANCELLED
SUMMARY:Cancelled call
END:VEVENT
END:VCALENDAR
`

var now = time.Date(2026, 3, 8, 12, 0, 0, 0, time.UTC)

func TestParse(t *testing.T) {
	loc, _ := time.LoadLocation("Asia/Kolkata")
	events, err := Parse(strings.NewReader(strings.ReplaceAll(sample, "\n", "\r\n")), now, now.AddDate(0, 0, 21), loc)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, e := range events {
		var d Detail
		json.Unmarshal(e.Payload, &d)
		s := e.OccurredAt.In(loc).Format("02 15:04 ") + e.Title
		if d.Deadline {
			s += " !"
		}
		got = append(got, s)
	}
	want := "09 10:00 Operating Systems lecture\n12 00:00 Physics midterm !\n23 14:00 Operating Systems lecture, moved"
	if s := strings.Join(got, "\n"); s != want {
		t.Errorf("got\n%s\nwant\n%s", s, want)
	}
	if _, err := Parse(strings.NewReader("<html>"), now, now, loc); err == nil {
		t.Error("a web page isn't a calendar")
	}
}

func TestSyncForgetsRemovedEvents(t *testing.T) {
	body := sample
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Write([]byte(body)) }))
	defer srv.Close()
	ctx := context.Background()
	store, err := sqlite.Open(ctx, filepath.Join(t.TempDir(), "o.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	c := New(store, func() string { return srv.URL + "/secret.ics" }, time.UTC)
	c.Clock = func() time.Time { return now }
	count := func() int {
		if err := c.Sync(ctx); err != nil {
			t.Fatal(err)
		}
		e, _ := store.Events(ctx, now, now.AddDate(0, 1, 0), nil, 100)
		return len(e)
	}
	if n := count(); n != 5 { // four weeks of lectures less one, and the exam
		t.Errorf("got %d events", n)
	}
	body = "BEGIN:VCALENDAR\nEND:VCALENDAR\n"
	if n := count(); n != 0 {
		t.Errorf("%d events are left", n)
	}
	srv.Close()
	count()
	if s := c.Status(); s.OK || strings.Contains(s.Message, "secret") {
		t.Errorf("status: %+v", s)
	}
}

func TestAddress(t *testing.T) {
	for in, ok := range map[string]bool{"https://calendar.google.com/calendar/ical/x/private-y/basic.ics": true, "webcal://a.example/b.ics": true, "http://a.example/b.ics": false, "file:///etc/passwd": false, "x": false} {
		if (CheckAddress(in) == nil) != ok {
			t.Errorf("%s: want %v", in, ok)
		}
	}
}
