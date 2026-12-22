// Package capture turns a brain dump into suggestions using fixed rules, and
// keeps thoughts safe on disk while the daemon is not running.
package capture

import (
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"orbit/internal/core"
)

var (
	// A sentence ends at a line break, or at punctuation followed by a space.
	// "v1.2" and "example.com" stay whole.
	sentenceEnd = regexp.MustCompile(`\n+|[.!?;]+(?:\s+|$)`)
	listMarker  = regexp.MustCompile(`^(?:[-*•]\s+|\d+[.)]\s+|\[[ xX]?\]\s+)+`)
	filler      = regexp.MustCompile(`(?i)^(?:also|and|then|oh|ok|okay|plus|so|btw)\b[,\s]*`)

	remind  = regexp.MustCompile(`(?i)^(?:remind me (?:to|about)|reminder:?|remember to|don'?t forget (?:to)?)\s*`)
	hedge   = regexp.MustCompile(`(?i)^(?:maybe|perhaps|what if|idea:?|(?:i )?(?:could|might)|it would be (?:cool|nice|fun) to|would be (?:cool|nice|fun) to)\b[:,\s]*(?:i )?`)
	goal    = regexp.MustCompile(`(?i)^(?:(?:my )?goal(?: is)?(?: to)?:?\s+|i want to become\b)`)
	project = regexp.MustCompile(`(?i)^(?:new project:?|project:|start (?:a|the) (?:new )?project(?: called| named)?:?)\s+`)
	need    = regexp.MustCompile(`(?i)^(?:i )?(?:need to|have to|must|should|gotta|got to|todo:?|to do:|task:)\s+`)
	want    = regexp.MustCompile(`(?i)^(?:i )?(?:want to|wanna|would like to)\s+`)
	learn   = regexp.MustCompile(`(?i)^(?:learn|study|understand|read up on|look into|explore|take a course)\b`)
	action  = regexp.MustCompile(`(?i)^(?:add|answer|apply|ask|book|build|buy|call|cancel|check|clean|complete|create|debug|deploy|design|download|email|finish|fix|implement|install|make|message|move|order|pay|practi[cs]e|prepare|push|read|refactor|remove|renew|reply|review|revise|send|set up|solve|submit|test|update|upload|write)\b`)
)

// Suggest splits a brain dump and guesses what each part is. Every guess
// stays a suggestion until the user accepts it. today decides what
// "tomorrow" means and must be in the user's timezone.
func Suggest(body string, today time.Time) []core.Suggestion {
	var out []core.Suggestion
	for _, part := range sentenceEnd.Split(body, -1) {
		part = listMarker.ReplaceAllString(strings.TrimSpace(part), "")
		for filler.MatchString(part) {
			part = strings.TrimSpace(filler.ReplaceAllString(part, ""))
		}
		if utf8.RuneCountInString(part) < 2 {
			continue
		}
		out = append(out, classify(part, today))
	}
	return out
}

func classify(text string, today time.Time) core.Suggestion {
	rest, due := extractDate(text, today)
	kind := "idea"
	switch {
	case remind.MatchString(rest):
		kind, rest = "reminder", remind.ReplaceAllString(rest, "")
	case project.MatchString(rest):
		kind, rest = "project", project.ReplaceAllString(rest, "")
	case goal.MatchString(rest):
		kind = "goal"
		if !strings.HasPrefix(strings.ToLower(rest), "i want") {
			rest = goal.ReplaceAllString(rest, "")
		}
	case hedge.MatchString(rest):
		rest = hedge.ReplaceAllString(rest, "")
	case need.MatchString(rest):
		kind, rest = "task", need.ReplaceAllString(rest, "")
	default:
		rest = want.ReplaceAllString(rest, "")
		switch {
		case learn.MatchString(rest) && due == nil:
			kind = "learning"
		case action.MatchString(rest), due != nil:
			kind = "task"
		}
	}
	rest = capitalize(strings.Trim(rest, " ,:-"))
	if rest == "" { // the rules removed everything, so show the original words
		rest = capitalize(text)
	}
	return core.Suggestion{Kind: kind, Title: rest, DueOn: due, Method: "rules", Status: "pending"}
}

func capitalize(s string) string {
	r, n := utf8.DecodeRuneInString(s)
	if n == 0 {
		return s
	}
	return string(unicode.ToUpper(r)) + s[n:]
}

const months = `jan(?:uary)?|feb(?:ruary)?|mar(?:ch)?|apr(?:il)?|may|june?|july?|aug(?:ust)?|sep(?:t(?:ember)?)?|oct(?:ober)?|nov(?:ember)?|dec(?:ember)?`

var (
	isoDate  = regexp.MustCompile(`(?i)\s*\b(?:on |by |before |due )?(\d{4}-\d{2}-\d{2})\b`)
	relative = regexp.MustCompile(`(?i)\s*\b(?:by |before |due )?(?:the )?(today|tonight|tomorrow|day after tomorrow)\b`)
	inSpan   = regexp.MustCompile(`(?i)\s*\bin (\d{1,3}|a|one|two|three) (day|week)s?\b`)
	weekday  = regexp.MustCompile(`(?i)\s*\b(?:on |by |before |due |this )?(?:(next) )?(monday|tuesday|wednesday|thursday|friday|saturday|sunday)\b`)
	dayMonth = regexp.MustCompile(`(?i)\s*\b(?:on |by |before |due )?(?:the )?(\d{1,2})(?:st|nd|rd|th)? (?:of )?(` + months + `)\b`)
	monthDay = regexp.MustCompile(`(?i)\s*\b(?:on |by |before |due )?(` + months + `) (\d{1,2})(?:st|nd|rd|th)?\b`)
)

// extractDate finds the first plain-language day and removes it from the text.
func extractDate(text string, now time.Time) (string, *string) {
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)
	cut := func(re *regexp.Regexp, resolve func(m []string) (time.Time, bool)) (string, *string, bool) {
		loc := re.FindStringSubmatchIndex(text)
		if loc == nil {
			return "", nil, false
		}
		day, ok := resolve(re.FindStringSubmatch(text))
		if !ok {
			return "", nil, false
		}
		s := day.Format(time.DateOnly)
		return strings.TrimSpace(strings.TrimSpace(text[:loc[0]]) + " " + strings.TrimSpace(text[loc[1]:])), &s, true
	}
	calendar := func(day, month string) (time.Time, bool) {
		d, _ := strconv.Atoi(day)
		m, err := time.Parse("Jan", capitalize(strings.ToLower(month[:3])))
		if err != nil {
			return time.Time{}, false
		}
		t := time.Date(today.Year(), m.Month(), d, 0, 0, 0, 0, time.UTC)
		if t.Before(today) {
			t = time.Date(today.Year()+1, m.Month(), d, 0, 0, 0, 0, time.UTC)
		}
		return t, t.Day() == d // rejects 31 February
	}
	tries := []struct {
		re *regexp.Regexp
		fn func(m []string) (time.Time, bool)
	}{
		{isoDate, func(m []string) (time.Time, bool) {
			t, err := time.Parse(time.DateOnly, m[1])
			return t, err == nil
		}},
		{relative, func(m []string) (time.Time, bool) {
			switch strings.ToLower(m[1]) {
			case "tomorrow":
				return today.AddDate(0, 0, 1), true
			case "day after tomorrow":
				return today.AddDate(0, 0, 2), true
			}
			return today, true
		}},
		{inSpan, func(m []string) (time.Time, bool) {
			n, ok := map[string]int{"a": 1, "one": 1, "two": 2, "three": 3}[strings.ToLower(m[1])]
			if !ok {
				n, _ = strconv.Atoi(m[1])
			}
			if strings.EqualFold(m[2], "week") {
				n *= 7
			}
			return today.AddDate(0, 0, n), true
		}},
		{weekday, func(m []string) (time.Time, bool) {
			for d := 1; d <= 7; d++ {
				t := today.AddDate(0, 0, d)
				if strings.EqualFold(t.Weekday().String(), m[2]) {
					// "next Friday" means the one in the following week.
					if m[1] != "" && sameWeek(today, t) {
						t = t.AddDate(0, 0, 7)
					}
					return t, true
				}
			}
			return time.Time{}, false
		}},
		{dayMonth, func(m []string) (time.Time, bool) { return calendar(m[1], m[2]) }},
		{monthDay, func(m []string) (time.Time, bool) { return calendar(m[2], m[1]) }},
	}
	for _, t := range tries {
		if rest, due, ok := cut(t.re, t.fn); ok {
			return rest, due
		}
	}
	return text, nil
}

func sameWeek(a, b time.Time) bool {
	ay, aw := a.ISOWeek()
	by, bw := b.ISOWeek()
	return ay == by && aw == bw
}
