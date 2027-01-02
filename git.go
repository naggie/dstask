package dstask

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path"
	"strings"
)

// RunGitCmd shells out to git in the context of the dstask repo.
func RunGitCmd(repoPath string, args ...string) error {
	args = append([]string{"-C", repoPath}, args...)

	return RunCmd("git", args...)
}

// GitCommit stages changes in the dstask repository and commits them.
func GitCommit(repoPath, format string, a ...any) error {
	msg := fmt.Sprintf(format, a...)

	fmt.Printf("\n%s\n", msg)
	fmt.Printf("\033[38;5;245m")
	defer fmt.Printf("\033[0m")

	// needed before add cmd, see diff-index command
	bins, err := os.ReadDir(path.Join(repoPath, ".git/objects"))
	if err != nil {
		return fmt.Errorf("failed to run git commit: %w", err)
	}

	brandNew := len(bins) <= 2

	// git add all changed/created files
	// could optimise this to be given an explicit list of
	// added/modified/deleted files -- only if slow.
	// tell git to stage (all) changes
	if err = RunGitCmd(repoPath, "add", "."); err != nil {
		return fmt.Errorf("failed to add changes to repo: %w", err)
	}

	// check for changes -- returns exit status 1 on change. Make sure git repo
	// has commits first, to avoid missing HEAD error.
	if !brandNew && RunGitCmd(repoPath, "diff-index", "--quiet", "HEAD", "--") == nil {
		fmt.Println("No changes detected")

		return nil
	}

	if err = RunGitCmd(repoPath, "commit", "--no-gpg-sign", "-m", msg); err != nil {
		return fmt.Errorf("failed to commit changes: %w", err)
	}

	return nil
}

// GetRepoPath returns the full path to a file within the dstask git repo.
// Pass file as an empty string to return the git repo directory itself.
func GetRepoPath(repoPath, directory, file string) (string, error) {
	dir := path.Join(repoPath, directory)

	if _, err := os.Stat(dir); os.IsNotExist(err) {
		err = os.Mkdir(dir, 0o700)
		if err != nil {
			return "", fmt.Errorf("failed to create directory in git repository: %w", err)
		}
	} else if err != nil {
		return "", err
	}

	return path.Join(dir, file), nil
}

// EnsureRepoExists checks for the existence of a dstask repository,
// creating and initialising it if necessary.
func EnsureRepoExists(repoPath string) error {
	_, err := exec.LookPath("git")
	if err != nil {
		return errors.New("git required, please install")
	}

	gitDotGitLocation := path.Join(repoPath, ".git")
	if _, err := os.Stat(gitDotGitLocation); os.IsNotExist(err) {
		if StdoutIsTTY() {
			if err := Confirm("Could not find dstask repository at %s -- create?", repoPath); err != nil {
				return err
			}
		}

		err = os.Mkdir(repoPath, 0o700)
		if err != nil {
			return fmt.Errorf("failed to create directory in git repository: %w", err)
		}

		if err := RunGitCmd(repoPath, "init", "--quiet"); err != nil {
			return fmt.Errorf("failed to run git cmd: %w", err)
		}
		if err := commitInitialFormat(repoPath); err != nil {
			return err
		}
		fmt.Fprintln(os.Stderr, "Add a remote repository with: dstask git remote add origin <repo>")
	}

	return nil
}

func mergeInProgress(repo string) bool {
	_, err := gitOutput(repo, "rev-parse", "-q", "--verify", "MERGE_HEAD")
	return err == nil
}

// Stage generated task files verbatim: CRLF in a Markdown note is data.
// Stream exact paths so large migrations don't exceed the argument limit.
func stagePaths(repo string, paths []string) error {
	if len(paths) == 0 {
		return nil
	}
	cmd := exec.Command(
		"git",
		"-C",
		repo,
		"-c",
		"core.autocrlf=false",
		"add",
		"-f",
		"--pathspec-from-file=-",
		"--pathspec-file-nul",
	)
	cmd.Stdin = strings.NewReader(strings.Join(paths, "\x00"))
	cmd.Stderr = os.Stderr
	return cmd.Run()
}

// Check for duplicate paths even after a clean merge or fast-forward. Git
// doesn't know that different statuses and extensions can name one task.
// Duplicates that are all YAML are allowed: saving the task removes them.
func checkSyncTasks(repo, format string) error {
	out, err := gitOutput(repo, "ls-files", "-z", "--cached", "--others", "--exclude-standard",
		"--", "*"+taskExtMarkdown, "*"+taskExtYAML)
	if err != nil {
		return err
	}

	seen := make(map[string]string)
	warnOnMarkdown := format == taskExtYAML
	for _, p := range splitPaths(out) {
		uuid, ok := taskPathUUID(p)
		if !ok {
			continue
		}
		// In migrated repos the conversion pass reconciles incoming YAML.
		if format == taskExtMarkdown && path.Ext(p) == taskExtYAML {
			continue
		}
		if previous := seen[uuid]; previous != "" &&
			(path.Ext(previous) == taskExtMarkdown || path.Ext(p) == taskExtMarkdown) {
			return fmt.Errorf(
				"multiple files for task %s: %s and %s; "+
					"resolve duplicates or uncommitted changes before syncing",
				uuid, previous, p,
			)
		}
		seen[uuid] = p
		if warnOnMarkdown && path.Ext(p) == taskExtMarkdown {
			warnMissingVersion()
			warnOnMarkdown = false
		}
	}

	return nil
}

// Sync pulls, migrates eligible repositories and incoming YAML, then pushes.
func Sync(repoPath string) error {
	if _, err := repoFormat(repoPath); err != nil {
		return err
	}

	if mergeInProgress(repoPath) {
		return errors.New("finish the existing merge before sync")
	}

	// Task files are small and similar, so rename detection can take a removed
	// and an added task for one renamed file and mix them up. Without it, tasks
	// moved to another status are matched by UUID before the merge is committed.
	// The default strategy ignores no-renames in older versions of git.
	pullErr := RunGitCmd(
		repoPath, "pull", "--ff", "--no-rebase", "--no-edit", "--no-commit",
		"-s", "recursive", "-X", "no-renames",
	)

	merging := mergeInProgress(repoPath)
	if !merging {
		if pullErr != nil {
			return pullErr
		}
	} else if err := ResolveConflicts(repoPath); err != nil {
		if abortErr := RunGitCmd(repoPath, "merge", "--abort"); abortErr != nil {
			return fmt.Errorf("failed to abort merge after %w: %w", err, abortErr)
		}

		return fmt.Errorf(
			"could not merge automatically, merge aborted. "+
				"Resolve manually with dstask git pull: %w",
			err,
		)
	}

	// The pull may have brought in a migration from another device.
	format, err := repoFormat(repoPath)
	if err != nil {
		return err
	}
	if format == taskExtMarkdown {
		if err := migrateTasks(repoPath, format, true); err != nil {
			return err
		}
	} else {
		// ResolveConflicts already checked the merged tree before committing.
		if !merging {
			if err := checkSyncTasks(repoPath, format); err != nil {
				return err
			}
		}
		if migrationDue(migrationNow()) {
			autoMigrate(repoPath)
		}
	}

	return RunGitCmd(repoPath, "push")
}
