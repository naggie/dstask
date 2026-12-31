package dstask

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"reflect"
	"strings"
	"time"

	"gopkg.in/yaml.v3"
)

// gitOutput runs git in the dstask repo and returns stdout.
func gitOutput(repoPath string, args ...string) ([]byte, error) {
	cmd := exec.Command("git", append([]string{"-C", repoPath}, args...)...)
	cmd.Stderr = os.Stderr

	return cmd.Output()
}

// ResolveConflicts finishes a merge left uncommitted by git pull. Each task
// with a conflicted file, or that the merge left in several statuses, is
// merged field by field from the merge base, HEAD and MERGE_HEAD, then the
// merge is committed. Anything it cannot handle is returned as an error with
// the merge still in progress.
func ResolveConflicts(repoPath string) error {
	conflicted, err := gitPaths(repoPath, "diff", "--name-only", "--diff-filter=U", "-z")
	if err != nil {
		return fmt.Errorf("failed to list conflicted files: %w", err)
	}

	uuids, err := splitTasks(repoPath)
	if err != nil {
		return err
	}

	for _, p := range conflicted {
		status := path.Dir(p)
		name := path.Base(p)
		uuid := strings.TrimSuffix(name, ".yml")

		if !StrSliceContains(ALL_STATUSES, status) || len(name) != TASK_FILENAME_LEN ||
			!IsValidUUID4String(uuid) {
			return fmt.Errorf("conflicted file %s is not a task", p)
		}

		if !StrSliceContains(uuids, uuid) {
			uuids = append(uuids, uuid)
		}
	}

	baseOut, err := gitOutput(repoPath, "merge-base", "HEAD", "MERGE_HEAD")
	if err != nil {
		return fmt.Errorf("failed to find merge base: %w", err)
	}

	base := strings.TrimSpace(string(baseOut))

	for _, uuid := range uuids {
		baseTask, err := taskAtRev(repoPath, base, uuid)
		if err != nil {
			return err
		}

		ours, err := taskAtRev(repoPath, "HEAD", uuid)
		if err != nil {
			return err
		}

		theirs, err := taskAtRev(repoPath, "MERGE_HEAD", uuid)
		if err != nil {
			return err
		}

		// A task deleted on one side and edited on the other is kept: the
		// edit carries information, the deletion can be repeated.
		var merged Task

		switch {
		case ours == nil:
			merged = *theirs
		case theirs == nil:
			merged = *ours
		default:
			if baseTask == nil {
				baseTask = &Task{UUID: uuid}
			}

			merged, err = mergeTasks(*baseTask, *ours, *theirs)
			if err != nil {
				return err
			}
		}

		if err := merged.SaveToDisk(repoPath); err != nil {
			return err
		}

		fmt.Printf("Merged conflicting changes to task: %s\n", merged.Summary)
	}

	if err := RunGitCmd(repoPath, "add", "-A"); err != nil {
		return fmt.Errorf("failed to add merged tasks: %w", err)
	}

	return RunGitCmd(repoPath, "commit", "--no-gpg-sign", "--no-edit")
}

// gitPaths runs a git command with NUL separated output and returns the paths.
func gitPaths(repoPath string, args ...string) ([]string, error) {
	out, err := gitOutput(repoPath, args...)
	if err != nil {
		return nil, err
	}

	return strings.FieldsFunc(string(out), func(r rune) bool { return r == 0 }), nil
}

// splitTasks returns the tasks that the merge in progress left in several
// status directories, because each side moved the file to a different one. A
// task that was already like that on one side is left alone.
func splitTasks(repoPath string) ([]string, error) {
	var split, known []string

	for _, args := range [][]string{
		{"ls-tree", "-r", "-z", "--name-only", "HEAD"},
		{"ls-tree", "-r", "-z", "--name-only", "MERGE_HEAD"},
		{"ls-files", "-z"},
	} {
		paths, err := gitPaths(repoPath, args...)
		if err != nil {
			return nil, fmt.Errorf("failed to list tasks: %w", err)
		}

		statuses := make(map[string]string)
		split = nil

		for _, p := range paths {
			status, name := path.Dir(p), path.Base(p)
			uuid := strings.TrimSuffix(name, ".yml")

			if !StrSliceContains(ALL_STATUSES, status) || !IsValidUUID4String(uuid) {
				continue
			}

			if other, ok := statuses[uuid]; ok && other != status &&
				!StrSliceContains(known, uuid) {
				split = append(split, uuid)
			}

			statuses[uuid] = status
		}

		known = append(known, split...)
	}

	return split, nil
}

// taskAtRev loads a task from whichever status directory holds it at rev. It
// returns nil if the task does not exist at rev.
func taskAtRev(repoPath, rev, uuid string) (*Task, error) {
	for _, status := range ALL_STATUSES {
		p := status + "/" + uuid + ".yml"

		// ls-tree prints nothing for a missing path, where show would fail
		// and leave no way to tell absence from a real error.
		ls, err := gitOutput(repoPath, "ls-tree", "--name-only", rev, "--", p)
		if err != nil {
			return nil, fmt.Errorf("failed to list %s at %s: %w", p, rev, err)
		}

		if len(ls) == 0 {
			continue
		}

		data, err := gitOutput(repoPath, "show", rev+":"+p)
		if err != nil {
			return nil, fmt.Errorf("failed to read %s at %s: %w", p, rev, err)
		}

		t := Task{UUID: uuid}
		if err := yaml.Unmarshal(data, &t); err != nil {
			return nil, fmt.Errorf("failed to unmarshal %s at %s: %w", p, rev, err)
		}

		t.Status = status

		return &t, nil
	}

	return nil, nil
}

// mergeTasks does a field by field three-way merge. A field changed on one
// side only takes that change. A field changed differently on both sides
// keeps ours, and the other value is recorded in the notes for manual
// cleanup. Notes are text-merged and keep conflict markers if that fails.
func mergeTasks(base, ours, theirs Task) (Task, error) {
	var lost []string

	m := ours
	m.WritePending = true

	m.Summary = merge3("summary", base.Summary, ours.Summary, theirs.Summary, &lost)
	m.Project = merge3("project", base.Project, ours.Project, theirs.Project, &lost)
	m.Priority = merge3("priority", base.Priority, ours.Priority, theirs.Priority, &lost)
	m.DelegatedTo = merge3(
		"delegatedto", base.DelegatedTo, ours.DelegatedTo, theirs.DelegatedTo, &lost,
	)
	m.Subtasks = merge3("subtasks", base.Subtasks, ours.Subtasks, theirs.Subtasks, &lost)
	m.Created = merge3("created", base.Created.UTC(), ours.Created.UTC(), theirs.Created.UTC(), &lost)
	m.Resolved = merge3(
		"resolved", base.Resolved.UTC(), ours.Resolved.UTC(), theirs.Resolved.UTC(), &lost,
	)
	m.Due = merge3("due", base.Due.UTC(), ours.Due.UTC(), theirs.Due.UTC(), &lost)
	m.Tags = mergeSet(base.Tags, ours.Tags, theirs.Tags)
	m.Dependencies = mergeSet(base.Dependencies, ours.Dependencies, theirs.Dependencies)

	// a status clash is not recorded: resolved wins, otherwise ours.
	var discard []string

	m.Status = merge3("status", base.Status, ours.Status, theirs.Status, &discard)
	if len(discard) > 0 && theirs.Status == STATUS_RESOLVED {
		m.Status = STATUS_RESOLVED
	}

	notes, err := mergeText(base.Notes, ours.Notes, theirs.Notes)
	if err != nil {
		return Task{}, err
	}

	if len(lost) > 0 {
		if notes != "" {
			notes += "\n\n"
		}

		notes += strings.Join(lost, "\n")
	}

	m.Notes = notes

	return m, nil
}

// merge3 returns the three-way merge of a single value. On a clash it keeps
// ours and appends a description of theirs to lost.
func merge3[T any](field string, base, ours, theirs T, lost *[]string) T {
	switch {
	case reflect.DeepEqual(ours, theirs), reflect.DeepEqual(base, theirs):
		return ours
	case reflect.DeepEqual(base, ours):
		return theirs
	}

	v := any(theirs)
	if t, ok := v.(time.Time); ok {
		v = t.Format(time.RFC3339)
	}

	*lost = append(*lost, fmt.Sprintf("sync conflict: %s was %v on other side", field, v))

	return ours
}

// mergeSet keeps ours, adds what theirs added and drops what theirs removed.
func mergeSet(base, ours, theirs []string) []string {
	merged := []string{}

	for _, s := range ours {
		if StrSliceContains(base, s) && !StrSliceContains(theirs, s) {
			continue
		}

		merged = append(merged, s)
	}

	for _, s := range theirs {
		if !StrSliceContains(base, s) && !StrSliceContains(merged, s) {
			merged = append(merged, s)
		}
	}

	return merged
}

// mergeText runs git merge-file on three versions of a text, returning the
// result with conflict markers left in place if the merge clashes.
func mergeText(base, ours, theirs string) (string, error) {
	if ours == theirs || base == theirs {
		return ours, nil
	}

	if base == ours {
		return theirs, nil
	}

	dir, err := os.MkdirTemp("", "dstask-merge")
	if err != nil {
		return "", err
	}
	defer func() { _ = os.RemoveAll(dir) }()

	var paths []string

	// merge-file works on lines, so each version gets a final newline that
	// is stripped from the result.
	for _, v := range []struct{ name, text string }{
		{"local", ours}, {"base", base}, {"remote", theirs},
	} {
		p := filepath.Join(dir, v.name)
		if err := os.WriteFile(p, []byte(v.text+"\n"), 0o600); err != nil {
			return "", err
		}

		paths = append(paths, p)
	}

	cmd := exec.Command(
		"git", "merge-file", "-p", "-L", "local", "-L", "base", "-L", "remote",
		paths[0], paths[1], paths[2],
	)

	var stdout bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = os.Stderr

	// exit status is the number of conflicts; only a negative one is an error
	var exitErr *exec.ExitError
	if err := cmd.Run(); err != nil && (!errors.As(err, &exitErr) || exitErr.ExitCode() < 0 ||
		exitErr.ExitCode() > 127) {
		return "", fmt.Errorf("failed to merge notes: %w", err)
	}

	return strings.TrimSuffix(stdout.String(), "\n"), nil
}
