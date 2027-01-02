package dstask

// main task data structures

import (
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

type TaskSet struct {
	tasks []*Task

	// indices
	tasksByID   map[int]*Task
	tasksByUUID map[string]*Task

	// IDs of tasks that are still to be loaded, so new tasks do not take them
	reservedIDs map[int]bool

	// program metadata
	idsFilePath string
	repoPath    string
}

type Project struct {
	Name          string `json:"name"`
	Tasks         int    `json:"taskCount"`
	TasksResolved int    `json:"resolvedCount"`
	// if any task is in the active state
	Active bool `json:"active"`
	// first task created
	Created time.Time `json:"created"`
	// last task resolved
	Resolved time.Time `json:"resolved"`

	// highest non-resolved priority within project
	Priority string `json:"priority"`
}

// LoadTaskSet reads both YAML and Markdown tasks without converting them.
func LoadTaskSet(repoPath, idsFilePath string, includeResolved bool) (*TaskSet, error) {
	format, err := repoFormat(repoPath)
	if err != nil {
		return nil, err
	}

	// Initialise an empty TaskSet
	var ts TaskSet
	ts.tasksByUUID = make(map[string]*Task)
	ts.tasksByID = make(map[int]*Task)

	ts.idsFilePath = idsFilePath
	ts.repoPath = repoPath

	// Construct our options struct by calling our passed-in TaskSetOpt functions.
	ids, err := LoadIds(idsFilePath)
	if err != nil {
		return nil, err
	}

	var statuses []string

	if includeResolved {
		// expensive to load -- resolved tasks are unbounded
		statuses = ALL_STATUSES
	} else {
		// non-resolved tasks are bounded, so it's OK to load them even if
		// some are redundant due to query. It's also important to load all
		// non-resolved tasks at once for consistent IDs in case
		// SavePendingChanges is not called...!
		statuses = NON_RESOLVED_STATUSES
	}

	// Choose the copy before assigning IDs: a YAML task may appear in an
	// earlier status directory than its Markdown counterpart.
	type source struct {
		taskFile
		mixed bool
	}
	var order []string
	sources := make(map[string]source)
	warnOnMarkdown := format == taskExtYAML
	for _, status := range statuses {
		dir := filepath.Join(repoPath, status)

		files, err := os.ReadDir(dir)
		if err != nil {
			if os.IsNotExist(err) {
				// Continuing here is necessary, because we do not guarantee
				// that all status directories exist on program startup.
				continue
			}

			return nil, err
		}

		for _, finfo := range files {
			// Discard hidden files like .gitkeep
			if strings.HasPrefix(finfo.Name(), ".") {
				continue
			}

			uuid, ext, ok := parseTaskFilename(finfo.Name())
			if !ok {
				log.Printf("invalid task filename: %s", finfo.Name())
				continue
			}
			if warnOnMarkdown && ext == taskExtMarkdown {
				warnMissingVersion()
				warnOnMarkdown = false
			}
			s, found := sources[uuid]
			switch {
			case !found:
				order = append(order, uuid)
				s.taskFile = taskFile{status, ext}
			case s.ext != ext:
				s.mixed = true
				if ext == taskExtMarkdown {
					s.taskFile = taskFile{status, ext}
				}
			case ext == taskExtMarkdown:
				return nil, fmt.Errorf("multiple Markdown files for task %s", uuid)
			}
			sources[uuid] = s
		}
	}

	tasks := make([]Task, 0, len(order))
	ts.reservedIDs = make(map[int]bool)
	for _, uuid := range order {
		s := sources[uuid]
		if !includeResolved && format == taskExtMarkdown && s.ext == taskExtYAML {
			// Don't resurrect a resolved task or scan the entire archive.
			_, err := os.Stat(filepath.Join(repoPath, STATUS_RESOLVED, uuid+taskExtMarkdown))
			if err == nil {
				log.Printf("task %s also has a resolved Markdown copy; run dstask sync", uuid)
				continue
			}
			if !os.IsNotExist(err) {
				return nil, err
			}
		}
		p := filepath.Join(repoPath, s.status, uuid+s.ext)
		t, err := loadTask(p, uuid, s.status, s.ext)
		if err != nil {
			log.Printf("error loading task: %v\n", err)
			continue
		}
		if s.mixed {
			t.writeErr = fmt.Errorf("task %s has YAML and Markdown copies; run dstask sync", uuid)
			log.Printf("showing Markdown: %v", t.writeErr)
		}
		t.ID = ids[uuid]
		tasks = append(tasks, t)
		ts.reservedIDs[t.ID] = true
	}

	for _, t := range tasks {
		if _, err := ts.LoadTask(t); err != nil {
			log.Printf("error loading task: %v\n", err)
		}
	}

	ts.reservedIDs = nil

	// hide some tasks by default. This is useful for things like templates and
	// recurring tasks which are shown either directly or with show- commands
	for _, task := range ts.tasks {
		if StrSliceContains(HIDDEN_STATUSES, task.Status) {
			task.filtered = true
		}
	}

	return &ts, nil
}

func (ts *TaskSet) UnHide() {
	for _, task := range ts.tasks {
		if StrSliceContains(HIDDEN_STATUSES, task.Status) {
			task.filtered = false
		}
	}
}

func (ts *TaskSet) SortByCreated(dir SortByDirection) {
	switch dir {
	case Ascending:
		// Oldest first
		sort.SliceStable(
			ts.tasks,
			func(i, j int) bool { return ts.tasks[i].Created.Before(ts.tasks[j].Created) },
		)
	case Descending:
		// Newest first
		sort.SliceStable(
			ts.tasks,
			func(i, j int) bool { return ts.tasks[i].Created.After(ts.tasks[j].Created) },
		)
	}
}

func (ts *TaskSet) SortByPriority(dir SortByDirection) {
	switch dir {
	case Ascending:
		// P1 first
		sort.SliceStable(
			ts.tasks,
			func(i, j int) bool { return ts.tasks[i].Priority < ts.tasks[j].Priority },
		)
	case Descending:
		// P1 last
		sort.SliceStable(
			ts.tasks,
			func(i, j int) bool { return ts.tasks[i].Priority > ts.tasks[j].Priority },
		)
	}
}

func (ts *TaskSet) SortByResolved(dir SortByDirection) {
	switch dir {
	case Ascending:
		// Oldest resolved first
		sort.SliceStable(
			ts.tasks,
			func(i, j int) bool { return ts.tasks[i].Resolved.Before(ts.tasks[j].Resolved) },
		)
	case Descending:
		// Newest resolved first
		sort.SliceStable(
			ts.tasks,
			func(i, j int) bool { return ts.tasks[i].Resolved.After(ts.tasks[j].Resolved) },
		)
	}
}

// LoadTask adds a task to the TaskSet, but only if it has a new uuid or no uuid.
// Return annotated task.
func (ts *TaskSet) LoadTask(task Task) (Task, error) {
	task.Normalise()

	if task.UUID == "" {
		uuid, err := GetUUID4String()
		if err != nil {
			return Task{}, err
		}
		task.UUID = uuid
	}

	if err := task.Validate(); err != nil {
		return Task{}, err
	}

	if ts.tasksByUUID[task.UUID] != nil {
		// load tasks, do not overwrite
		// TODO ??? (maybe return a nil pointer instead?)
		return Task{}, nil
	}

	// remove ID if already taken
	if task.ID > 0 && ts.tasksByID[task.ID] != nil {
		task.ID = 0
	}

	// pick one if task isn't resolved and ID isn't there
	if task.ID == 0 && task.Status != STATUS_RESOLVED {
		for id := 1; id <= MAX_TASKS_OPEN; id++ {
			if ts.tasksByID[id] == nil && !ts.reservedIDs[id] {
				task.ID = id

				break
			}
		}
	}

	if task.Created.IsZero() {
		task.Created = time.Now()
		task.WritePending = task.writeErr == nil
	}

	ts.tasks = append(ts.tasks, &task)
	ts.tasksByUUID[task.UUID] = &task
	ts.tasksByID[task.ID] = &task

	return task, nil
}

// TODO maybe this is the place to check for invalid state transitions instead
// of the main switch statement. Though, a future 3rdparty sync system could
// need this to work regardless.
func (ts *TaskSet) UpdateTask(task Task) error {
	task.Normalise()

	if err := task.Validate(); err != nil {
		return fmt.Errorf("%w, task %s", err, task.UUID)
	}

	if ts.tasksByUUID[task.UUID] == nil {
		return errors.New("could not find given task to update by UUID")
	}

	if !IsValidPriority(task.Priority) {
		return errors.New("invalid priority specified")
	}

	old := ts.tasksByUUID[task.UUID]

	if old.Status != task.Status && !IsValidStateTransition(old.Status, task.Status) {
		return fmt.Errorf("invalid state transition: %s -> %s", old.Status, task.Status)
	}

	if old.Status != task.Status && task.Status == STATUS_RESOLVED &&
		strings.Contains(task.Notes, "- [ ] ") {
		return errors.New("refusing to resolve task with incomplete tasklist")
	}

	if task.Status == STATUS_RESOLVED {
		task.ID = 0
	}

	if task.Status == STATUS_RESOLVED && task.Resolved.IsZero() {
		task.Resolved = time.Now()
	}

	task.WritePending = true
	// existing pointer must point to address of new task copied
	*ts.tasksByUUID[task.UUID] = task

	return nil
}

func (ts *TaskSet) Filter(query Query) {
	for _, task := range ts.tasks {
		if !task.MatchesFilter(query) {
			task.filtered = true
		}
	}
}

func (ts *TaskSet) FilterByStatus(status string) {
	for _, task := range ts.tasks {
		if task.Status != status {
			task.filtered = true
		}
	}
}

func (ts *TaskSet) FilterOrganised() {
	for _, task := range ts.tasks {
		if len(task.Tags) > 0 || task.Project != "" {
			task.filtered = true
		}
	}
}

func (ts *TaskSet) GetByID(id int) (Task, error) {
	if ts.tasksByID[id] == nil {
		return Task{}, fmt.Errorf("no open task with ID %v exists", id)
	}

	return *ts.tasksByID[id], nil
}

func (ts *TaskSet) getTemplate(query Query) (Task, error) {
	if query.TemplateUUID == "" {
		return ts.GetByID(query.Template)
	}

	// Use the spelling from the filename first. Generated UUIDs are lowercase.
	task := ts.tasksByUUID[query.TemplateUUID]
	if task == nil {
		task = ts.tasksByUUID[strings.ToLower(query.TemplateUUID)]
	}
	if task == nil {
		return Task{}, fmt.Errorf("no open task with UUID %s exists", query.TemplateUUID)
	}
	return *task, nil
}

func (ts *TaskSet) Tasks() []Task {
	tasks := make([]Task, 0, len(ts.tasks))
	for _, task := range ts.tasks {
		if !task.filtered {
			tasks = append(tasks, *task)
		}
	}

	return tasks
}

func (ts *TaskSet) AllTasks() []Task {
	tasks := make([]Task, 0, len(ts.tasks))
	for _, task := range ts.tasks {
		tasks = append(tasks, *task)
	}

	return tasks
}

func (ts *TaskSet) GetTags() map[string]bool {
	tagset := make(map[string]bool)

	for _, task := range ts.Tasks() {
		for _, tag := range task.Tags {
			tagset[tag] = true
		}
	}

	return tagset
}

func (ts *TaskSet) GetProjects() []*Project {
	projectsMap := make(map[string]*Project)

	for _, task := range ts.AllTasks() {
		name := task.Project

		if name == "" {
			continue
		}

		if projectsMap[name] == nil {
			projectsMap[name] = &Project{
				Name:     name,
				Priority: PRIORITY_LOW,
			}
		}

		project := projectsMap[name]

		project.Tasks++

		if project.Created.IsZero() || task.Created.Before(project.Created) {
			project.Created = task.Created
		}

		if task.Resolved.After(project.Resolved) {
			project.Resolved = task.Resolved
		}

		if task.Status == STATUS_RESOLVED {
			project.TasksResolved++
		}

		if task.Status == STATUS_ACTIVE {
			project.Active = true
		}

		if task.Status != STATUS_RESOLVED && task.Priority < project.Priority {
			project.Priority = task.Priority
		}
	}

	// collect keys to produce ordered output (rather than randomised)
	names := make([]string, 0, len(projectsMap))
	projects := make([]*Project, 0, len(projectsMap))

	for name := range projectsMap {
		names = append(names, name)
	}

	sort.Strings(names)

	for _, name := range names {
		projects = append(projects, projectsMap[name])
	}

	return projects
}

func (ts *TaskSet) NumTotal() int {
	return len(ts.tasks)
}

// save pending changes to disk
// TODO return files that have been added/deleted/modified/renamed so they can
// be passed to git add for performance, instead of doing git add .
func (ts *TaskSet) SavePendingChanges() error {
	ids := make(IdsMap, len(ts.Tasks()))

	for _, task := range ts.tasks {
		if task.WritePending {
			if err := task.SaveToDisk(ts.repoPath); err != nil {
				return err
			}
		}

		if task.ID > 0 {
			ids[task.UUID] = task.ID
		}
	}

	// saving generally only happens when tasks are mutated. This is OK, and
	// important. Generally the ID assignment process is deterministic such
	// that a DB is not required. However, if tasks are listed and then tasks
	// are closed or created, it can have a ripple effect such that it is
	// possible for every ID to change. Therefore, tasks must retain their IDs
	// locally. This replaced a system where tasks recorded their IDs, which
	// can create merge conflicts in some (uncommon) cases.
	return ids.Save(ts.idsFilePath)
}

type SortByDirection string

const (
	Ascending  SortByDirection = "ascending"
	Descending SortByDirection = "descending"
)
