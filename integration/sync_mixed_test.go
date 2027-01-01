package integration

import (
	"os"
	"os/exec"
	"path"
	"strings"
	"testing"

	"github.com/naggie/dstask"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// runOn runs a command against the open task with the given summary.
func runOn(t *testing.T, p program, summary string, args ...string) {
	t.Helper()

	run(t, p, append([]string{args[0], openTaskID(t, p, summary)}, args[1:]...)...)
}

// trackedTaskFiles returns the committed task files, which must match the
// working tree.
func trackedTaskFiles(t *testing.T, repo string) []string {
	t.Helper()

	out, err := exec.Command("git", "-C", repo, "status", "--porcelain").Output()
	require.NoError(t, err)
	assert.Empty(t, string(out))

	out, err = exec.Command("git", "-C", repo, "ls-files").Output()
	require.NoError(t, err)

	var files []string

	for _, f := range strings.Fields(string(out)) {
		if dstask.StrSliceContains(dstask.ALL_STATUSES, path.Dir(f)) {
			files = append(files, f)
		}
	}

	return files
}

func assertAllMarkdown(t *testing.T, repo string, n int) {
	t.Helper()

	files := trackedTaskFiles(t, repo)
	assert.Len(t, files, n)

	for _, f := range files {
		assert.Equal(t, ".md", path.Ext(f), f)
	}

	marker, err := os.ReadFile(path.Join(repo, ".dstask-version"))
	require.NoError(t, err)
	assert.Equal(t, "2", strings.TrimSpace(string(marker)))
}

func TestSyncFreshRepository(t *testing.T) {
	for _, ext := range []string{".yml", ".md"} {
		t.Run(ext, func(t *testing.T) {
			source, runSource, sourceGit := migrationRepo(t)
			runSource("add", "existing")
			if ext == ".md" {
				runSource("migrate")
			}
			remote := t.TempDir()
			git(t, "init", "-q", "--bare", remote)
			git(t, "-C", source, "push", "-q", remote, "HEAD")
			branch := sourceGit("branch", "--show-current")

			repo, runFresh, freshGit := migrationRepo(t)
			freshGit("remote", "add", "origin", remote)
			freshGit("config", "branch."+branch+".remote", "origin")
			freshGit("config", "branch."+branch+".merge", "refs/heads/"+branch)
			runFresh("sync")
			require.Equal(t, sourceGit("rev-parse", "HEAD"), freshGit("rev-parse", "HEAD"))
			require.Contains(t, tasksBySummary(t, runFresh("show-open")), "existing")
			runFresh("add", "local")
			if ext == ".md" {
				assertAllMarkdown(t, repo, 2)
			} else {
				require.NoFileExists(t, path.Join(repo, ".dstask-version"))
				files := trackedTaskFiles(t, repo)
				require.Len(t, files, 2)
				for _, f := range files {
					require.Equal(t, ext, path.Ext(f))
				}
			}
		})
	}
}

func TestSyncIndependentMigrations(t *testing.T) {
	repoA, repoB, a, b := syncedPair(t, "shared", "untouched")
	runOn(t, a, "shared", "modify", "P1")
	runOn(t, b, "shared", "note", "from B")

	// Disconnect both machines for the cutover, keeping their tracking branches.
	t.Setenv("DSTASK_TEST_DATE", "2027-08-01")
	for _, repo := range []string{repoA, repoB} {
		git(t, "-C", repo, "config", "--rename-section", "remote.origin", "offline.origin")
		run(t, testCmd(repo), "next")
		assertAllMarkdown(t, repo, 2)
		git(t, "-C", repo, "config", "--rename-section", "offline.origin", "remote.origin")
	}
	run(t, a, "sync")
	out := string(run(t, b, "sync"))
	require.Contains(t, out, "Merged changes to task: shared")
	// merging tasks one by one is too slow for those that are identical
	require.NotContains(t, out, "Merged changes to task: untouched")
	run(t, a, "sync")

	for _, repo := range []string{repoA, repoB} {
		assertAllMarkdown(t, repo, 2)
		task := tasksBySummary(t, run(t, testCmd(repo), "show-open"))["shared"]
		require.Equal(t, "P1", task.Priority)
		require.Equal(t, "from B", task.Notes)
	}
}

func TestSyncWarnsOnDeletedMarker(t *testing.T) {
	repoA, repoB, a, b := syncedPair(t, "archived")
	runOn(t, a, "archived", "done")
	run(t, a, "migrate")
	run(t, a, "sync")
	run(t, b, "sync")
	git(t, "-C", repoA, "rm", ".dstask-version")
	git(t, "-C", repoA, "commit", "-qm", "lost marker")
	git(t, "-C", repoA, "push", "-q")

	_, stderr := runWithDiagnostics(t, repoB, "sync")
	require.Contains(t, stderr, "Markdown tasks found without .dstask-version")
	require.NoFileExists(t, path.Join(repoB, ".dstask-version"))
	require.Contains(t, tasksBySummary(t, run(t, b, "show-resolved")), "archived")
}

func TestSyncUnsupportedVersion(t *testing.T) {
	for _, scenario := range []string{"fast-forward", "merge", "conflicting markers", "local"} {
		t.Run(scenario, func(t *testing.T) {
			repoA, repoB, _, b := syncedPair(t, "original")
			switch scenario {
			case "merge":
				runOn(t, b, "original", "note", "offline")
			case "conflicting markers":
				run(t, b, "migrate")
			}
			future := repoA
			if scenario == "local" {
				future = repoB
			}
			require.NoError(
				t,
				os.WriteFile(path.Join(future, ".dstask-version"), []byte("3\n"), 0o600),
			)
			git(t, "-C", future, "add", ".dstask-version")
			git(t, "-C", future, "commit", "-qm", "future version")
			if future == repoA {
				git(t, "-C", repoA, "push", "-q")
			}
			head := func(repo string) string {
				out, err := exec.Command("git", "-C", repo, "rev-parse", "HEAD").Output()
				require.NoError(t, err)
				return strings.TrimSpace(string(out))
			}
			expected := head(repoB)
			if scenario == "fast-forward" {
				expected = head(repoA)
			}

			_, exit, ok := b("sync")
			require.False(t, ok)
			if scenario == "conflicting markers" {
				require.Contains(t, string(exit.Stderr), "conflicting database versions")
			} else {
				require.Contains(t, string(exit.Stderr), "upgrade dstask")
			}
			require.Equal(t, expected, head(repoB))
			require.NoFileExists(t, path.Join(repoB, ".git", "MERGE_HEAD"))
			require.Len(t, trackedTaskFiles(t, repoB), 1)
			remote, err := exec.Command("git", "-C", repoB, "ls-remote", "origin", "HEAD").Output()
			require.NoError(t, err)
			require.Equal(t, head(repoA), strings.Fields(string(remote))[0])
		})
	}
}

func TestSyncDoesNotPairTasksByContent(t *testing.T) {
	notes := strings.TrimSpace(strings.Repeat("shared text\n", 30))
	repoA, _, a, b := syncedPair(t, "original")
	runOn(t, a, "original", "note", notes)
	run(t, a, "sync")
	run(t, b, "sync")
	runOn(t, a, "original", "remove")
	run(t, a, "add", "copy")
	runOn(t, a, "copy", "note", notes)
	runOn(t, b, "original", "note", "offline")
	run(t, a, "sync")
	run(t, b, "sync")
	run(t, a, "sync")

	tasks := tasksBySummary(t, run(t, a, "show-open"))
	require.Len(t, trackedTaskFiles(t, repoA), 2)
	require.Contains(t, tasks["original"].Notes, "offline")
	require.Equal(t, notes, tasks["copy"].Notes)
}

func TestSyncRefusesLossyConversion(t *testing.T) {
	_, repoB, a, b := syncedPair(t, "shared")
	run(t, a, "migrate")
	run(t, a, "sync")
	p := path.Join(repoB, trackedTaskFiles(t, repoB)[0])
	data, err := os.ReadFile(p)
	require.NoError(t, err)
	// Match the checkout's line endings so git merge --abort restores the
	// exact bytes even when core.autocrlf is enabled.
	lineEnding := "\n"
	if strings.HasSuffix(string(data), "\r\n") {
		lineEnding = "\r\n"
	}
	data = append(data, "custom: keep"+lineEnding...)
	require.NoError(t, os.WriteFile(p, data, 0o600))
	git(t, "-C", repoB, "commit", "-qam", "local metadata")

	_, exit, ok := b("sync")
	require.False(t, ok)
	require.Contains(t, string(exit.Stderr), "custom")
	got, err := os.ReadFile(p)
	require.NoError(t, err)
	require.Equal(t, data, got)
	require.NoFileExists(t, path.Join(repoB, ".dstask-version"))
}

// A machine that has not seen the migration keeps writing YAML. Its edits
// must be merged by UUID into the Markdown tasks, and moving a task to
// Markdown must not count as an edit.
func TestSyncMergesLegacyEditsIntoMigratedRepo(t *testing.T) {
	repoA, repoB, a, b := syncedPair(
		t, "edited", "removedA", "removedB", "status", "both", "untouched",
	)

	run(t, a, "migrate")
	runOn(t, a, "both", "modify", "P1")
	runOn(t, a, "removedA", "remove")
	run(t, a, "sync")

	// B has no marker, so it writes YAML like an older client
	runOn(t, b, "edited", "note", "from B")
	runOn(t, b, "removedA", "note", "kept")
	runOn(t, b, "removedB", "remove")
	runOn(t, b, "status", "done")
	runOn(t, b, "both", "modify", "project:work")
	run(t, b, "add", "newB")
	run(t, b, "sync")
	run(t, a, "sync")

	for _, p := range []program{a, b} {
		open := tasksBySummary(t, run(t, p, "show-open"))
		require.Len(t, open, 5)

		assert.Equal(t, "from B", open["edited"].Notes)
		// an edit wins over a deletion
		assert.Equal(t, "kept", open["removedA"].Notes)
		assert.Equal(t, "P1", open["both"].Priority)
		assert.Equal(t, "work", open["both"].Project)
		assert.Empty(t, open["both"].Notes)
		assert.Contains(t, open, "untouched")
		assert.Contains(t, open, "newB")
		// a deletion wins over a migration
		assert.NotContains(t, open, "removedB")

		resolved := tasksBySummary(t, run(t, p, "show-resolved"))
		require.Contains(t, resolved, "status")
		assert.Equal(t, dstask.STATUS_RESOLVED, resolved["status"].Status)
		assert.Empty(t, resolved["status"].Notes)
	}

	for _, repo := range []string{repoA, repoB} {
		assertAllMarkdown(t, repo, 6)
	}
}

func TestSyncMergesCopiesCommittedByOlderClient(t *testing.T) {
	for _, scenario := range []string{"fast-forward", "local edit", "local move"} {
		t.Run(scenario, func(t *testing.T) {
			repoA, repoB, a, b := syncedPair(t, "task", "other")
			run(t, a, "migrate")
			runOn(t, a, "task", "modify", "P1")
			run(t, a, "sync")

			// Reproduce 1.4.0 resolving the modify/delete conflict by
			// keeping the edited YAML alongside the new Markdown.
			runOn(t, b, "task", "note", "from B")
			out, err := exec.Command("git", "-C", repoB, "pull", "-q", "--no-rebase",
				"--no-edit", "-s", "recursive", "-X", "no-renames").CombinedOutput()
			require.Error(t, err, string(out))
			git(t, "-C", repoB, "add", "-A")
			git(t, "-C", repoB, "commit", "-q", "--no-edit")
			git(t, "-C", repoB, "push", "-q")
			require.Len(t, trackedTaskFiles(t, repoB), 3)

			out, warning := runWithDiagnostics(t, repoB, "next")
			require.Contains(t, warning, "dstask sync")
			open := tasksBySummary(t, out)
			require.Len(t, open, 2)
			require.Equal(t, "P1", open["task"].Priority)
			require.Empty(t, open["task"].Notes)
			_, exit, ok := b("modify", openTaskID(t, b, "task"), "P0")
			require.False(t, ok)
			require.Contains(t, string(exit.Stderr), "dstask sync")
			require.Len(t, trackedTaskFiles(t, repoB), 3)

			switch scenario {
			case "local edit":
				runOn(t, a, "task", "modify", "project:work")
			case "local move":
				runOn(t, a, "task", "start")
			}
			run(t, a, "sync")
			git(t, "-C", repoB, "pull", "--ff-only")
			for _, repo := range []string{repoA, repoB} {
				assertAllMarkdown(t, repo, 2)
				task := tasksBySummary(t, run(t, testCmd(repo), "show-open"))["task"]
				require.Equal(t, "P1", task.Priority)
				require.Equal(t, "from B", task.Notes)
				if scenario == "local edit" {
					require.Equal(t, "work", task.Project)
				}
				if scenario == "local move" {
					require.Equal(t, dstask.STATUS_ACTIVE, task.Status)
				}
			}
		})
	}
}

func TestSyncMixedCopiesAcrossStatuses(t *testing.T) {
	repo, offline, a, b := syncedPair(t, "finished", "started")
	run(t, a, "migrate")
	runOn(t, a, "finished", "done")

	runOn(t, b, "finished", "note", "offline")
	runOn(t, b, "started", "note", "offline")
	runOn(t, b, "started", "start")
	for _, p := range trackedTaskFiles(t, offline) {
		data, err := os.ReadFile(path.Join(offline, p))
		require.NoError(t, err)
		require.NoError(t, os.MkdirAll(path.Join(repo, path.Dir(p)), 0o700))
		require.NoError(t, os.WriteFile(path.Join(repo, p), data, 0o600))
	}
	git(t, "-C", repo, "add", ".")
	git(t, "-C", repo, "commit", "-qm", "legacy edits")

	out, warning := runWithDiagnostics(t, repo, "show-open")
	require.Contains(t, warning, "dstask sync")
	open := tasksBySummary(t, out)
	require.NotContains(t, open, "finished")
	require.Equal(t, dstask.STATUS_PENDING, open["started"].Status)

	run(t, a, "sync")
	assertAllMarkdown(t, repo, 2)
	started := tasksBySummary(t, run(t, a, "show-open"))["started"]
	require.Equal(t, dstask.STATUS_ACTIVE, started.Status)
	require.Equal(t, "offline", started.Notes)
	finished := tasksBySummary(t, run(t, a, "show-resolved"))["finished"]
	require.Equal(t, "offline", finished.Notes)
}

func TestSyncMixedCopiesWithoutMigrationBase(t *testing.T) {
	repo, _, a, _ := syncedPair(t, "seed")
	run(t, a, "migrate")
	run(t, a, "add", "manual", "P1")
	original := tasksBySummary(t, run(t, a, "show-open"))["manual"]
	legacy := path.Join("active", original.UUID+".yml")
	require.NoError(t, os.MkdirAll(path.Join(repo, "active"), 0o700))
	require.NoError(t, os.WriteFile(path.Join(repo, legacy),
		[]byte("summary: manual\npriority: P3\nnotes: offline\n"), 0o600))
	git(t, "-C", repo, "add", legacy)
	git(t, "-C", repo, "commit", "-qm", "independent YAML copy")

	out, warning := runWithDiagnostics(t, repo, "show-open")
	require.Contains(t, warning, "dstask sync")
	require.Equal(t, original, tasksBySummary(t, out)["manual"])
	run(t, a, "add", "unrelated")
	run(t, a, "sync")
	assertAllMarkdown(t, repo, 3)
	merged := tasksBySummary(t, run(t, a, "show-open"))["manual"]
	require.Equal(t, original.Priority, merged.Priority)
	require.Contains(t, merged.Notes, "offline")
	require.Contains(t, merged.Notes, "sync conflict: priority was P3")
}

// Repositories that never opted in must keep working with duplicates left
// behind by older versions. Only migration refuses them.
func TestYAMLDuplicatesKeepWorking(t *testing.T) {
	repoA, repoB, a, b := syncedPair(t, "dup")
	name := path.Base(trackedTaskFiles(t, repoA)[0])
	require.NoError(t, os.MkdirAll(path.Join(repoA, "paused"), 0o700))
	require.NoError(t, os.WriteFile(path.Join(repoA, "paused", name),
		[]byte("summary: stale\npriority: P2\n"), 0o600))
	git(t, "-C", repoA, "add", ".")
	git(t, "-C", repoA, "commit", "-qm", "duplicate")

	run(t, a, "add", "new")
	run(t, a, "sync")
	run(t, b, "sync")
	for _, p := range []program{a, b} {
		open := tasksBySummary(t, run(t, p, "show-open"))
		require.Len(t, open, 2)
		require.Contains(t, open, "dup")
	}
	require.Len(t, trackedTaskFiles(t, repoB), 3)

	_, exit, ok := a("migrate")
	require.False(t, ok)
	require.Contains(t, string(exit.Stderr), "duplicate task files")

	// each side removes the stale copy when it saves its edit
	runOn(t, a, "dup", "modify", "P1")
	runOn(t, b, "dup", "note", "from B")
	run(t, a, "sync")
	run(t, b, "sync")
	run(t, a, "sync")
	for _, repo := range []string{repoA, repoB} {
		require.Len(t, trackedTaskFiles(t, repo), 2)
		task := tasksBySummary(t, run(t, testCmd(repo), "show-open"))["dup"]
		require.Equal(t, "P1", task.Priority)
		require.Equal(t, "from B", task.Notes)
	}

	run(t, a, "migrate")
	assertAllMarkdown(t, repoA, 2)
}

func TestSyncLeavesUnrelatedEditsUnstaged(t *testing.T) {
	repo, _, a, b := syncedPair(t, "shared", "local")
	runOn(t, a, "shared", "modify", "P1")
	runOn(t, b, "shared", "note", "remote")
	run(t, b, "sync")

	local := tasksBySummary(t, run(t, a, "show-open"))["local"]
	p := path.Join("pending", local.UUID+".yml")
	data, err := os.ReadFile(path.Join(repo, p))
	require.NoError(t, err)
	edit := append(data, []byte("# work in progress\n")...)
	require.NoError(t, os.WriteFile(path.Join(repo, p), edit, 0o600))
	require.NoError(t, os.WriteFile(path.Join(repo, "draft"), []byte("private"), 0o600))

	run(t, a, "sync")
	shared := tasksBySummary(t, run(t, a, "show-open"))["shared"]
	require.Equal(t, "P1", shared.Priority)
	require.Equal(t, "remote", shared.Notes)
	status, err := exec.Command("git", "-C", repo, "status", "--porcelain").Output()
	require.NoError(t, err)
	require.Equal(t, " M "+p+"\n?? draft\n", string(status))
	got, err := os.ReadFile(path.Join(repo, p))
	require.NoError(t, err)
	require.Equal(t, edit, got)
}

func TestSyncLeavesAlternateCopyUntouched(t *testing.T) {
	repo, _, a, b := syncedPair(t, "shared")
	runOn(t, a, "shared", "modify", "P1")
	runOn(t, b, "shared", "note", "remote")
	run(t, b, "sync")
	task := tasksBySummary(t, run(t, a, "show-open"))["shared"]
	p := path.Join(repo, "pending", task.UUID+".md")
	draft := []byte("---\nsummary: draft\n---\nprivate")
	require.NoError(t, os.WriteFile(p, draft, 0o600))
	_, exit, ok := a("sync")
	require.False(t, ok)
	require.Contains(t, string(exit.Stderr), "uncommitted change")
	got, err := os.ReadFile(p)
	require.NoError(t, err)
	require.Equal(t, draft, got)
}

func TestSyncMigratesIncomingYAMLAfterFastForward(t *testing.T) {
	repoA, repoB, a, b := syncedPair(t, "original")
	run(t, a, "migrate")
	run(t, a, "sync")
	git(t, "-C", repoB, "pull", "--ff-only")
	legacy := "pending/6f3117ce-2173-45ef-adf2-9b5d8b20946c.yml"
	require.NoError(t, os.WriteFile(path.Join(repoB, legacy),
		[]byte("summary: offline\npriority: P2\nnotes: from old client\n"), 0o600))
	git(t, "-C", repoB, "add", legacy)
	git(t, "-C", repoB, "commit", "-m", "new task from old client")
	git(t, "-C", repoB, "push")

	require.NoError(t, os.WriteFile(path.Join(repoA, "draft"), []byte("private"), 0o600))
	_, exit, ok := a("sync")
	require.False(t, ok)
	require.Contains(t, string(exit.Stderr), "clean repository")
	require.FileExists(t, path.Join(repoA, legacy))
	require.NoError(t, os.Remove(path.Join(repoA, "draft")))
	run(t, a, "sync")
	// A plain pull proves the conversion was pushed, not performed by B.
	git(t, "-C", repoB, "pull", "--ff-only")
	assertAllMarkdown(t, repoA, 2)
	assertAllMarkdown(t, repoB, 2)
	require.Equal(t, "from old client", tasksBySummary(t, run(t, b, "show-open"))["offline"].Notes)
}
