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
	return gitCommit(repoPath, msg, nil)
}

// gitCommit can compute a batch summary after staging, when Git knows which
// task files actually changed. Single-task callers still use GitCommit.
func gitCommit(repoPath, msg string, summarize func([]string) string) error {
	if summarize == nil {
		fmt.Printf("\n%s\n", msg)
		fmt.Printf("\033[38;5;245m")
		defer fmt.Printf("\033[0m")
	}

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

	if summarize != nil {
		// Use the cached diff with rename detection disabled: both paths
		// of a moved task carry its UUID, and the summary deduplicates it.
		data, err := exec.Command(
			"git", "-C", repoPath, "diff", "--cached", "--no-renames", "--name-only", "-z",
		).Output()
		if err != nil {
			return fmt.Errorf("failed to list staged changes: %w", err)
		}
		msg = summarize(strings.Split(string(data), "\x00"))
		fmt.Printf("\n%s\n", msg)
		fmt.Printf("\033[38;5;245m")
		defer fmt.Printf("\033[0m")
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

		if err := RunGitCmd(repoPath, "init"); err != nil {
			return fmt.Errorf("failed to run git cmd: %w", err)
		}
		fmt.Println("\nAdd a remote repository with:\n\n\tdstask git remote add origin <repo>")
		fmt.Println() // must be a separate call else compiler complains of redundant \n
	}

	return nil
}

// Sync performs a git pull, and then a git push. Conflicting task changes are
// merged automatically. If that fails, the merge is aborted and the user will
// need to resolve the conflict manually.
func Sync(repoPath string) error {
	// Task files are small and similar, so rename detection can take a removed
	// and an added task for one renamed file and mix them up. Without it, tasks
	// moved to another status are matched by UUID before the merge is committed.
	// The default strategy ignores no-renames in older versions of git.
	pullErr := RunGitCmd(
		repoPath, "pull", "--ff", "--no-rebase", "--no-edit", "--no-commit",
		"-s", "recursive", "-X", "no-renames",
	)

	// no merge in progress means a fast-forward, or that the pull failed
	if _, err := gitOutput(repoPath, "rev-parse", "-q", "--verify", "MERGE_HEAD"); err != nil {
		if pullErr != nil {
			return pullErr
		}

		return RunGitCmd(repoPath, "push")
	}

	if err := ResolveConflicts(repoPath); err != nil {
		if abortErr := RunGitCmd(repoPath, "merge", "--abort"); abortErr != nil {
			return fmt.Errorf("failed to abort merge after %w: %w", err, abortErr)
		}

		return fmt.Errorf(
			"could not merge automatically, merge aborted. "+
				"Resolve manually with dstask git pull: %w",
			err,
		)
	}

	return RunGitCmd(repoPath, "push")
}
