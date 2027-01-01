package dstask

import (
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

const versionFile = ".dstask-version"

var migrationNow = time.Now

func migrationDue(now time.Time) bool {
	return !now.Before(time.Date(2027, time.August, 1, 0, 0, 0, 0, now.Location()))
}

// MigrateLocal runs the scheduled migration on repositories without remotes.
// With a remote, sync must pull before deciding whether to migrate.
func MigrateLocal(repo string) {
	if !migrationDue(migrationNow()) {
		return
	}
	if _, err := os.Lstat(filepath.Join(repo, versionFile)); !os.IsNotExist(err) {
		return
	}
	remotes, err := gitOutput(repo, "remote")
	if err != nil {
		fmt.Fprintf(os.Stderr, "Warning: cannot check remotes; skipping migration: %v\n", err)
		return
	}
	if len(remotes) == 0 {
		autoMigrate(repo)
	}
}

func autoMigrate(repo string) {
	if err := migrateTasks(repo, taskExtYAML, false); err != nil {
		fmt.Fprintf(os.Stderr, "Warning: continuing with YAML: %v\n", err)
	}
}

func warnMissingVersion() {
	fmt.Fprintln(os.Stderr, "Warning: Markdown tasks found without "+versionFile+".",
		"New tasks will use YAML. Restore the marker or run dstask migrate to use Markdown.")
}

func repoFormat(repo string) (string, error) {
	p := filepath.Join(repo, versionFile)
	info, err := os.Lstat(p)
	if os.IsNotExist(err) {
		return taskExtYAML, nil
	}
	if err != nil {
		return "", err
	}
	if !info.Mode().IsRegular() {
		return "", fmt.Errorf("%s must be a regular file", versionFile)
	}
	data, err := os.ReadFile(p)
	if err != nil {
		return "", err
	}
	if version := strings.TrimSpace(string(data)); version != "2" {
		return "", fmt.Errorf("unsupported dstask database version %q; upgrade dstask", version)
	}
	return taskExtMarkdown, nil
}

// CommandMigrate opts this repository into Markdown storage on all machines.
func CommandMigrate(repo string) error {
	format, err := repoFormat(repo)
	if err != nil {
		return err
	}
	if err := migrateTasks(repo, format, false); err != nil {
		return err
	}
	fmt.Println("Tasks are stored as Markdown. Run dstask sync to update the remote.")
	return nil
}

// Only sync in a migrated repository reconciles conflicting copies.
func migrateTasks(repo, format string, reconcile bool) error {
	legacy := make(map[string]string)
	markdown := make(map[string]string)
	var problems []error
	for _, status := range ALL_STATUSES {
		dir := filepath.Join(repo, status)
		info, err := os.Lstat(dir)
		if os.IsNotExist(err) {
			continue
		}
		if err != nil {
			return err
		}
		if !info.IsDir() {
			return fmt.Errorf("expected task directory at %s", dir)
		}
		entries, err := os.ReadDir(dir)
		if err != nil {
			return err
		}
		for _, entry := range entries {
			uuid, ext, ok := parseTaskFilename(entry.Name())
			if !ok {
				continue
			}
			if !entry.Type().IsRegular() {
				return fmt.Errorf("not a regular task file: %s/%s", status, entry.Name())
			}
			files := legacy
			if ext == taskExtMarkdown {
				files = markdown
			}
			if previous := files[uuid]; previous != "" {
				problems = append(problems, fmt.Errorf("duplicate task files %s/%s and %s/%s",
					previous, entry.Name(), status, entry.Name()))
				continue
			}
			files[uuid] = status
		}
	}
	if len(legacy) == 0 && (format == taskExtMarkdown || len(problems) != 0) {
		return errors.Join(problems...)
	}
	status, err := gitOutput(repo, "status", "--porcelain", "--untracked-files=normal")
	if err != nil {
		return err
	}
	if len(status) != 0 || mergeInProgress(repo) {
		return errors.New(
			"migration requires a clean repository; commit or stash your changes first",
		)
	}

	// An unborn branch has no tree to check out. Only the marker is new.
	head, err := gitOutput(repo, "rev-parse", "--quiet", "--verify", "HEAD")
	if err != nil {
		if len(legacy)+len(markdown)+len(problems) != 0 {
			return fmt.Errorf("commit your tasks before migrating: %w", err)
		}
		return commitInitialFormat(repo)
	}

	// Convert and commit off-branch so a failed write or commit hook cannot
	// leave a partially converted checkout.
	tmp, err := os.MkdirTemp("", "dstask-migrate-*")
	if err != nil {
		return err
	}
	defer func() { _ = os.RemoveAll(tmp) }()
	if _, err := gitOutput(repo, "worktree", "add", "--quiet", "--detach", tmp, strings.TrimSpace(string(head))); err != nil {
		return err
	}
	defer func() { _, _ = gitOutput(repo, "worktree", "remove", "--force", tmp) }()

	paths := []string{versionFile}
	for _, uuid := range slices.Sorted(maps.Keys(legacy)) {
		changed, err := convertTask(tmp, uuid, legacy[uuid], markdown[uuid], reconcile)
		if err != nil {
			problems = append(problems, err)
			continue
		}
		paths = append(paths, changed...)
	}
	if len(problems) != 0 {
		return fmt.Errorf("migration aborted; no files changed:\n%w", errors.Join(problems...))
	}

	if err := commitMigration(tmp, paths); err != nil {
		return err
	}
	commit, err := gitOutput(tmp, "rev-parse", "HEAD")
	if err != nil {
		return err
	}
	// Accept CRLF in checked-out YAML as clean without expanding LF in
	// the new Markdown files on checkout.
	_, err = gitOutput(
		repo,
		"-c", "core.autocrlf=input",
		"merge",
		"--ff-only",
		"--no-overwrite-ignore",
		strings.TrimSpace(string(commit)),
	)
	if err != nil {
		return err
	}
	fmt.Fprintf(os.Stderr, "Converted %d YAML task(s) to Markdown\n", len(legacy))
	return nil
}

func commitInitialFormat(repo string) error {
	if err := commitMigration(repo, []string{versionFile}); err != nil {
		_, _ = gitOutput(repo, "rm", "--cached", "--ignore-unmatch", "--", versionFile)
		_ = os.Remove(filepath.Join(repo, versionFile))
		return err
	}
	return nil
}

func commitMigration(repo string, paths []string) error {
	if err := os.WriteFile(filepath.Join(repo, versionFile), []byte("2\n"), 0o600); err != nil {
		return err
	}
	if err := stagePaths(repo, paths); err != nil {
		return err
	}
	_, err := gitOutput(
		repo,
		"commit",
		"--no-gpg-sign",
		"-m",
		"Migrate dstask tasks to Markdown with YAML front matter",
	)
	return err
}

func convertTask(repo, uuid, status, mdStatus string, reconcile bool) ([]string, error) {
	read := func(status, ext string) (Task, error) {
		t := Task{UUID: uuid, Status: status}
		p := filepath.Join(status, uuid+ext)
		data, err := os.ReadFile(filepath.Join(repo, p))
		if err == nil {
			err = decodeTaskData(data, ext, &t, true)
		}
		if err != nil {
			return Task{}, fmt.Errorf("%s: %w", p, err)
		}
		t.Status = status
		return t, nil
	}
	t, err := read(status, taskExtYAML)
	var md Task
	if mdStatus != "" {
		var mdErr error
		md, mdErr = read(mdStatus, taskExtMarkdown)
		err = errors.Join(err, mdErr)
	}
	if err != nil {
		return nil, err
	}
	old := filepath.Join(status, uuid+taskExtYAML)
	paths := []string{old}
	if mdStatus != "" {
		if md.Equals(t) {
			return paths, os.Remove(filepath.Join(repo, old))
		}
		mdPath := filepath.Join(mdStatus, uuid+taskExtMarkdown)
		if !reconcile {
			return nil, fmt.Errorf(
				"conflicting copies %s and %s; resolve manually before migrating",
				old, mdPath,
			)
		}
		merged, err := mergeCopies(repo, "HEAD", md, t)
		if err != nil {
			return nil, err
		}
		if err := merged.saveReplacingCopies(repo); err != nil {
			return nil, err
		}
		paths = append(paths, mdPath)
		if merged.Status != mdStatus {
			paths = append(paths, filepath.Join(merged.Status, uuid+taskExtMarkdown))
		}
		return paths, nil
	}
	disk := t
	disk.Status = ""
	data, err := encodeTask(disk, taskExtMarkdown)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", old, err)
	}
	dest := filepath.Join(t.Status, uuid+taskExtMarkdown)
	if err := os.WriteFile(filepath.Join(repo, dest), data, 0o600); err != nil {
		return nil, err
	}
	check, err := read(t.Status, taskExtMarkdown)
	if err != nil {
		return nil, err
	}
	if !t.Equals(check) {
		return nil, fmt.Errorf("%s: task data changed during Markdown conversion", old)
	}
	return append(paths, dest), os.Remove(filepath.Join(repo, old))
}
