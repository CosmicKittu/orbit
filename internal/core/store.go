package core

import (
	"context"
	"encoding/json"
	"time"
)

// Store is everything Orbit needs from a database. The SQLite implementation
// lives in internal/store/sqlite.
type Store interface {
	ProjectStore
	TaskStore
	IdeaStore
	CaptureStore
	ActivityStore
	RepositoryStore
	SettingsStore
	FocusStore
	PracticeStore
	SearchStore
	StateStore
	JournalStore
	AIStore
	DeviceStore
	Backup(ctx context.Context, path string) error
	// Wipe deletes everything.
	Wipe(ctx context.Context) error
	Size(ctx context.Context) (int64, error)
	Close() error
}

type ProjectStore interface {
	Projects(ctx context.Context) ([]Project, error)
	Project(ctx context.Context, id string) (Project, error)
	CreateProject(ctx context.Context, p Project) (Project, error)
	// UpdateProject applies an edit made by the user, after which the project
	// is theirs and AutoManage leaves its state alone.
	UpdateProject(ctx context.Context, id string, patch ProjectPatch) (Project, error)
	// DeleteProject also marks its repositories ignored, so the next scan does
	// not bring the project back.
	DeleteProject(ctx context.Context, id string) error
	// AutoManage fills free active slots with the automatically managed
	// projects touched since the given time, and releases the others.
	AutoManage(ctx context.Context, since time.Time) error

	Milestones(ctx context.Context, projectID string) ([]Milestone, error)
	AllMilestones(ctx context.Context) ([]Milestone, error)
	AddMilestone(ctx context.Context, projectID, title string) (Milestone, error)
	UpdateMilestone(ctx context.Context, id string, patch MilestonePatch) (Milestone, error)
	DeleteMilestone(ctx context.Context, id string) error
}

type TaskStore interface {
	// Tasks filters by status and project; empty strings match everything.
	Tasks(ctx context.Context, status, projectID string) ([]Task, error)
	Task(ctx context.Context, id string) (Task, error)
	CreateTask(ctx context.Context, t Task) (Task, error)
	UpdateTask(ctx context.Context, id string, patch TaskPatch) (Task, error)
	DeleteTask(ctx context.Context, id string) error
}

type IdeaStore interface {
	Ideas(ctx context.Context) ([]Idea, error)
	CreateIdea(ctx context.Context, i Idea) (Idea, error)
	UpdateIdea(ctx context.Context, id string, patch IdeaPatch) (Idea, error)
	DeleteIdea(ctx context.Context, id string) error
}

type CaptureStore interface {
	// AddCapture stores the words and the suggestions together. Adding an id
	// that already exists returns the stored capture unchanged.
	AddCapture(ctx context.Context, c Capture) (Capture, error)
	Captures(ctx context.Context, pendingOnly bool, limit int) ([]Capture, error)
	Capture(ctx context.Context, id string) (Capture, error)
	ReplaceSuggestions(ctx context.Context, captureID string, list []Suggestion) error
	PendingSuggestions(ctx context.Context) (int, error)
	DeleteCapture(ctx context.Context, id string) error
	AcceptSuggestion(ctx context.Context, id string, o AcceptOverrides) (Suggestion, error)
	DismissSuggestion(ctx context.Context, id string) (Suggestion, error)
}

type ActivityStore interface {
	// PutEvents inserts events, updating any with a known (source, external id).
	PutEvents(ctx context.Context, events []Event) error
	// Events returns newest first. A nil projectID matches every project.
	Events(ctx context.Context, from, to time.Time, projectID *string, limit int) ([]Event, error)
	// DeleteEventsFrom forgets a source's events from a moment on.
	DeleteEventsFrom(ctx context.Context, source string, from time.Time) error
	AddFeedback(ctx context.Context, f Feedback) error
	FeedbackSince(ctx context.Context, since time.Time) ([]Feedback, error)
}

type RepositoryStore interface {
	Repositories(ctx context.Context) ([]Repository, error)
	Repository(ctx context.Context, id string) (Repository, error)
	SaveRepository(ctx context.Context, r Repository) error
	// SetRepositoryIgnored stops or resumes scanning one repository.
	SetRepositoryIgnored(ctx context.Context, id string, ignored bool) error
}

type SettingsStore interface {
	Settings(ctx context.Context) (Settings, error)
	SaveSettings(ctx context.Context, s Settings) error
	// Energy returns nil when nothing was chosen recently.
	Energy(ctx context.Context) (*Energy, error)
	SetEnergy(ctx context.Context, level string) error
}

type SearchStore interface {
	Search(ctx context.Context, q Query) ([]Hit, error)
	// Prune deletes raw activity older than the given time.
	Prune(ctx context.Context, before time.Time) (int64, error)
	DeleteActivity(ctx context.Context, source string) (int64, error)
}

type JournalStore interface {
	Journal(ctx context.Context, limit int) ([]JournalEntry, error)
	JournalDay(ctx context.Context, day string) (JournalEntry, error)
	SaveJournal(ctx context.Context, day string, facts json.RawMessage) error
	SetJournalNote(ctx context.Context, day, note string) error
	SetReflection(ctx context.Context, day, text, by string) error
	Decisions(ctx context.Context) ([]Decision, error)
	SaveDecision(ctx context.Context, d Decision) (Decision, error)
	DeleteDecision(ctx context.Context, id string) error
}

type DeviceStore interface {
	Devices(ctx context.Context) ([]Device, error)
	AddDevice(ctx context.Context, name, kind, tokenHash string) (Device, error)
	DeviceByToken(ctx context.Context, tokenHash string) (Device, error)
	DeleteDevice(ctx context.Context, id string) error
}

type AIStore interface {
	AIRequests(ctx context.Context, since time.Time, limit int) ([]AIRequest, error)
	AddAIRequest(ctx context.Context, a AIRequest) error
	CachedAI(ctx context.Context, hash string, since time.Time) (*AIRequest, error)
}

// StateStore keeps small values for collectors, such as how far they got.
type StateStore interface {
	State(ctx context.Context, key string) (string, error)
	SetState(ctx context.Context, key, value string) error
}

type FocusStore interface {
	// CurrentFocus returns nil when no session is running. It closes a session
	// that was forgotten long ago.
	CurrentFocus(ctx context.Context) (*FocusSession, error)
	// StartFocus ends a running session first; there is only ever one.
	StartFocus(ctx context.Context, f FocusSession) (FocusSession, error)
	ExtendFocus(ctx context.Context, minutes int) (*FocusSession, error)
	EndFocus(ctx context.Context, outcome, nextStep string) (*FocusSession, error)
	FocusSince(ctx context.Context, since time.Time) ([]FocusSession, error)
}

type PracticeStore interface {
	Problems(ctx context.Context) ([]Problem, error)
	Problem(ctx context.Context, slug string) (Problem, error)
	// SaveProblem inserts or updates by slug and returns the stored row.
	SaveProblem(ctx context.Context, p Problem) (Problem, error)
	DeleteProblem(ctx context.Context, slug string) error
	// AddAttempt reports false when this attempt was already known.
	AddAttempt(ctx context.Context, a Attempt) (bool, error)
	AttemptsSince(ctx context.Context, since time.Time) ([]Attempt, error)
}
