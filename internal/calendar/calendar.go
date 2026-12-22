// Package calendar reads upcoming events from a calendar's private iCal
// address. The address only allows reading, so nothing can be changed.
package calendar

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"time"

	"orbit/internal/core"
	"orbit/internal/source"

	"github.com/teambition/rrule-go"
)

const (
	Source = "calendar"
	ahead  = 30 * 24 * time.Hour
)

type Store interface {
	core.SettingsStore
	PutEvents(ctx context.Context, events []core.Event) error
	DeleteEventsFrom(ctx context.Context, source string, from time.Time) error
}

type Client struct {
	source.Tracker
	Store   Store
	Address func() string
	Loc     *time.Location
	Clock   func() time.Time
	HTTP    *http.Client
}

func New(store Store, address func() string, loc *time.Location) *Client {
	return &Client{Store: store, Address: address, Loc: loc, Clock: time.Now, HTTP: &http.Client{Timeout: 30 * time.Second}}
}

// CheckAddress accepts only encrypted addresses.
func CheckAddress(raw string) error {
	u, err := url.Parse(strings.Replace(raw, "webcal://", "https://", 1))
	if err != nil || u.Scheme != "https" || u.Host == "" {
		return core.InvalidError("Paste the secret address in iCal format. It starts with https:// and ends with .ics.")
	}
	return nil
}

func (c *Client) Sync(ctx context.Context) error {
	address := strings.Replace(c.Address(), "webcal://", "https://", 1)
	if address == "" {
		c.Off("Add your calendar's secret address to see what's coming up.")
		return nil
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		c.Problem("The calendar address isn't valid.")
		return nil
	}
	res, err := c.HTTP.Do(req)
	if err != nil { // the error text would show the secret address
		if ctx.Err() == nil {
			c.Problem("The calendar can't be reached right now.")
		}
		return nil
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		c.Problem(fmt.Sprintf("The calendar answered with status %d. Its address may have been reset.", res.StatusCode))
		return nil
	}
	now := c.Clock()
	events, err := Parse(io.LimitReader(res.Body, 32<<20), now, now.Add(ahead), c.Loc)
	if err != nil {
		c.Problem(err.Error())
		return nil
	}
	if err := c.Store.DeleteEventsFrom(ctx, Source, now); err != nil {
		return err
	}
	if err := c.Store.PutEvents(ctx, events); err != nil {
		return err
	}
	c.Good(now, "")
	return nil
}

// Detail is stored with each event.
type Detail struct {
	AllDay   bool `json:"all_day"`
	Deadline bool `json:"deadline"`
}

var deadline = regexp.MustCompile(`(?i)\b(due|deadline|exam|submit|submission|hand[ -]?in|assignment|quiz|midterm|viva|interview|test)\b`)

type entry struct {
	uid, summary, status string
	start, end           time.Time
	allDay               bool
	rule                 string
	excluded, added      []time.Time
	replaces             *time.Time // this entry changes one occurrence of a series
}

// Parse returns the events that start inside the window, repeated ones
// expanded, oldest first.
func Parse(r io.Reader, from, to time.Time, loc *time.Location) ([]core.Event, error) {
	entries, err := read(r, loc)
	if err != nil {
		return nil, err
	}
	changed := map[string]bool{}
	key := func(uid string, at time.Time) string { return uid + "|" + at.UTC().Format(time.RFC3339) }
	for _, e := range entries {
		if e.replaces != nil {
			changed[key(e.uid, *e.replaces)] = true
		}
	}
	var out []core.Event
	add := func(e entry, at time.Time) {
		if e.status == "CANCELLED" || at.Before(from) || !at.Before(to) || e.summary == "" {
			return
		}
		payload, _ := json.Marshal(Detail{e.allDay, deadline.MatchString(e.summary)})
		end := at.Add(e.end.Sub(e.start)).UTC()
		out = append(out, core.Event{Source: Source, Kind: "calendar", ExternalID: key(e.uid, at), OccurredAt: at.UTC(), EndedAt: &end, Title: e.summary, Payload: payload})
	}
	for _, e := range entries {
		if e.rule == "" {
			add(e, e.start)
			continue
		}
		opt, err := rrule.StrToROption(e.rule)
		if err != nil {
			add(e, e.start) // an unusual rule still shows its first date
			continue
		}
		opt.Dtstart = e.start
		rule, err := rrule.NewRRule(*opt)
		if err != nil {
			continue
		}
		var set rrule.Set
		set.RRule(rule)
		for _, x := range e.excluded {
			set.ExDate(x)
		}
		for _, x := range e.added {
			set.RDate(x)
		}
		for _, at := range set.Between(from, to, true) {
			if !changed[key(e.uid, at)] {
				add(e, at)
			}
		}
	}
	slices.SortFunc(out, func(a, b core.Event) int { return a.OccurredAt.Compare(b.OccurredAt) })
	return out, nil
}

func read(r io.Reader, loc *time.Location) ([]entry, error) {
	var lines []string
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 64<<10), 4<<20)
	for sc.Scan() {
		l := strings.TrimSuffix(sc.Text(), "\r")
		if len(lines) > 0 && (strings.HasPrefix(l, " ") || strings.HasPrefix(l, "\t")) { // a folded line goes on
			lines[len(lines)-1] += l[1:]
			continue
		}
		lines = append(lines, l)
	}
	if err := sc.Err(); err != nil {
		return nil, errors.New("The calendar can't be read.")
	}
	if len(lines) == 0 || !strings.HasPrefix(lines[0], "BEGIN:VCALENDAR") {
		return nil, errors.New("That address doesn't lead to a calendar.")
	}
	var out []entry
	var e *entry
	depth := 0 // alarms sit inside events and have their own fields
	for _, l := range lines {
		head, value, ok := strings.Cut(l, ":")
		if !ok {
			continue
		}
		name, params, _ := strings.Cut(head, ";")
		if strings.Contains(params, `"`) { // a quoted parameter may hold a colon
			if i := strings.Index(l, `":`); i > 0 {
				params, value = l[len(name)+1:i+1], l[i+2:]
			}
		}
		name = strings.ToUpper(name)
		switch {
		case name == "BEGIN" && value == "VEVENT":
			e = &entry{}
		case name == "BEGIN" && e != nil:
			depth++
		case name == "END" && value == "VEVENT" && e != nil:
			if !e.start.IsZero() {
				if e.end.Before(e.start) {
					e.end = e.start
				}
				out = append(out, *e)
			}
			e, depth = nil, 0
		case name == "END" && depth > 0:
			depth--
		case e == nil || depth > 0:
		case name == "UID":
			e.uid = value
		case name == "SUMMARY":
			e.summary = strings.TrimSpace(strings.NewReplacer(`\n`, " ", `\N`, " ", `\,`, ",", `\;`, ";", `\\`, `\`).Replace(value))
		case name == "STATUS":
			e.status = strings.ToUpper(value)
		case name == "RRULE":
			e.rule = value
		case name == "DTSTART":
			e.start, e.allDay = when(value, params, loc)
		case name == "DTEND":
			e.end, _ = when(value, params, loc)
		case name == "RECURRENCE-ID":
			if t, _ := when(value, params, loc); !t.IsZero() {
				e.replaces = &t
			}
		case name == "EXDATE" || name == "RDATE":
			for _, v := range strings.Split(value, ",") {
				if t, _ := when(v, params, loc); !t.IsZero() {
					if name == "EXDATE" {
						e.excluded = append(e.excluded, t)
					} else {
						e.added = append(e.added, t)
					}
				}
			}
		}
	}
	return out, nil
}

// when reads a date or time. The result is zero when it can't be read.
func when(value, params string, loc *time.Location) (t time.Time, allDay bool) {
	for _, p := range strings.Split(params, ";") {
		if k, v, _ := strings.Cut(p, "="); strings.EqualFold(k, "TZID") {
			if l, err := time.LoadLocation(strings.Trim(v, `"`)); err == nil {
				loc = l
			}
		}
	}
	if len(value) == 8 {
		t, _ = time.ParseInLocation("20060102", value, loc)
		return t, true
	}
	if strings.HasSuffix(value, "Z") {
		t, _ = time.Parse("20060102T150405Z", value)
		return t, false
	}
	t, _ = time.ParseInLocation("20060102T150405", value, loc)
	return t, false
}
