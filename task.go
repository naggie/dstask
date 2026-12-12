package dstask

// main task data structures

import (
	"errors"
	"fmt"
	"os"
	"reflect"
	"slices"
	"sort"
	"strings"
	"time"

	yaml "gopkg.in/yaml.v2"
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
	WritePending bool `json:"-"      yaml:"-"`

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

	if !reflect.DeepEqual(t.Tags, t2.Tags) {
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

	if !reflect.DeepEqual(t.Subtasks, t2.Subtasks) {
		return false
	}

	if !reflect.DeepEqual(t.Dependencies, t2.Dependencies) {
		return false
	}

	if !t2.Created.Equal(t.Created) || !t2.Resolved.Equal(t.Resolved) || !t2.Due.Equal(t.Due) {
		return false
	}

	return true
}

// Unmarshal a Task from disk. We explicitly pass status, because the caller
// already knows the status, and can override the status declared in yaml.
func unmarshalTask(path string, finfo os.DirEntry, ids IdsMap, status string) (Task, error) {
	if len(finfo.Name()) != TASK_FILENAME_LEN {
		return Task{}, fmt.Errorf("filename does not encode UUID %s (wrong length)", finfo.Name())
	}

	uuid := finfo.Name()[0:36]
	if !IsValidUUID4String(uuid) {
		return Task{}, fmt.Errorf("filename does not encode UUID %s", finfo.Name())
	}

	t := Task{
		UUID:   uuid,
		Status: status,
		ID:     ids[uuid],
	}

	data, err := os.ReadFile(path)
	if err != nil {
		return Task{}, fmt.Errorf("failed to read %s", finfo.Name())
	}

	err = yaml.Unmarshal(data, &t)
	if err != nil {
		return Task{}, fmt.Errorf("failed to unmarshal %s", finfo.Name())
	}

	t.Status = status

	return t, nil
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

func (t *Task) SaveToDisk(repoPath string) error {
	// save should be idempotent
	t.WritePending = false

	filepath, err := GetRepoPath(repoPath, t.Status, t.UUID+".yml")
	if err != nil {
		return err
	}

	if t.Deleted {
		// Task is marked deleted. Delete from its current status directory.
		if err := os.Remove(filepath); err != nil {
			return fmt.Errorf("could not remove task %s: %w", filepath, err)
		}
	} else {
		// Task is not deleted, and will be written to disk to a directory
		// that indicates its current status. We make a shallow copy first,
		// and we set Status to empty string. This shallow copy is serialised
		// to disk, with the Status field omitted. This avoids redundant data.
		taskCp := *t
		taskCp.Status = ""

		d, err := yaml.Marshal(&taskCp)
		if err != nil {
			return fmt.Errorf("failed to marshal task %s: %w", t, err)
		}

		err = os.WriteFile(filepath, d, 0o600)
		if err != nil {
			return fmt.Errorf("failed to write task %s: %w", t, err)
		}
	}

	// Delete task from other status directories. Only one copy should exist, at most.
	for _, st := range ALL_STATUSES {
		if st == t.Status {
			continue
		}

		filepath, err := GetRepoPath(repoPath, st, t.UUID+".yml")
		if err != nil {
			return err
		}

		if _, err := os.Stat(filepath); !os.IsNotExist(err) {
			err := os.Remove(filepath)
			if err != nil {
				return fmt.Errorf("could not remove task %s: %w", filepath, err)
			}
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
	if due.YearDay() == now.AddDate(0, 0, 1).YearDay() && t.Due.Year() == now.AddDate(0, 0, 1).Year() {
		return "tomorrow"
	}
	if due.YearDay() == now.AddDate(0, 0, -1).YearDay() && t.Due.Year() == now.AddDate(0, 0, -1).Year() {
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
