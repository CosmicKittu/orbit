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
}

func DefaultSettings() Settings {
	return Settings{ScanRoots: []string{}, GitTracking: true, GitEmails: []string{}, ActiveLimit: 3, QuietAfterDays: 14}
}

type SettingsPatch struct {
	ScanRoots      *[]string `json:"scan_roots"`
	GitTracking    *bool     `json:"git_tracking"`
	GitEmails      *[]string `json:"git_emails"`
	ActiveLimit    *int      `json:"active_limit"`
	QuietAfterDays *int      `json:"quiet_after_days"`
}
