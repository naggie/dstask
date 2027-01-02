package dstask

import (
	"errors"
	"fmt"
	"os"
	"path"
	"strconv"
	"strings"
	"time"

	yaml "gopkg.in/yaml.v2"
	"mvdan.cc/xurls/v2"
)

// CommandAdd adds a new task to the task database.
func CommandAdd(conf Config, ctx, query Query) error {
	if query.Text == "" && !query.HasTemplate() {
		return errors.New("task description or template required")
	}
	if query.Template < 0 {
		return errors.New("invalid template id, expected template:<id> or template:<uuid>")
	}
	if query.DateFilter != "" && query.DateFilter != "in" && query.DateFilter != "on" {
		return errors.New("cannot use date filter with add command")
	}
	if query.HasWildcardTags() {
		return errors.New("cannot use wildcard tags with add command")
	}
	if len(query.Priorities) > 1 {
		return errMultiplePriorities("add")
	}

	ts, err := LoadTaskSet(conf.Repo, conf.IDsFile, false)
	if err != nil {
		return err
	}

	if query.HasTemplate() {
		var taskSummary string

		tt, err := ts.getTemplate(query)
		if err != nil {
			return err
		}
		query, err = query.Merge(withoutDueFilter(ctx))
		if err != nil {
			return err
		}
		query = withoutPriorityFilter(query)

		if query.Text != "" {
			taskSummary = query.Text
		} else {
			taskSummary = tt.Summary
		}

		// create task from template task tt
		task := Task{
			WritePending: true,
			Status:       STATUS_PENDING,
			Summary:      taskSummary,
			Tags:         tt.Tags,
			Project:      tt.Project,
			Priority:     tt.Priority,
			Due:          tt.Due,
			Notes:        tt.Notes,
		}

		// Modify the task with any tags/projects/antiProjects/priorities/dueDates in query
		task.Modify(query)

		task, err = ts.LoadTask(task)
		if err != nil {
			return err
		}
		if err := ts.SavePendingChanges(); err != nil {
			return err
		}
		if err := GitCommit(conf.Repo, "Added %s", task); err != nil {
			return err
		}

		if tt.Status != STATUS_TEMPLATE {
			// Insert Text Statement to inform user of real Templates
			fmt.Print(
				"\nYou've copied an open task!\nTo learn more about creating templates enter 'dstask help template'\n\n",
			)
		}
	} else if query.Text != "" {
		ctx.PrintContextDescription()
		query, err = query.Merge(withoutDueFilter(ctx))
		if err != nil {
			return err
		}
		query = withoutPriorityFilter(query)
		task := Task{
			WritePending: true,
			Status:       STATUS_PENDING,
			Summary:      query.Text,
			Tags:         withoutWildcardTags(query.Tags),
			Project:      query.Project,
			Priority:     query.Priority,
			Due:          query.Due,
			Notes:        query.Note,
		}
		task, err = ts.LoadTask(task)
		if err != nil {
			return err
		}
		if err := ts.SavePendingChanges(); err != nil {
			return err
		}
		if err := GitCommit(conf.Repo, "Added %s", task); err != nil {
			return err
		}
	}

	return nil
}

// CommandContext sets a global context for dstask.
func CommandContext(conf Config, state State, ctx, query Query) error {
	if len(os.Args) < 3 {
		fmt.Println(ctx)
	} else if os.Args[2] == "none" {
		if err := state.SetContext(Query{}); err != nil {
			return err
		}
	} else {
		if err := state.SetContext(query); err != nil {
			return err
		}
	}

	if err := state.Save(conf.StateFile); err != nil {
		return err
	}

	return nil
}

// saveTaskBatch keeps a command affecting several tasks in one Git commit,
// so a single undo can reverse the command without guessing a commit count.
func saveTaskBatch(ts *TaskSet, repo, action, details string, tasks []Task) error {
	if len(tasks) == 0 {
		return nil
	}

	if err := ts.SavePendingChanges(); err != nil {
		return err
	}

	if len(tasks) == 1 {
		return GitCommit(repo, "%s %s%s", action, tasks[0], details)
	}

	return gitCommit(repo, "", func(paths []string) string {
		changedFiles := make(map[string]bool, len(paths))
		for _, name := range paths {
			if StrSliceContains(ALL_STATUSES, path.Dir(name)) {
				changedFiles[path.Base(name)] = true
			}
		}

		// Each UUID is one task independent of how many IDs referred to it
		// or whether it moved between status directories.
		changed := make([]Task, 0, len(tasks))
		for _, task := range tasks {
			name := task.UUID + ".yml"
			if changedFiles[name] {
				final := *ts.tasksByUUID[task.UUID]
				final.ID = task.ID // retain the ID used before a status change
				changed = append(changed, final)
				delete(changedFiles, name)
			}
		}

		if len(changed) == 1 {
			return fmt.Sprintf("%s %s%s", action, changed[0], details)
		}

		var message strings.Builder
		verb := strings.TrimSuffix(action, ":")
		fmt.Fprintf(&message, "%s %d tasks%s\n\n", verb, len(changed), details)
		for _, task := range changed {
			fmt.Fprintf(&message, "* %s\n", task)
		}

		return strings.TrimSpace(message.String())
	})
}

// CommandDone marks a task as done.
func CommandDone(conf Config, ctx, query Query) error {
	if query.HasOperators() {
		return errors.New("operators not valid in this context")
	}

	if len(query.IDs) == 0 {
		return errors.New("no ID(s) specified")
	}

	ts, err := LoadTaskSet(conf.Repo, conf.IDsFile, false)
	if err != nil {
		return err
	}

	// iterate over IDs instead of filtering; it's clearer and enables us to
	// test each ID exists, and ignore context/operators
	var changed []Task
	for _, id := range query.IDs {
		task, err := ts.GetByID(id)
		if err != nil {
			return err
		}
		task.Status = STATUS_RESOLVED
		task.Resolved = time.Now()

		if query.Text != "" {
			task.Notes += "\n" + query.Text
		}

		if err := ts.UpdateTask(task); err != nil {
			return err
		}
		changed = append(changed, task)
	}

	return saveTaskBatch(ts, conf.Repo, "Resolved", "", changed)
}

// CommandEdit edits a task's metadata, such as status, projects, tags, etc.
func CommandEdit(conf Config, ctx, query Query) error {
	if query.HasOperators() {
		return errors.New("operators not valid in this context")
	}

	if len(query.IDs) == 0 {
		return errors.New("no ID(s) specified")
	}

	ts, err := LoadTaskSet(conf.Repo, conf.IDsFile, false)
	if err != nil {
		return err
	}

	var changed []Task
	for _, id := range query.IDs {
		task, err := ts.GetByID(id)
		if err != nil {
			return err
		}
		data, err := yaml.Marshal(&task)
		if err != nil {
			// TODO present error to user, specific error message is important
			return fmt.Errorf("failed to marshal task %s", task)
		}

		for {
			edited, err := EditBytes(data, MakeTempFilename(task.ID, task.Summary, "yml"))
			if err != nil {
				return err
			}

			err = yaml.Unmarshal(edited, &task)
			if err == nil {
				break
			} else {
				// edit is a special case that won't be used as part of an API;
				// declining to retry aborts the command with ErrAborted.
				if confirmErr := Confirm("Failed to unmarshal %s\nTry again?", err); confirmErr != nil {
					return confirmErr
				}
			}
		}

		if err := ts.UpdateTask(task); err != nil {
			return err
		}
		changed = append(changed, task)
	}

	return saveTaskBatch(ts, conf.Repo, "Edited", "", changed)
}

// CommandHelp prints for a specific command or all commands.
func CommandHelp(args []string) {
	if len(args) > 2 {
		Help(args[2])
	} else {
		Help("")
	}
}

// CommandLog logs a completed task immediately. Useful for tracking tasks after
// they're already completed.
func CommandLog(conf Config, ctx, query Query) error {
	if query.Text == "" {
		return errors.New("task description required")
	}

	if query.HasWildcardTags() {
		return errors.New("cannot use wildcard tags with log command")
	}
	if len(query.Priorities) > 1 {
		return errMultiplePriorities("log")
	}
	if !query.DueEnd.IsZero() {
		return errors.New("cannot use due date range with log command")
	}

	ts, err := LoadTaskSet(conf.Repo, conf.IDsFile, false)
	if err != nil {
		return err
	}

	ctx.PrintContextDescription()
	query, err = query.Merge(withoutDueFilter(ctx))
	if err != nil {
		return err
	}
	query = withoutPriorityFilter(query)
	task := Task{
		WritePending: true,
		Status:       STATUS_RESOLVED,
		Summary:      query.Text,
		Tags:         withoutWildcardTags(query.Tags),
		Project:      query.Project,
		Priority:     query.Priority,
		Due:          query.Due,
		Notes:        query.Note,
		Resolved:     time.Now(),
	}
	task, err = ts.LoadTask(task)
	if err != nil {
		return err
	}
	if err := ts.SavePendingChanges(); err != nil {
		return err
	}
	if err := GitCommit(conf.Repo, "Logged %s", task); err != nil {
		return err
	}

	return nil
}

// CommandModify applies a change to tasks specified by ID, or all tasks in
// current context.
func CommandModify(conf Config, ctx, query Query) error {
	if !query.HasOperators() {
		return errors.New("no operations specified")
	}

	if query.HasWildcardTags() {
		return errors.New("cannot use wildcard tags with modify command")
	}
	if len(query.Priorities) > 1 {
		return errMultiplePriorities("modify")
	}

	if query.DateFilter != "none" && !sameDateFilter(query.DateFilter, "") {
		return errors.New("modify needs a single due date (or due:none to remove it)")
	}

	ts, err := LoadTaskSet(conf.Repo, conf.IDsFile, false)
	if err != nil {
		return err
	}

	var changed []Task

	if len(query.IDs) == 0 {
		ts.Filter(ctx)

		if StdoutIsTTY() {
			if err := Confirm(
				"no IDs specified. Apply to all %d tasks in current ctx?",
				len(ts.Tasks()),
			); err != nil {
				return err
			}
		}

		for _, task := range ts.Tasks() {
			task.Modify(query)
			if err := ts.UpdateTask(task); err != nil {
				return err
			}
			changed = append(changed, task)
		}
	} else {
		for _, id := range query.IDs {
			task, err := ts.GetByID(id)
			if err != nil {
				return err
			}
			task.Modify(query)
			if err := ts.UpdateTask(task); err != nil {
				return err
			}
			changed = append(changed, task)
		}
	}

	return saveTaskBatch(ts, conf.Repo, "Modified", "", changed)
}

// CommandNext prints the unresolved tasks associated with the current context.
// This is the default command.
func CommandNext(conf Config, ctx, query Query) error {
	ts, err := LoadTaskSet(conf.Repo, conf.IDsFile, false)
	if err != nil {
		return err
	}

	if len(query.IDs) > 0 {
		// addressing task by ID, ignores context
		if query.HasOperators() {
			return errors.New("operators not valid when addressing task by ID")
		}
	} else {
		// apply context
		query, err = query.Merge(ctx)
		if err != nil {
			return err
		}
	}

	ts.Filter(query)
	if err := ts.DisplayByNext(ctx, true); err != nil {
		return err
	}

	return nil
}

// CommandNote edits or prints the markdown note associated with the task.
func CommandNote(conf Config, ctx, query Query) error {
	if len(query.IDs) == 0 {
		return errors.New("no ID(s) specified")
	}

	if query.HasOperators() {
		return errors.New("operators not valid in this context")
	}

	ts, err := LoadTaskSet(conf.Repo, conf.IDsFile, false)
	if err != nil {
		return err
	}

	var changed []Task
	for _, id := range query.IDs {
		task, err := ts.GetByID(id)
		if err != nil {
			return err
		}
		if query.Text != "" {
			if task.Notes == "" {
				task.Notes = query.Text
			} else {
				task.Notes += "\n" + query.Text
			}
			if err := ts.UpdateTask(task); err != nil {
				return err
			}
			changed = append(changed, task)
		} else if StdoutIsTTY() {
			edited, err := EditBytes(
				[]byte(task.Notes),
				MakeTempFilename(task.ID, task.Summary, "md"),
			)
			if err != nil {
				return err
			}
			task.Notes = string(edited)
			if err := ts.UpdateTask(task); err != nil {
				return err
			}
			changed = append(changed, task)
		} else {
			if err := WriteStdout([]byte(task.Notes)); err != nil {
				return fmt.Errorf("could not write to stdout: %w", err)
			}
		}
	}

	return saveTaskBatch(ts, conf.Repo, "Edit note", "", changed)
}

// CommandOpen opens a task URL in the browser, if the task has a URL.
func CommandOpen(conf Config, ctx, query Query) error {
	if len(query.IDs) == 0 {
		return errors.New("no ID(s) specified")
	}

	if query.HasOperators() {
		return errors.New("operators not valid in this context")
	}

	ts, err := LoadTaskSet(conf.Repo, conf.IDsFile, false)
	if err != nil {
		return err
	}

	for _, id := range query.IDs {
		task, err := ts.GetByID(id)
		if err != nil {
			return err
		}
		urls := xurls.Relaxed().FindAllString(task.Summary+" "+task.Notes, -1)

		if len(urls) == 0 {
			return fmt.Errorf("no URLs found in task %v", task.ID)
		}

		for _, url := range urls {
			if err := OpenBrowser(url); err != nil {
				return err
			}
		}
	}

	return nil
}

// CommandRemove removes a task by ID from the database.
func CommandRemove(conf Config, ctx, query Query) error {
	if len(query.IDs) == 0 {
		return errors.New("no ID(s) specified")
	}

	if query.HasOperators() {
		return errors.New("operators not valid in this context")
	}

	ts, err := LoadTaskSet(conf.Repo, conf.IDsFile, false)
	if err != nil {
		return err
	}

	for _, id := range query.IDs {
		task, err := ts.GetByID(id)
		if err != nil {
			return err
		}
		fmt.Println(task)
	}

	if StdoutIsTTY() {
		if err := Confirm(
			"\nThe above %d task(s) will be deleted without checking subtasks. Continue?",
			len(query.IDs),
		); err != nil {
			return err
		}
	}

	var changed []Task

	for _, id := range query.IDs {
		task, err := ts.GetByID(id)
		if err != nil {
			return err
		}
		// Mark our task for deletion
		task.Deleted = true

		// UpdateTask validates and normalises our task object
		if err := ts.UpdateTask(task); err != nil {
			return err
		}
		changed = append(changed, task)
	}

	details := ""
	if query.Text != "" {
		details = "\n\n" + query.Text
	}
	return saveTaskBatch(ts, conf.Repo, "Removed:", details, changed)
}

// CommandShowActive prints a list of active tasks.
func CommandShowActive(conf Config, ctx, query Query) error {
	ts, err := LoadTaskSet(conf.Repo, conf.IDsFile, false)
	if err != nil {
		return err
	}

	query, err = query.Merge(ctx)
	if err != nil {
		return err
	}
	ts.Filter(query)
	ts.FilterByStatus(STATUS_ACTIVE)
	if err := ts.DisplayByNext(ctx, true); err != nil {
		return err
	}

	return nil
}

// CommandShowProjects prints a list of projects associated with all tasks.
// Ignores context/query for valid output.
func CommandShowProjects(conf Config, ctx, query Query) error {
	if len(query.IDs) > 0 || query.HasOperators() {
		return errors.New("query/context not supported for show-projects")
	}

	ts, err := LoadTaskSet(conf.Repo, conf.IDsFile, true)
	if err != nil {
		return err
	}

	if err := ts.DisplayProjects(); err != nil {
		return err
	}

	return nil
}

// CommandShowOpen prints a list of open tasks without truncation.
func CommandShowOpen(conf Config, ctx, query Query) error {
	ts, err := LoadTaskSet(conf.Repo, conf.IDsFile, false)
	if err != nil {
		return err
	}

	query, err = query.Merge(ctx)
	if err != nil {
		return err
	}
	ts.Filter(query)
	if err := ts.DisplayByNext(ctx, false); err != nil {
		return err
	}

	return nil
}

// CommandShowPaused prints a list of paused tasks.
func CommandShowPaused(conf Config, ctx, query Query) error {
	ts, err := LoadTaskSet(conf.Repo, conf.IDsFile, false)
	if err != nil {
		return err
	}

	query, err = query.Merge(ctx)
	if err != nil {
		return err
	}
	ts.Filter(query)
	ts.FilterByStatus(STATUS_PAUSED)
	if err := ts.DisplayByNext(ctx, true); err != nil {
		return err
	}

	return nil
}

// CommandShowResolved prints a list of resolved tasks.
func CommandShowResolved(conf Config, ctx, query Query) error {
	ts, err := LoadTaskSet(conf.Repo, conf.IDsFile, true)
	if err != nil {
		return err
	}

	query, err = query.Merge(ctx)
	if err != nil {
		return err
	}

	ts.UnHide()
	ts.Filter(query)
	ts.FilterByStatus(STATUS_RESOLVED)
	if err := ts.DisplayByWeek(); err != nil {
		return err
	}

	return nil
}

// CommandShowTags prints a list of all tags associated with non-resolved tasks.
func CommandShowTags(conf Config, ctx, query Query) error {
	ts, err := LoadTaskSet(conf.Repo, conf.IDsFile, false)
	if err != nil {
		return err
	}

	query, err = query.Merge(ctx)
	if err != nil {
		return err
	}
	ts.Filter(query)

	for tag := range ts.GetTags() {
		fmt.Println(tag)
	}

	return nil
}

// CommandShowTemplates show a list of task templates.
func CommandShowTemplates(conf Config, ctx, query Query) error {
	ts, err := LoadTaskSet(conf.Repo, conf.IDsFile, false)
	if err != nil {
		return err
	}

	ts.UnHide()
	ts.FilterByStatus(STATUS_TEMPLATE)

	query, err = query.Merge(ctx)
	if err != nil {
		return err
	}
	ts.Filter(query)
	if err := ts.DisplayByNext(ctx, true); err != nil {
		return err
	}

	return nil
}

// CommandShowUnorganised prints a list of tasks without tags or projects.
// no context / query valid.
func CommandShowUnorganised(conf Config, ctx, query Query) error {
	if len(query.IDs) > 0 || query.HasOperators() {
		return errors.New("query/context not used for show-unorganised")
	}

	ts, err := LoadTaskSet(conf.Repo, conf.IDsFile, false)
	if err != nil {
		return err
	}

	ts.FilterOrganised()
	if err := ts.DisplayByNext(ctx, true); err != nil {
		return err
	}

	return nil
}

// CommandStart marks an existing task as started, by ID. If no ID is
// specified, it creates a new task and starts it.
func CommandStart(conf Config, ctx, query Query) error {
	ts, err := LoadTaskSet(conf.Repo, conf.IDsFile, false)
	if err != nil {
		return err
	}

	if query.HasTemplate() {
		return errors.New("templates not yet supported for start command")
	}
	if query.HasWildcardTags() {
		return errors.New("cannot use wildcard tags with start command")
	}
	if len(query.Priorities) > 1 {
		return errMultiplePriorities("start")
	}

	if len(query.IDs) > 0 {
		var changed []Task
		// start given tasks by IDs
		for _, id := range query.IDs {
			task, err := ts.GetByID(id)
			if err != nil {
				return err
			}
			task.Status = STATUS_ACTIVE

			if query.Text != "" {
				task.Notes += "\n" + query.Text
			}

			if err := ts.UpdateTask(task); err != nil {
				return err
			}

			changed = append(changed, task)
		}

		if err := saveTaskBatch(ts, conf.Repo, "Started", "", changed); err != nil {
			return err
		}
		for _, task := range changed {
			if task.Notes != "" {
				fmt.Printf("\nNotes on task %d:\n\033[38;5;245m%s\033[0m\n\n", task.ID, task.Notes)
			}
		}
	} else if query.Text != "" {
		if query.DateFilter != "" && query.DateFilter != "in" && query.DateFilter != "on" {
			return errors.New("cannot use date filter with start command")
		}

		// create a new task that is already active (started)
		query, err = query.Merge(withoutDueFilter(ctx))
		if err != nil {
			return err
		}
		query = withoutPriorityFilter(query)
		task := Task{
			WritePending: true,
			Status:       STATUS_ACTIVE,
			Summary:      query.Text,
			Tags:         withoutWildcardTags(query.Tags),
			Project:      query.Project,
			Priority:     query.Priority,
			Due:          query.Due,
			Notes:        query.Note,
		}
		task, err = ts.LoadTask(task)
		if err != nil {
			return err
		}
		if err := ts.SavePendingChanges(); err != nil {
			return err
		}
		if err := GitCommit(conf.Repo, "Added and started %s", task); err != nil {
			return err
		}
	} else {
		return errors.New("nothing to do -- specify an ID or describe a task")
	}

	return nil
}

// CommandStop marks a task as stopped.
func CommandStop(conf Config, ctx, query Query) error {
	ts, err := LoadTaskSet(conf.Repo, conf.IDsFile, false)
	if err != nil {
		return err
	}

	if query.HasOperators() {
		return errors.New("operators not valid in this context")
	}

	if len(query.IDs) == 0 {
		return errors.New("no ID(s) specified")
	}

	var changed []Task
	for _, id := range query.IDs {
		task, err := ts.GetByID(id)
		if err != nil {
			return err
		}
		task.Status = STATUS_PAUSED

		if query.Text != "" {
			task.Notes += "\n" + query.Text
		}

		if err := ts.UpdateTask(task); err != nil {
			return err
		}
		changed = append(changed, task)
	}

	return saveTaskBatch(ts, conf.Repo, "Stopped", "", changed)
}

// CommandSync pushes and pulls task database changes from the remote repository.
func CommandSync(repoPath string) error {
	return Sync(repoPath)
}

// CommandTemplate creates a new task template.
func CommandTemplate(conf Config, ctx, query Query) error {
	if query.HasWildcardTags() {
		return errors.New("cannot use wildcard tags with template command")
	}
	if len(query.Priorities) > 1 {
		return errMultiplePriorities("template")
	}
	if !query.DueEnd.IsZero() {
		return errors.New("cannot use due date range with template command")
	}

	ts, err := LoadTaskSet(conf.Repo, conf.IDsFile, false)
	if err != nil {
		return err
	}

	if len(query.IDs) > 0 {
		var changed []Task
		for _, id := range query.IDs {
			task, err := ts.GetByID(id)
			if err != nil {
				return err
			}
			task.Status = STATUS_TEMPLATE

			if err := ts.UpdateTask(task); err != nil {
				return err
			}
			changed = append(changed, task)
		}

		return saveTaskBatch(ts, conf.Repo, "Changed", " to Template", changed)
	} else if query.Text != "" {
		query, err = query.Merge(withoutDueFilter(ctx))
		if err != nil {
			return err
		}
		query = withoutPriorityFilter(query)
		task := Task{
			WritePending: true,
			Status:       STATUS_TEMPLATE,
			Summary:      query.Text,
			Tags:         withoutWildcardTags(query.Tags),
			Project:      query.Project,
			Priority:     query.Priority,
			Notes:        query.Note,
			Due:          query.Due,
		}
		task, err = ts.LoadTask(task)
		if err != nil {
			return err
		}
		if err := ts.SavePendingChanges(); err != nil {
			return err
		}
		if err := GitCommit(conf.Repo, "Created Template %s", task); err != nil {
			return err
		}
	}

	return nil
}

// CommandUndo performs undo with git revert.
func CommandUndo(conf Config, args []string, ctx, query Query) error {
	var err error

	n := 1
	if len(args) == 3 {
		n, err = strconv.Atoi(args[2])
		if err != nil {
			Help(CMD_UNDO)

			return err
		}
	}

	return RunGitCmd(
		conf.Repo, "revert", "--no-gpg-sign", "--no-edit", "HEAD~"+strconv.Itoa(n)+"..",
	)
}

// CommandVersion prints version information for the dstask binary.
func CommandVersion() {
	fmt.Printf("Version: %s\nGit commit: %s\n", VERSION, GIT_COMMIT)
	if BUILD_DATE != "Unknown" {
		fmt.Printf("Build date: %s\n", BUILD_DATE)
	}
}
