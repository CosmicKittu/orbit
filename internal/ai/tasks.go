package ai

import (
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"orbit/internal/core"
)

// Each job is a request plus a check of the answer. Whatever doesn't fit the
// expected form is dropped, never guessed at.

const unusable = ErrOff("The AI's answer couldn't be used, so nothing changed.")

// SortThought asks what a thought contains.
func SortThought(body string, today time.Time) Request {
	return Request{Purpose: "sort a thought", JSON: true, Data: map[string]string{"thought": body, "today": today.Format("2006-01-02, Monday")},
		System: `Split the thought into the separate things in it, at most 8. Keep the person's own words, shortened to one line each. Skip small talk.
Answer with JSON: {"items":[{"kind":"task|idea|reminder|learning|project|goal","title":"..."}]}`}
}

// SortedThought checks the answer. Dates only come from the rules, because an
// AI must not create deadlines.
func SortedThought(a Answer, byRules []core.Suggestion) ([]core.Suggestion, error) {
	var in struct {
		Items []struct {
			Kind  string `json:"kind"`
			Title string `json:"title"`
		} `json:"items"`
	}
	if parse(a.Text, &in) != nil {
		return nil, unusable
	}
	var out []core.Suggestion
	for _, i := range in.Items {
		title := line(i.Title, 200)
		if title == "" || !slices.Contains(core.SuggestionKinds, i.Kind) || len(out) == 8 {
			continue
		}
		g := core.Suggestion{Kind: i.Kind, Title: title, Method: a.By}
		for _, r := range byRules {
			if r.DueOn != nil && overlap(r.Title, title) >= 0.5 {
				g.DueOn = r.DueOn
			}
		}
		out = append(out, g)
	}
	if len(out) == 0 {
		return nil, unusable
	}
	return out, nil
}

// line keeps one line of reasonable length.
func line(s string, most int) string {
	s = strings.Join(strings.Fields(s), " ")
	if r := []rune(s); len(r) > most {
		s = strings.TrimSpace(string(r[:most])) + "…"
	}
	return s
}

// overlap is the share of a's words that also occur in b.
func overlap(a, b string) float64 {
	words := strings.Fields(strings.ToLower(a))
	if len(words) == 0 {
		return 0
	}
	in := strings.Fields(strings.ToLower(b))
	n := 0
	for _, w := range words {
		if slices.Contains(in, w) {
			n++
		}
	}
	return float64(n) / float64(len(words))
}

func SmallerSteps(title, notes, project, why string) Request {
	return Request{Purpose: "smaller steps", JSON: true, Data: map[string]string{"task": title, "notes": notes, "project": project, "why_this_project": why},
		System: `The person can't get started on this task. Give a first step that takes at most two minutes and needs no decision, such as opening one file and writing one line. Then the next steps, at most 5, each under 30 minutes.
Answer with JSON: {"first":"...","steps":["..."]}`}
}

type Steps struct {
	First string   `json:"first"`
	Steps []string `json:"steps"`
}

func CheckSteps(a Answer) (Steps, error) {
	var s Steps
	if parse(a.Text, &s) != nil || line(s.First, 200) == "" {
		return Steps{}, unusable
	}
	s.First = line(s.First, 200)
	s.Steps = lines(s.Steps, 5)
	return s, nil
}

func lines(in []string, most int) []string {
	out := []string{}
	for _, x := range in {
		if x = line(x, 200); x != "" && len(out) < most {
			out = append(out, x)
		}
	}
	return out
}

func Milestones(p core.Project, existing, tasks []string) Request {
	return Request{Purpose: "milestones", JSON: true, Data: map[string]any{"project": p.Name, "why": p.Why, "problem": p.Problem, "want_to_learn": p.Learn,
		"outcome": p.Outcome, "done_when": p.DoneWhen, "milestones": existing, "open_tasks": tasks},
		System: `Suggest 3 to 5 further milestones that lead to the end of this project. A milestone is a result someone could see, not an activity. The first must be reachable within a week.
Answer with JSON: {"milestones":["..."]}`}
}

func CheckMilestones(a Answer, existing []string) ([]string, error) {
	var in struct {
		Milestones []string `json:"milestones"`
	}
	if parse(a.Text, &in) != nil {
		return nil, unusable
	}
	out := slices.DeleteFunc(lines(in.Milestones, 5), func(m string) bool {
		return slices.ContainsFunc(existing, func(e string) bool { return strings.EqualFold(e, m) })
	})
	if len(out) == 0 {
		return nil, unusable
	}
	return out, nil
}

// Reflect asks for a few sentences about one day.
func Reflect(facts any) Request {
	return Request{Purpose: "reflect on a day", Data: facts,
		System: `These are facts about one day. Write 2 to 4 sentences to the person ("you"): what the day was mostly about, one connection they may not have noticed, and one small way to continue. If there is little data, say so in one sentence and stop. Plain text, no lists, no headings.`}
}

func CheckText(a Answer, most int) (string, error) {
	r := []rune(strings.TrimSpace(a.Text))
	if len(r) == 0 {
		return "", unusable
	}
	if len(r) > most {
		r = append(r[:most], '…')
	}
	return string(r), nil
}

// Record is one numbered thing an answer may point to.
type Record struct {
	N       int    `json:"n"`
	Kind    string `json:"kind"`
	Date    string `json:"date"`
	Project string `json:"project,omitempty"`
	Text    string `json:"text"`
}

func Ask(question string, records []Record, facts any, today time.Time) Request {
	return Request{Purpose: "answer a question", Data: map[string]any{"question": question, "today": today.Format("2006-01-02, Monday"), "records": records, "facts": facts},
		System: `Answer the question from the records and facts only, in at most 5 sentences. After every statement put the number of the record it comes from, like [3]. Statements from facts need no number. If the records and facts don't contain the answer, reply with exactly: NOT RECORDED`}
}

var cite = regexp.MustCompile(`\[(\d+(?:\s*,\s*\d+)*)\]`)

// CheckAsk returns the answer and the records it points to. An answer that
// points to nothing real is refused.
func CheckAsk(a Answer, records []Record, hasFacts bool) (text string, used []int, err error) {
	text, err = CheckText(a, 2000)
	if err != nil {
		return
	}
	if strings.Contains(strings.ToUpper(text), "NOT RECORDED") {
		return "", nil, nil
	}
	bad := false
	text = cite.ReplaceAllStringFunc(text, func(m string) string {
		var keep []string
		for _, x := range strings.Split(strings.Trim(m, "[]"), ",") {
			n, _ := strconv.Atoi(strings.TrimSpace(x))
			if !slices.ContainsFunc(records, func(r Record) bool { return r.N == n }) {
				bad = true
				continue
			}
			if !slices.Contains(used, n) {
				used = append(used, n)
			}
			keep = append(keep, fmt.Sprintf("[%d]", n))
		}
		return strings.Join(keep, "")
	})
	if bad || len(used) == 0 && !hasFacts {
		return "", nil, ErrOff("The AI's answer didn't match your records, so Orbit left it out.")
	}
	return text, used, nil
}
