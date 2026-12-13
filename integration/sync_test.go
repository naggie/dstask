package integration

import (
	"os"
	"os/exec"
	"strconv"
	"strings"
	"testing"

	"github.com/naggie/dstask"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func git(t *testing.T, args ...string) {
	t.Helper()

	out, err := exec.Command("git", args...).CombinedOutput()
	require.NoError(t, err, string(out))
}

func openTaskID(
	t *testing.T,
	program func(args ...string) ([]byte, *exec.ExitError, bool),
	summary string,
) string {
	t.Helper()

	output, exiterr, success := program("show-open")
	assertProgramResult(t, output, exiterr, success)

	for _, task := range unmarshalTaskArray(t, output) {
		if task.Summary == summary {
			return strconv.Itoa(task.ID)
		}
	}

	t.Fatalf("no open task %q", summary)

	return ""
}

func tasksBySummary(t *testing.T, data []byte) map[string]dstask.Task {
	t.Helper()

	tasks := make(map[string]dstask.Task)
	for _, task := range unmarshalTaskArray(t, data) {
		tasks[task.Summary] = task
	}

	return tasks
}

func TestSyncMergesConflictingTaskChanges(t *testing.T) {
	repoA, cleanupA := makeDstaskRepo(t)
	defer cleanupA()

	remote, err := os.MkdirTemp("", "dstask-remote")
	require.NoError(t, err)
	defer os.RemoveAll(remote)

	repoB, err := os.MkdirTemp("", "dstask-b")
	require.NoError(t, err)
	defer os.RemoveAll(repoB)

	a := testCmd(repoA)
	b := testCmd(repoB)

	for _, s := range [][]string{
		{"notes"}, {"fields"}, {"clash"}, {"status"}, {"removed"}, {"resolvenote"},
		{"tags", "+x"},
	} {
		output, exiterr, success := a(append([]string{"add"}, s...)...)
		assertProgramResult(t, output, exiterr, success)
	}

	git(t, "init", "-q", "--bare", remote)
	git(t, "-C", repoA, "remote", "add", "origin", remote)
	git(t, "-C", repoA, "push", "-q", "-u", "origin", "HEAD")
	git(t, "clone", "-q", remote, repoB)

	// conflicting edits on each side, A pushes first
	steps := []struct {
		program func(args ...string) ([]byte, *exec.ExitError, bool)
		summary string
		args    []string
	}{
		{a, "notes", []string{"note", "from A"}},
		{a, "fields", []string{"modify", "P1", "+a"}},
		{a, "clash", []string{"modify", "P1"}},
		{a, "status", []string{"done"}},
		{a, "removed", []string{"remove"}},
		{a, "resolvenote", []string{"done"}},
		{a, "tags", []string{"modify", "-x"}},
		{b, "notes", []string{"note", "from B"}},
		{b, "fields", []string{"modify", "project:work", "+b"}},
		{b, "clash", []string{"modify", "P3"}},
		{b, "status", []string{"start"}},
		{b, "removed", []string{"note", "kept"}},
		{b, "resolvenote", []string{"note", "after done"}},
		{b, "tags", []string{"modify", "+y"}},
	}

	for _, s := range steps {
		id := openTaskID(t, s.program, s.summary)
		args := append([]string{s.args[0], id}, s.args[1:]...)
		output, exiterr, success := s.program(args...)
		assertProgramResult(t, output, exiterr, success)
	}

	output, exiterr, success := a("sync")
	assertProgramResult(t, output, exiterr, success)

	output, exiterr, success = b("sync")
	assertProgramResult(t, output, exiterr, success)

	output, exiterr, success = a("sync")
	assertProgramResult(t, output, exiterr, success)

	for _, program := range []func(args ...string) ([]byte, *exec.ExitError, bool){a, b} {
		output, exiterr, success = program("show-open")
		assertProgramResult(t, output, exiterr, success)

		open := tasksBySummary(t, output)
		require.Len(t, open, 5)

		assert.Equal(t, "<<<<<<< local\nfrom B\n=======\nfrom A\n>>>>>>> remote", open["notes"].Notes)

		assert.Equal(t, "P1", open["fields"].Priority)
		assert.Equal(t, "work", open["fields"].Project)
		assert.ElementsMatch(t, []string{"a", "b"}, open["fields"].Tags)
		assert.Empty(t, open["fields"].Notes)

		assert.Equal(t, "P3", open["clash"].Priority)
		assert.Equal(t, "sync conflict: priority was P1 on other side", open["clash"].Notes)

		// deletion loses to an edit
		assert.Equal(t, "kept", open["removed"].Notes)

		// removal on one side, addition on the other
		assert.Equal(t, []string{"y"}, open["tags"].Tags)

		output, exiterr, success = program("show-resolved")
		assertProgramResult(t, output, exiterr, success)

		resolved := tasksBySummary(t, output)
		require.Contains(t, resolved, "status")
		assert.Equal(t, dstask.STATUS_RESOLVED, resolved["status"].Status)
		require.Contains(t, resolved, "resolvenote")
		assert.Equal(t, "after done", resolved["resolvenote"].Notes)
	}

	// the merge was committed and nothing is left unmerged or duplicated
	out, err := exec.Command("git", "-C", repoB, "status", "--porcelain").Output()
	require.NoError(t, err)
	assert.Empty(t, string(out))

	out, err = exec.Command("git", "-C", repoB, "ls-files").Output()
	require.NoError(t, err)
	assert.Equal(t, 7, strings.Count(string(out), "\n"))
}

func TestSyncAbortsMergeOnNonTaskConflict(t *testing.T) {
	repoA, cleanupA := makeDstaskRepo(t)
	defer cleanupA()

	remote, err := os.MkdirTemp("", "dstask-remote")
	require.NoError(t, err)
	defer os.RemoveAll(remote)

	repoB, err := os.MkdirTemp("", "dstask-b")
	require.NoError(t, err)
	defer os.RemoveAll(repoB)

	a := testCmd(repoA)
	b := testCmd(repoB)

	output, exiterr, success := a("add", "task")
	assertProgramResult(t, output, exiterr, success)

	git(t, "init", "-q", "--bare", remote)
	git(t, "-C", repoA, "remote", "add", "origin", remote)
	git(t, "-C", repoA, "push", "-q", "-u", "origin", "HEAD")
	git(t, "clone", "-q", remote, repoB)

	for _, repo := range []string{repoA, repoB} {
		require.NoError(t, os.WriteFile(repo+"/README", []byte(repo), 0o600))
		git(t, "-C", repo, "add", "README")
		git(t, "-C", repo, "commit", "-q", "-m", "readme")
	}

	output, exiterr, success = a("sync")
	assertProgramResult(t, output, exiterr, success)

	_, exiterr, success = b("sync")
	require.False(t, success)
	assert.Contains(t, string(exiterr.Stderr), "conflicted file README is not a task")

	// merge aborted: no MERGE_HEAD, clean tree, local commit kept
	assert.Error(
		t,
		exec.Command("git", "-C", repoB, "rev-parse", "-q", "--verify", "MERGE_HEAD").Run(),
	)

	out, err := exec.Command("git", "-C", repoB, "status", "--porcelain").Output()
	require.NoError(t, err)
	assert.Empty(t, string(out))

	readme, err := os.ReadFile(repoB + "/README")
	require.NoError(t, err)
	assert.Equal(t, repoB, string(readme))
}
