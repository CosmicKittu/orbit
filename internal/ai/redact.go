package ai

import "regexp"

var secrets = []*regexp.Regexp{
	regexp.MustCompile(`(?s)-----BEGIN [A-Z ]*PRIVATE KEY-----.*?(?:-----END [A-Z ]*PRIVATE KEY-----|$)`),
	regexp.MustCompile(`\b(?:gh[pousr]_|github_pat_|glpat-|sk-|pk_|rk_|nvapi-|AIza|ya29\.|xox[abprs]-|AKIA|ASIA|hf_|npm_)[A-Za-z0-9_\-./]{8,}`),
	regexp.MustCompile(`\beyJ[A-Za-z0-9_-]{8,}\.[A-Za-z0-9_-]{8,}(?:\.[A-Za-z0-9_-]*)?`), // signed web tokens
	regexp.MustCompile(`\b[A-Fa-f0-9]{32,}\b`),
	regexp.MustCompile(`\b[A-Za-z0-9+/_-]{40,}={0,2}`),
}

var (
	labelled = regexp.MustCompile(`(?i)\b(pass(?:word|phrase|wd|code)?|pwd|pin|otp|cvv|secret|token|api[ _-]?key|bearer)\b(\s+is\s+|\s*[=:]\s*)("[^"]*"|'[^']*'|\S+)`)
	// Without a sign in between, only a value with a digit counts, so that
	// "password hashing" stays readable.
	unlabelled = regexp.MustCompile(`(?i)\b(pass(?:word|phrase|wd|code)|pin|otp|cvv|token|bearer)(\s+)(\S*\d\S*)`)
	login      = regexp.MustCompile(`(\b[a-z][a-z0-9+.-]*://)[^/\s:@]+:[^/\s@]+@`)
	email      = regexp.MustCompile(`[A-Za-z0-9._%+-]+@[A-Za-z0-9.-]+\.[A-Za-z]{2,}`)
	number     = regexp.MustCompile(`\+?\d[\d \-()]{8,}\d`) // phone, card and account numbers
	home       = regexp.MustCompile(`/(?:home|Users)/[^/\s]+`)
	date       = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}(?: \d{4}-\d{2}-\d{2})*$`)
)

// Redact removes what looks like a secret or a way to reach someone. It works
// on patterns, so it can miss things. That is why the user can look first.
func Redact(s string) string {
	for _, r := range secrets {
		s = r.ReplaceAllString(s, "[secret]")
	}
	s = login.ReplaceAllString(s, "$1[secret]@")
	s = labelled.ReplaceAllString(s, "$1$2[secret]")
	s = unlabelled.ReplaceAllString(s, "$1$2[secret]")
	s = email.ReplaceAllString(s, "[email]")
	s = home.ReplaceAllString(s, "~")
	return number.ReplaceAllStringFunc(s, func(m string) string {
		if date.MatchString(m) {
			return m
		}
		return "[number]"
	})
}
