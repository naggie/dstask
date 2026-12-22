package dstask

// main task data structures

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"time"
)

type SubTask struct {
	Summary  string
	Resolved bool
}

// Task is our representation of tasks added at the command line and serialized
// to the task database on disk. It is rendered in multiple ways by the TaskSet
// to which it belongs.
type Task struct {
	// not stored in file -- rather filename and directory
	UUID   string `json:"uuid"   yaml:"-"` // TODO: use actual uuid.UUID type here
	Status string `json:"status" yaml:",omitempty"`
	// is new or has changed. Need to write to disk.
	WritePending bool `json:"-" yaml:"-"`

	// ephemeral, used to address tasks quickly. Non-resolved only. Populated
	// from IDCache or on-the-fly.
	ID int `json:"id" yaml:"-"`

	// Deleted, if true, marks this task for deletion
	Deleted bool `json:"-" yaml:"-"`

	// concise representation of task
	Summary string `json:"summary"`
	// more detail, or information to remember to complete the task
	Notes   string   `json:"notes"`
	Tags    []string `json:"tags"`
	Project string   `json:"project"`
	// see const.go for PRIORITY_ strings
	Priority    string    `json:"priority"`
	DelegatedTo string    `json:"-"`
	Subtasks    []SubTask `json:"-"`
	// uuids of tasks that this task depends on
	// blocked status can be derived.
	// TODO possible filter: :blocked. Also, :overdue
	Dependencies []string `json:"-"`

	Created  time.Time `json:"created"`
	Resolved time.Time `json:"resolved"`
	Due      time.Time `json:"due"`

	// TaskSet uses this to indicate if a given task is excluded by a filter
	// (context etc)
	filtered bool `json:"-"`

	// set if rewriting the file would discard unknown front matter keys
	writeErr error
}

// Equals returns whether t2 equals task.
// for equality, we only consider "core properties", we ignore WritePending, ID, Deleted and filtered.
func (t Task) Equals(t2 Task) bool {
	if t2.UUID != t.UUID {
		return false
	}

	if t2.Status != t.Status {
		return false
	}

	if t2.Summary != t.Summary {
		return false
	}

	if t2.Notes != t.Notes {
		return false
	}

	if !slices.Equal(t.Tags, t2.Tags) {
		return false
	}

	if t2.Project != t.Project {
		return false
	}

	if t2.Priority != t.Priority {
		return false
	}

	if t2.DelegatedTo != t.DelegatedTo {
		return false
	}

	if !slices.Equal(t.Subtasks, t2.Subtasks) {
		return false
	}

	if !slices.Equal(t.Dependencies, t2.Dependencies) {
		return false
	}

	if !t2.Created.Equal(t.Created) || !t2.Resolved.Equal(t.Resolved) || !t2.Due.Equal(t.Due) {
		return false
	}

	return true
}

func (t Task) String() string {
	if t.ID > 0 {
		return fmt.Sprintf("%v: %s", t.ID, t.Summary)
	}

	return t.Summary
}

func (t *Task) MatchesFilter(query Query) bool {
	// IDs were specified but none match (OR logic)
	if len(query.IDs) > 0 && !IntSliceContains(query.IDs, t.ID) {
		return false
	}

	for _, tag := range query.Tags {
		if !matchesTag(t.Tags, tag) {
			return false
		}
	}

	for _, tag := range query.AntiTags {
		if matchesTag(t.Tags, tag) {
			return false
		}
	}

	if StrSliceContains(query.AntiProjects, t.Project) {
		return false
	}

	if query.Project != "" && t.Project != query.Project {
		return false
	}

	if query.DateFilter == "none" && !t.Due.IsZero() {
		return false
	}

	if query.DateFilter == "any" && t.Due.IsZero() {
		return false
	}

	if !query.Due.IsZero() {
		if t.Due.IsZero() {
			return false
		}
		// before and the end of a range are inclusive for the whole day
		if !query.DueEnd.IsZero() && !t.Due.Before(query.DueEnd.AddDate(0, 0, 1)) {
			return false
		}
		if query.DateFilter == "after" && t.Due.Before(query.Due) {
			return false
		}
		if query.DateFilter == "before" && !t.Due.Before(query.Due.AddDate(0, 0, 1)) {
			return false
		}
		if (query.DateFilter == "on" || query.DateFilter == "in") && !t.Due.Equal(query.Due) {
			return false
		}
		if query.DateFilter == "" && !t.Due.Equal(query.Due) {
			return false
		}
	}

	if priorities := query.priorities(); len(priorities) > 0 &&
		!StrSliceContains(priorities, t.Priority) {
		return false
	}

	if query.Text != "" &&
		!strings.Contains(strings.ToLower(t.Summary+t.Notes), strings.ToLower(query.Text)) {
		return false
	}

	return true
}

// matchesTag reports whether tags contain tag. A tag ending in * matches
// every tag with that prefix, e.g. team:* matches team:a and team:b.
func matchesTag(tags []string, tag string) bool {
	if isWildcardTag(tag) {
		prefix := strings.TrimSuffix(tag, "*")
		for _, t := range tags {
			if strings.HasPrefix(t, prefix) {
				return true
			}
		}

		return false
	}

	return StrSliceContains(tags, tag)
}

// Normalise mutates and sorts some of a task object's fields into a consistent
// format. This should make git diffs more useful.
func (t *Task) Normalise() {
	t.Project = strings.ToLower(t.Project)

	// tags must be lowercase
	for i, tag := range t.Tags {
		t.Tags[i] = strings.ToLower(tag)
	}

	// tags must be sorted
	sort.Strings(t.Tags)

	// tags must be unique
	t.Tags = DeduplicateStrings(t.Tags)

	if t.Status == STATUS_RESOLVED {
		// resolved task should not have ID as it's meaningless
		t.ID = 0
	}

	if t.Priority == "" {
		t.Priority = PRIORITY_NORMAL
	}
}

// normalise the task before validating!
func (t *Task) Validate() error {
	if !IsValidUUID4String(t.UUID) {
		return errors.New("invalid task UUID4")
	}

	if !IsValidStatus(t.Status) {
		return errors.New("invalid status specified on task")
	}

	if !IsValidPriority(t.Priority) {
		return errors.New("invalid priority specified")
	}

	for _, uuid := range t.Dependencies {
		if !IsValidUUID4String(uuid) {
			return errors.New("invalid dependency UUID4")
		}
	}

	return nil
}

// provides Summary + Last note if available.
func (t *Task) LongSummary() string {
	notes := strings.TrimSpace(t.Notes)
	noteLines := strings.Split(notes, "\n")
	lastNote := noteLines[len(noteLines)-1]

	if len(lastNote) > 0 {
		return t.Summary + " " + NOTE_MODE_KEYWORD + " " + lastNote
	}

	return t.Summary
}

func (t *Task) Modify(query Query) {
	for _, tag := range query.Tags {
		// wildcard tags (e.g. from the context) are filters, not tags
		if !isWildcardTag(tag) && !StrSliceContains(t.Tags, tag) {
			t.Tags = append(t.Tags, tag)
		}
	}

	t.Tags = slices.DeleteFunc(t.Tags, func(tag string) bool {
		return StrSliceContains(query.AntiTags, tag)
	})

	if query.Project != "" {
		t.Project = query.Project
	}

	if StrSliceContains(query.AntiProjects, t.Project) {
		t.Project = ""
	}

	if query.Priority != "" {
		t.Priority = query.Priority
	}

	if !query.Due.IsZero() {
		t.Due = query.Due
	}

	if query.DateFilter == "none" {
		t.Due = time.Time{}
	}

	if query.Note == "" {
		return
	}

	if t.Notes != "" {
		t.Notes += "\n"
	}

	t.Notes += query.Note
}

// SaveToDisk writes the task to the directory of its status, or removes it
// if deleted, and removes any other YAML copies. Several copies including a
// Markdown one are refused: they may hold diverging edits.
func (t *Task) SaveToDisk(repoPath string) error {
	return t.save(repoPath, false)
}

// saveReplacingCopies is SaveToDisk for a task reconciled from all of its
// stored copies during merge resolution: every other copy, in any
// status and format, is removed after the write.
func (t *Task) saveReplacingCopies(repoPath string) error {
	return t.save(repoPath, true)
}

func (t *Task) save(repoPath string, replaceCopies bool) error {
	if t.writeErr != nil {
		return t.writeErr
	}

	// save should be idempotent
	t.WritePending = false

	files, err := taskFiles(repoPath, t.UUID)
	if err != nil {
		return fmt.Errorf("failed to locate task %s: %w", t, err)
	}

	if len(files) > 1 && hasMarkdown(files) && !replaceCopies {
		paths := make([]string, len(files))
		for i, f := range files {
			paths[i] = filepath.Join(f.status, t.UUID+f.ext)
		}

		return fmt.Errorf(
			"task %s is stored in multiple files (%s); resolve before continuing",
			t, strings.Join(paths, ", "),
		)
	}

	keep := taskFile{}

	if t.Deleted {
		if len(files) == 0 {
			return fmt.Errorf("could not remove task %s: not found", t)
		}
	} else {
		ext, err := writeFormat(repoPath, files)
		if err != nil {
			return err
		}

		p, err := GetRepoPath(repoPath, t.Status, t.UUID+ext)
		if err != nil {
			return err
		}

		// Status is omitted from the file: the directory records it.
		taskCp := *t
		taskCp.Status = ""

		d, err := encodeTask(taskCp, ext)
		if err != nil {
			return fmt.Errorf("failed to encode task %s: %w", t, err)
		}

		if err := os.WriteFile(p, d, 0o600); err != nil {
			return fmt.Errorf("failed to write task %s: %w", t, err)
		}

		keep = taskFile{t.Status, ext}
	}

	// only one copy should exist, at most
	for _, f := range files {
		if f == keep {
			continue
		}

		p := filepath.Join(repoPath, f.status, t.UUID+f.ext)
		if err := os.Remove(p); err != nil && !os.IsNotExist(err) {
			return fmt.Errorf("could not remove task %s: %w", p, err)
		}
	}

	return nil
}

func (t *Task) ParseDueDateToStr() string {
	due := t.Due
	now := time.Now()
	if due.IsZero() {
		return ""
	}
	if due.YearDay() == now.YearDay() && t.Due.Year() == now.Year() {
		return "today"
	}
	if due.YearDay() == now.AddDate(0, 0, 1).YearDay() &&
		t.Due.Year() == now.AddDate(0, 0, 1).Year() {
		return "tomorrow"
	}
	if due.YearDay() == now.AddDate(0, 0, -1).YearDay() &&
		t.Due.Year() == now.AddDate(0, 0, -1).Year() {
		return "yesterday"
	}
	return formatDueDate(due)
}

func formatDueDate(due time.Time) string {
	now := time.Now()
	year, _, _ := now.Date()
	dueYear, _, _ := due.Date()

	switch {
	case due.After(now) && due.Sub(startOfDay(now)) < 7*24*time.Hour:
		return due.Format("Mon _2")
	case dueYear == year:
		return due.Format("_2 Jan")
	default:
		return due.Format("_2 Jan 2006")
	}
}
