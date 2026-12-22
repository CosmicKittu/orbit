// Package core holds Orbit's domain types and the storage interfaces.
// It depends on nothing else in the repository.
package core

import (
	"encoding/json"
	"errors"
	"time"

	"github.com/google/uuid"
)

var (
	ErrNotFound = errors.New("not found")
	// ErrActiveLimit is returned when making one more project active would
	// exceed the user's limit.
	ErrActiveLimit = errors.New("active project limit reached")
)

// InvalidError reports input the user can correct. Its text is shown to them.
type InvalidError string

func (e InvalidError) Error() string { return string(e) }

// NewID returns a UUIDv7, which sorts by creation time and is safe to
// generate on several devices.
func NewID() string { return uuid.Must(uuid.NewV7()).String() }

type ProjectState string

const (
	Noticed   ProjectState = "noticed"
	Active    ProjectState = "active"
	Parked    ProjectState = "parked"
	Completed ProjectState = "completed"
)

type Project struct {
	ID          string       `json:"id"`
	Name        string       `json:"name"`
	State       ProjectState `json:"state"`
	StateSource string       `json:"state_source"` // auto | user
	Importance  int          `json:"importance"`   // 1 low, 2 normal, 3 high
	Why         string       `json:"why"`
	Problem     string       `json:"problem"`
	Learn       string       `json:"learn"`
	Outcome     string       `json:"outcome"`
	DoneWhen    string       `json:"done_when"`
	Objective   string       `json:"objective"`
	CreatedAt   time.Time    `json:"created_at"`
	UpdatedAt   time.Time    `json:"updated_at"`
	CompletedAt *time.Time   `json:"completed_at"`

	// Derived when read.
	MilestonesDone  int        `json:"milestones_done"`
	MilestonesTotal int        `json:"milestones_total"`
	Progress        *int       `json:"progress"` // percent, null without milestones
	OpenTasks       int        `json:"open_tasks"`
	LastActivityAt  *time.Time `json:"last_activity_at"`
	StateChangedAt  *time.Time `json:"state_changed_at"`
}

// Progress is completed milestones over total, or nil when there are none.
// Commits and time never count.
func Progress(done, total int) *int {
	if total <= 0 {
		return nil
	}
	p := done * 100 / total
	return &p
}

type ProjectPatch struct {
	Name       *string       `json:"name"`
	State      *ProjectState `json:"state"`
	Importance *int          `json:"importance"`
	Why        *string       `json:"why"`
	Problem    *string       `json:"problem"`
	Learn      *string       `json:"learn"`
	Outcome    *string       `json:"outcome"`
	DoneWhen   *string       `json:"done_when"`
	Objective  *string       `json:"objective"`
}

type Milestone struct {
	ID          string     `json:"id"`
	ProjectID   string     `json:"project_id"`
	Title       string     `json:"title"`
	Position    int        `json:"position"`
	CompletedAt *time.Time `json:"completed_at"`
	CreatedAt   time.Time  `json:"created_at"`
	UpdatedAt   time.Time  `json:"updated_at"`
}

type MilestonePatch struct {
	Title     *string `json:"title"`
	Position  *int    `json:"position"`
	Completed *bool   `json:"completed"`
}

type Task struct {
	ID              string     `json:"id"`
	ProjectID       *string    `json:"project_id"`
	ProjectName     string     `json:"project_name"`
	Title           string     `json:"title"`
	Notes           string     `json:"notes"`
	Status          string     `json:"status"` // open | done | dropped
	StartingStep    string     `json:"starting_step"`
	EstimateMinutes *int       `json:"estimate_minutes"`
	DueOn           *string    `json:"due_on"` // YYYY-MM-DD, local calendar day
	CompletedAt     *time.Time `json:"completed_at"`
	CreatedAt       time.Time  `json:"created_at"`
	UpdatedAt       time.Time  `json:"updated_at"`
}

// TaskPatch changes a task. An empty string clears ProjectID and DueOn, and
// zero clears EstimateMinutes.
type TaskPatch struct {
	Title           *string `json:"title"`
	Notes           *string `json:"notes"`
	Status          *string `json:"status"`
	StartingStep    *string `json:"starting_step"`
	EstimateMinutes *int    `json:"estimate_minutes"`
	DueOn           *string `json:"due_on"`
	ProjectID       *string `json:"project_id"`
}

type Idea struct {
	ID          string    `json:"id"`
	Title       string    `json:"title"`
	Notes       string    `json:"notes"`
	Kind        string    `json:"kind"` // idea | learning | goal
	ProjectID   *string   `json:"project_id"`
	ProjectName string    `json:"project_name"`
	CreatedAt   time.Time `json:"created_at"`
	UpdatedAt   time.Time `json:"updated_at"`
}

type IdeaPatch struct {
	Title     *string `json:"title"`
	Notes     *string `json:"notes"`
	Kind      *string `json:"kind"`
	ProjectID *string `json:"project_id"`
}

type Capture struct {
	ID          string       `json:"id"`
	Body        string       `json:"body"`
	Source      string       `json:"source"`
	CreatedAt   time.Time    `json:"created_at"`
	Suggestions []Suggestion `json:"suggestions"`
}

type Suggestion struct {
	ID         string     `json:"id"`
	CaptureID  string     `json:"capture_id"`
	Kind       string     `json:"kind"` // task | idea | reminder | learning | project | goal
	Title      string     `json:"title"`
	DueOn      *string    `json:"due_on"`
	Method     string     `json:"method"`
	Status     string     `json:"status"` // pending | accepted | dismissed
	ResultType *string    `json:"result_type"`
	ResultID   *string    `json:"result_id"`
	CreatedAt  time.Time  `json:"created_at"`
	ResolvedAt *time.Time `json:"resolved_at"`
}

// SuggestionKinds are the values Suggestion.Kind may take.
var SuggestionKinds = []string{"task", "idea", "reminder", "learning", "project", "goal"}

// AcceptOverrides lets the user correct a suggestion while accepting it.
type AcceptOverrides struct {
	Kind      *string `json:"kind"`
	Title     *string `json:"title"`
	DueOn     *string `json:"due_on"`
	ProjectID *string `json:"project_id"`
}

type ChangedFile struct {
	Path       string     `json:"path"`
	Status     string     `json:"status"` // modified | added | deleted | renamed | untracked | conflicted
	ModifiedAt *time.Time `json:"modified_at"`
}

type CommitInfo struct {
	Hash    string    `json:"hash"`
	Subject string    `json:"subject"`
	At      time.Time `json:"at"`
	Files   []string  `json:"files,omitempty"`
}

// Snapshot is the state of a repository the last time Orbit looked.
type Snapshot struct {
	Branch       string        `json:"branch"` // empty when detached
	Upstream     string        `json:"upstream"`
	Ahead        int           `json:"ahead"`
	Behind       int           `json:"behind"`
	ChangedCount int           `json:"changed_count"`
	Changed      []ChangedFile `json:"changed"` // most recently modified first, capped
	LastCommit   *CommitInfo   `json:"last_commit"`
	MyCommits    []CommitInfo  `json:"my_commits"` // newest first, capped
	Languages    []string      `json:"languages"`  // most files first
}

type Repository struct {
	ID              string     `json:"id"`
	Path            string     `json:"path"`
	Name            string     `json:"name"`
	RootCommit      string     `json:"-"`
	RemoteURL       string     `json:"remote_url"`
	ProjectID       *string    `json:"project_id"`
	Ignored         bool       `json:"ignored"`
	HasMyWork       bool       `json:"has_my_work"`
	Snapshot        Snapshot   `json:"snapshot"`
	RefsFingerprint string     `json:"-"`
	LastActivityAt  *time.Time `json:"last_activity_at"`
	ScannedAt       *time.Time `json:"scanned_at"`
	ScanError       string     `json:"scan_error"`
	MissingSince    *time.Time `json:"missing_since"`
	CreatedAt       time.Time  `json:"created_at"`
}

// Event is the normalized activity record every integration produces.
type Event struct {
	ID          string          `json:"id"`
	Source      string          `json:"source"`
	Kind        string          `json:"kind"`
	ExternalID  string          `json:"external_id"`
	OccurredAt  time.Time       `json:"occurred_at"`
	EndedAt     *time.Time      `json:"ended_at"`
	ProjectID   *string         `json:"project_id"`
	ProjectName string          `json:"project_name"`
	Title       string          `json:"title"`
	Payload     json.RawMessage `json:"payload"`
}

type Feedback struct {
	ActionKey string    `json:"action_key"`
	Response  string    `json:"response"`
	CreatedAt time.Time `json:"created_at"`
}

// Settings are the options a user can change while Orbit is running.
type Settings struct {
	ScanRoots       []string `json:"scan_roots"`
	GitTracking     bool     `json:"git_tracking"`
	GitEmails       []string `json:"git_emails"` // extra addresses that are also me
	ActiveLimit     int      `json:"active_limit"`
	QuietAfterDays  int      `json:"quiet_after_days"`
	RootsConfigured bool     `json:"roots_configured"` // false until roots were detected or set

	Practice         bool     `json:"practice"`          // suggest coding problems
	PracticePerWeek  int      `json:"practice_per_week"` // enough is enough after this many
	LeetCodeUsername string   `json:"leetcode_username"`
	Breaks           []string `json:"breaks"` // things that restore more than scrolling does

	AppTracking    bool     `json:"app_tracking"`  // read ActivityWatch when it is running
	ExcludedApps   []string `json:"excluded_apps"` // never recorded
	GitHubUsername string   `json:"github_username"`
	KeepDays       int      `json:"keep_days"` // raw activity older than this is deleted; 0 keeps everything
	Editor         string   `json:"editor"`    // what Resume opens; empty picks one

	AI         bool   `json:"ai"`          // off until the user turns it on
	AIProvider string `json:"ai_provider"` // nvidia | gemini
	AIModel    string `json:"ai_model"`
	AIPreview  bool   `json:"ai_preview"`   // show what will be sent before sending it
	AIAutoSort bool   `json:"ai_auto_sort"` // sort new thoughts without asking each time
	AIRequests int    `json:"ai_requests"`  // most requests in one day
	AITokens   int    `json:"ai_tokens"`    // most tokens in one day

	FocusBell     bool     `json:"focus_bell"`     // one notification when a session's time is up
	CopyURL       string   `json:"copy_url"`       // the user's own server, or empty
	PhoneSync     bool     `json:"phone_sync"`     // listen on the local network for a paired phone
	LearningSites []string `json:"learning_sites"` // pages here count as learning
	LearningWords []string `json:"learning_words"` // so do videos with one of these in the title

	PausedUntil *time.Time `json:"paused_until"` // tracking rests until then
}

func (s Settings) Paused(now time.Time) bool {
	return s.PausedUntil != nil && now.Before(*s.PausedUntil)
}

var (
	defaultSites = []string{"go.dev", "pkg.go.dev", "developer.mozilla.org", "docs.python.org", "doc.rust-lang.org", "docs.rs", "react.dev", "nextjs.org/docs", "typescriptlang.org",
		"kotlinlang.org/docs", "developer.android.com", "docs.ros.org", "en.cppreference.com", "sqlite.org", "postgresql.org/docs", "wiki.archlinux.org", "learn.microsoft.com",
		"stackoverflow.com/questions", "geeksforgeeks.org", "neetcode.io", "freecodecamp.org", "coursera.org/learn", "udemy.com/course", "edx.org/learn", "khanacademy.org",
		"nptel.ac.in", "ocw.mit.edu", "arxiv.org", "wikipedia.org/wiki", "cp-algorithms.com", "gobyexample.com"}
	defaultWords = []string{"tutorial", "course", "lecture", "explained", "algorithm", "leetcode", "programming", "coding", "how to build", "system design", "crash course", "data structure"}
)

func DefaultSettings() Settings {
	return Settings{FocusBell: true, LearningSites: defaultSites, LearningWords: defaultWords, ScanRoots: []string{}, GitTracking: true, GitEmails: []string{}, ActiveLimit: 3, QuietAfterDays: 14,
		Practice: true, PracticePerWeek: 3, AppTracking: true, ExcludedApps: []string{},
		AIProvider: "gemini", AIPreview: true, AIRequests: 40, AITokens: 100_000,
		Breaks: []string{"Walk around for five minutes", "Make tea", "Stretch your neck and shoulders", "Listen to one song, eyes closed",
			"Look out of a window", "Doodle something", "Drink a glass of water", "Look up one small science question"}}
}

type SettingsPatch struct {
	ScanRoots      *[]string `json:"scan_roots"`
	GitTracking    *bool     `json:"git_tracking"`
	GitEmails      *[]string `json:"git_emails"`
	ActiveLimit    *int      `json:"active_limit"`
	QuietAfterDays *int      `json:"quiet_after_days"`

	Practice         *bool     `json:"practice"`
	PracticePerWeek  *int      `json:"practice_per_week"`
	LeetCodeUsername *string   `json:"leetcode_username"`
	Breaks           *[]string `json:"breaks"`

	AppTracking    *bool     `json:"app_tracking"`
	ExcludedApps   *[]string `json:"excluded_apps"`
	GitHubUsername *string   `json:"github_username"`
	KeepDays       *int      `json:"keep_days"`
	Editor         *string   `json:"editor"`

	FocusBell     *bool     `json:"focus_bell"`
	CopyURL       *string   `json:"copy_url"`
	PhoneSync     *bool     `json:"phone_sync"`
	LearningSites *[]string `json:"learning_sites"`
	LearningWords *[]string `json:"learning_words"`

	AI         *bool   `json:"ai"`
	AIProvider *string `json:"ai_provider"`
	AIModel    *string `json:"ai_model"`
	AIPreview  *bool   `json:"ai_preview"`
	AIAutoSort *bool   `json:"ai_auto_sort"`
	AIRequests *int    `json:"ai_requests"`
	AITokens   *int    `json:"ai_tokens"`
}

// Query narrows a search. Zero values match everything.
type Query struct {
	Text      string
	Any       bool // match any word instead of all of them
	Kinds     []string
	ProjectID string
	From, To  time.Time
	Limit     int
}

// Hit is one record a search found.
type Hit struct {
	Kind        string    `json:"kind"`
	Ref         string    `json:"ref"`
	At          time.Time `json:"at"`
	ProjectID   *string   `json:"project_id"`
	ProjectName string    `json:"project_name"`
	Title       string    `json:"title"`
	Body        string    `json:"body"`
}

// Energy is how the user feels right now. It fades by itself.
type Energy struct {
	Level string    `json:"level"` // low | medium | high
	SetAt time.Time `json:"set_at"`
}

// EnergyLasts is how long a chosen level is believed.
const EnergyLasts = 4 * time.Hour

type FocusSession struct {
	ID             string     `json:"id"`
	ActionKey      string     `json:"action_key"`
	Title          string     `json:"title"`
	Goal           string     `json:"goal"` // the full task, when Title is only its first step
	ProjectID      *string    `json:"project_id"`
	ProjectName    string     `json:"project_name"`
	PlannedMinutes int        `json:"planned_minutes"`
	StartedAt      time.Time  `json:"started_at"`
	EndedAt        *time.Time `json:"ended_at"`
	Outcome        *string    `json:"outcome"`
	NextStep       string     `json:"next_step"`
}

type Problem struct {
	ID          string     `json:"id"`
	Slug        string     `json:"slug"`
	Title       string     `json:"title"`
	Difficulty  string     `json:"difficulty"`
	Topics      []string   `json:"topics"`
	Notes       string     `json:"notes"`
	ReviewStage int        `json:"review_stage"`
	ReviewOn    *string    `json:"review_on"`
	LastTriedAt *time.Time `json:"last_tried_at"`
	Attempts    int        `json:"attempts"`
}

type Attempt struct {
	ProblemID  string    `json:"problem_id"`
	At         time.Time `json:"at"`
	Result     string    `json:"result"` // solved | struggled | failed
	Source     string    `json:"source"`
	ExternalID string    `json:"-"`
}

// JournalEntry keeps three voices apart: what Orbit counted, what the user
// wrote, and what an AI service made of it.
type JournalEntry struct {
	Day          string          `json:"day"`
	Facts        json.RawMessage `json:"facts"`
	Note         string          `json:"note"`
	Reflection   string          `json:"reflection"`
	ReflectionBy string          `json:"reflection_by"`
}

type Decision struct {
	ID          string    `json:"id"`
	ProjectID   *string   `json:"project_id"`
	ProjectName string    `json:"project_name"`
	Title       string    `json:"title"`
	Why         string    `json:"why"`
	Options     string    `json:"options"`
	RevisitOn   *string   `json:"revisit_on"`
	Outcome     string    `json:"outcome"`
	CreatedAt   time.Time `json:"created_at"`
}

// AIRequest records one request to an AI service, including what was sent.
type AIRequest struct {
	ID       string    `json:"id"`
	At       time.Time `json:"at"`
	Provider string    `json:"provider"`
	Model    string    `json:"model"`
	Purpose  string    `json:"purpose"`
	Hash     string    `json:"-"`
	Sent     string    `json:"sent"`
	Answer   string    `json:"answer"`
	Error    string    `json:"error"`
	Tokens   int       `json:"tokens"`
}

// Device is a paired browser or phone.
type Device struct {
	ID         string     `json:"id"`
	Name       string     `json:"name"`
	Kind       string     `json:"kind"` // browser | phone
	CreatedAt  time.Time  `json:"created_at"`
	LastSeenAt *time.Time `json:"last_seen_at"`
}

// dayBegins is the hour a new day starts. Work at one in the morning belongs
// to the evening before, so it doesn't vanish from "today" at midnight.
const dayBegins = 4 * time.Hour

// StartOfDay is when the day that contains now began.
func StartOfDay(now time.Time, loc *time.Location) time.Time {
	d := now.In(loc).Add(-dayBegins)
	return time.Date(d.Year(), d.Month(), d.Day(), 4, 0, 0, 0, loc)
}

// ParseDay is when the day written as 2026-01-31 began.
func ParseDay(date string, loc *time.Location) (time.Time, error) {
	d, err := time.ParseInLocation(time.DateOnly, date, loc)
	if err != nil {
		return d, InvalidError("Write the date like 2026-01-31.")
	}
	return StartOfDay(d.Add(12*time.Hour), loc), nil
}
