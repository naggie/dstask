package dstask

import (
	"bytes"
	"errors"
	"fmt"
	"maps"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"time"
)

// gitOutput runs git in the dstask repo and returns stdout.
func gitOutput(repoPath string, args ...string) ([]byte, error) {
	cmd := exec.Command("git", append([]string{"-C", repoPath}, args...)...)
	cmd.Stderr = os.Stderr

	return cmd.Output()
}

// splitPaths splits the NUL separated path list printed by git -z.
func splitPaths(out []byte) []string {
	if len(out) == 0 {
		return nil
	}

	return strings.Split(strings.TrimSuffix(string(out), "\x00"), "\x00")
}

// taskPathUUID returns the UUID of the task stored at a repo relative path.
func taskPathUUID(p string) (string, bool) {
	if !StrSliceContains(ALL_STATUSES, path.Dir(p)) {
		return "", false
	}

	uuid, _, ok := parseTaskFilename(path.Base(p))

	return uuid, ok
}

// Only path changes can hide a status or format conflict from Git. Leave
// clean content merges alone, including edits by older YAML clients.
func changedTaskPaths(repoPath, filter, from, to string) (map[string]bool, error) {
	out, err := gitOutput(
		repoPath, "diff", "--name-only", "--no-renames", "--diff-filter="+filter, "-z", from, to,
	)
	if err != nil {
		return nil, fmt.Errorf("failed to diff %s..%s: %w", from, to, err)
	}

	uuids := make(map[string]bool)

	for _, p := range splitPaths(out) {
		if uuid, ok := taskPathUUID(p); ok {
			uuids[uuid] = true
		}
	}

	return uuids, nil
}

func mergeBase(repo, a, b string) (string, error) {
	out, err := gitOutput(repo, "merge-base", a, b)
	if err != nil {
		return "", fmt.Errorf("failed to find merge base: %w", err)
	}
	return strings.TrimSpace(string(out)), nil
}

// ResolveConflicts handles Git conflicts and tasks moved on both sides.
func ResolveConflicts(repoPath string) error {
	base, err := mergeBase(repoPath, "HEAD", "MERGE_HEAD")
	if err != nil {
		return err
	}

	ours, err := changedTaskPaths(repoPath, "AD", base, "HEAD")
	if err != nil {
		return err
	}

	theirs, err := changedTaskPaths(repoPath, "AD", base, "MERGE_HEAD")
	if err != nil {
		return err
	}

	// Skip tasks both sides changed identically, such as by migrating
	// separately: merging each one is slow and there may be thousands.
	differ, err := changedTaskPaths(repoPath, "ADMT", "HEAD", "MERGE_HEAD")
	if err != nil {
		return err
	}

	uuids := make(map[string]bool)
	for uuid := range ours {
		if theirs[uuid] && differ[uuid] {
			uuids[uuid] = true
		}
	}

	// A manual edit under another status or extension may be invisible
	// to Git's path-based conflict detection. Don't replace it.
	status, err := gitOutput(repoPath, "status", "--porcelain", "--no-renames", "-uall", "-z")
	if err != nil {
		return err
	}
	for _, entry := range splitPaths(status) {
		p := entry[3:]
		uuid, ok := taskPathUUID(p)
		switch entry[:2] {
		case "DD", "AU", "UD", "UA", "DU", "AA", "UU":
			if p == versionFile {
				return fmt.Errorf("conflicting database versions in %s", versionFile)
			}
			if !ok {
				return fmt.Errorf("conflicted file %s is not a task", p)
			}
			uuids[uuid] = true
		default:
			if entry[1] != ' ' && (uuids[uuid] || p == versionFile) {
				return fmt.Errorf("uncommitted change to %s; commit or stash it before syncing", p)
			}
		}
	}

	format, err := repoFormat(repoPath)
	if err != nil {
		return err
	}
	for _, uuid := range slices.Sorted(maps.Keys(uuids)) {
		if err := resolveTask(repoPath, base, uuid, format == taskExtMarkdown); err != nil {
			return err
		}
	}

	if len(uuids) != 0 {
		// Include removed index entries as well as newly written files.
		files, err := gitOutput(repoPath, "ls-files", "-z", "--cached", "--others")
		if err != nil {
			return err
		}
		var paths []string
		for _, p := range splitPaths(files) {
			if uuid, ok := taskPathUUID(p); ok && uuids[uuid] {
				paths = append(paths, p)
			}
		}
		if err := stagePaths(repoPath, paths); err != nil {
			return fmt.Errorf("failed to stage merged tasks: %w", err)
		}
	}

	if err := checkSyncTasks(repoPath, format); err != nil {
		return err
	}

	return RunGitCmd(repoPath, "commit", "--no-gpg-sign", "--no-edit")
}

// An edit wins over deletion, but a format conversion alone does not.
func resolveTask(repoPath, base, uuid string, strictYAML bool) error {
	baseTask, err := taskAtRev(repoPath, base, uuid, false)
	if err != nil {
		return err
	}
	ours, err := taskAtRev(repoPath, "HEAD", uuid, strictYAML)
	if err != nil {
		return err
	}
	theirs, err := taskAtRev(repoPath, "MERGE_HEAD", uuid, strictYAML)
	if err != nil {
		return err
	}

	var merged *Task

	switch {
	case ours == nil && theirs == nil:
	case ours == nil:
		if baseTask == nil || !theirs.Equals(*baseTask) {
			merged = theirs
		}
	case theirs == nil:
		if baseTask == nil || !ours.Equals(*baseTask) {
			merged = ours
		}
	default:
		if baseTask == nil {
			baseTask = &Task{UUID: uuid}
		}
		m, err := mergeTasks(*baseTask, *ours, *theirs)
		if err != nil {
			return err
		}

		merged = &m
	}

	if merged == nil {
		return removeTaskFiles(repoPath, uuid)
	}

	if err := merged.saveReplacingCopies(repoPath); err != nil {
		return err
	}

	fmt.Printf("Merged changes to task: %s\n", merged.Summary)

	return nil
}

func removeTaskFiles(repoPath, uuid string) error {
	for _, status := range ALL_STATUSES {
		for _, ext := range taskExtensions {
			err := os.Remove(filepath.Join(repoPath, status, uuid+ext))
			if err != nil && !errors.Is(err, os.ErrNotExist) {
				return fmt.Errorf("could not remove task %s: %w", uuid, err)
			}
		}
	}

	return nil
}

func mergeCopies(repo, rev string, md, legacy Task) (Task, error) {
	base, err := copyBase(repo, rev, md.UUID)
	if err != nil {
		return Task{}, err
	}
	if base == nil {
		base = &Task{UUID: md.UUID}
	}
	return mergeTasks(*base, md, legacy)
}

// An offline client may have branched before the last edits to the YAML.
// Find the merge that brought the copies together: git log -m shows it
// adding Markdown to one parent and YAML to the other.
func copyBase(repo, rev, uuid string) (*Task, error) {
	out, err := gitOutput(repo, "log", "--full-history", "--topo-order", "-m", "--no-renames",
		"--format=%x00%P", "--name-status", "--diff-filter=AD", rev, "--",
		"*/"+uuid+taskExtYAML, "*/"+uuid+taskExtMarkdown)
	if err != nil {
		return nil, fmt.Errorf("failed to find history of %s: %w", uuid, err)
	}

	var lastParents, lastAdded string
	for _, entry := range splitPaths(out) {
		parents, changes, _ := strings.Cut(entry, "\n")
		var added, deleted string
		for _, line := range strings.Split(changes, "\n") {
			action, p, ok := strings.Cut(line, "\t")
			if !ok {
				continue
			}
			if action == "D" && path.Ext(p) == taskExtYAML {
				deleted = p
			}
			if action == "A" {
				added = path.Ext(p)
			}
		}
		if added == "" {
			continue
		}
		refs := strings.Fields(parents)
		if len(refs) == 2 && parents == lastParents && added != lastAdded {
			base, err := mergeBase(repo, refs[0], refs[1])
			if err != nil {
				return nil, err
			}
			return taskAtRev(repo, base, uuid, true)
		}
		// A manually restored YAML copy has no merge to trace.
		if len(refs) == 1 && added == taskExtMarkdown && deleted != "" {
			return readTaskAtPath(repo, parents, uuid, deleted, true)
		}
		lastParents, lastAdded = parents, added
	}
	return nil, nil
}

// taskAtRev reads a single task at rev, or nil if absent. Reconcile a mixed
// pair before merging branches; legacy YAML-only repos use the first copy.
func taskAtRev(repoPath, rev, uuid string, strictYAML bool) (*Task, error) {
	var candidates []string

	for _, status := range ALL_STATUSES {
		for _, ext := range taskExtensions {
			candidates = append(candidates, status+"/"+uuid+ext)
		}
	}

	// ls-tree prints nothing for a missing path, where show would fail and
	// leave no way to tell absence from a real error.
	args := append([]string{"ls-tree", "--name-only", "-z", rev, "--"}, candidates...)
	out, err := gitOutput(repoPath, args...)
	if err != nil {
		return nil, fmt.Errorf("failed to list task %s at %s: %w", uuid, rev, err)
	}

	paths := splitPaths(out)
	if len(paths) == 0 {
		return nil, nil
	}
	if len(paths) == 2 && path.Ext(paths[0]) != path.Ext(paths[1]) {
		mdPath, yamlPath := paths[0], paths[1]
		if path.Ext(mdPath) != taskExtMarkdown {
			mdPath, yamlPath = yamlPath, mdPath
		}
		md, err := readTaskAtPath(repoPath, rev, uuid, mdPath, true)
		if err != nil {
			return nil, err
		}
		legacy, err := readTaskAtPath(repoPath, rev, uuid, yamlPath, true)
		if err != nil {
			return nil, err
		}
		merged, err := mergeCopies(repoPath, rev, *md, *legacy)
		return &merged, err
	}
	hasMD := slices.ContainsFunc(paths, func(p string) bool {
		return path.Ext(p) == taskExtMarkdown
	})
	if len(paths) > 1 && (strictYAML || hasMD) {
		return nil, fmt.Errorf(
			"multiple files for task %s at %s: %s", uuid, rev, strings.Join(paths, ", "),
		)
	}

	// ls-tree sorts by name, candidates are in status order
	p := candidates[slices.IndexFunc(candidates, func(c string) bool {
		return slices.Contains(paths, c)
	})]
	return readTaskAtPath(repoPath, rev, uuid, p, strictYAML)
}

func readTaskAtPath(repoPath, rev, uuid, p string, strictYAML bool) (*Task, error) {
	data, err := gitOutput(repoPath, "show", rev+":"+p)
	if err != nil {
		return nil, fmt.Errorf("failed to read %s at %s: %w", p, rev, err)
	}

	ext := path.Ext(p)
	t := Task{UUID: uuid}
	if err := decodeTaskData(data, ext, &t, strictYAML || ext == taskExtMarkdown); err != nil {
		return nil, fmt.Errorf("failed to decode %s at %s: %w", p, rev, err)
	}
	t.Status = path.Dir(p)
	return &t, nil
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
	m.Created = merge3(
		"created",
		base.Created.UTC(),
		ours.Created.UTC(),
		theirs.Created.UTC(),
		&lost,
	)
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
	defer func() {
		if err := os.RemoveAll(dir); err != nil {
			fmt.Fprintf(os.Stderr, "Warning: failed to remove temporary merge directory: %v\n", err)
		}
	}()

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
