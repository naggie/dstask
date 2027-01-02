package integration

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func migrationRepo(t *testing.T) (string, func(...string) []byte, func(...string) string) {
	t.Helper()
	repo, cleanup := makeDstaskRepo(t)
	t.Cleanup(cleanup)
	program := testCmd(repo)
	return repo, func(args ...string) []byte {
			t.Helper()
			out, exit, ok := program(args...)
			assertProgramResult(t, out, exit, ok)
			return out
		}, func(args ...string) string {
			t.Helper()
			out, err := exec.Command("git", append([]string{"-C", repo}, args...)...).
				CombinedOutput()
			require.NoError(t, err, string(out))
			return strings.TrimSpace(string(out))
		}
}

func TestNewRepositoryStartsWithMarkdown(t *testing.T) {
	repo := filepath.Join(t.TempDir(), "new")
	run(t, testCmd(repo), "add", "first")
	assertAllMarkdown(t, repo, 1)
	git(t, "-C", repo, "cat-file", "-e", "HEAD^:.dstask-version")
}

func TestScheduledLocalMigration(t *testing.T) {
	t.Setenv("DSTASK_TEST_DATE", "2027-07-31")
	repo, run, gitCmd := migrationRepo(t)
	run("add", "legacy")
	before := run("show-open")
	require.True(t, strings.HasSuffix(gitCmd("ls-files", "pending"), ".yml"))
	require.NoFileExists(t, filepath.Join(repo, ".dstask-version"))
	head := gitCmd("rev-parse", "HEAD")

	t.Setenv("DSTASK_TEST_DATE", "2027-08-01")
	require.JSONEq(t, string(before), string(run("show-open")))
	assertAllMarkdown(t, repo, 1)
	require.Equal(t, head, gitCmd("rev-parse", "HEAD^"))
	run("add", "after")
	assertAllMarkdown(t, repo, 2)
}

func TestScheduledMigrationSkipsGitCompletionAndUndo(t *testing.T) {
	t.Setenv("DSTASK_TEST_DATE", "2027-07-31")
	repo, run, gitCmd := migrationRepo(t)
	run("add", "original", "+incoming")
	before := gitCmd("rev-parse", "HEAD^{tree}")
	run("add", "undo this")
	head := gitCmd("rev-parse", "HEAD")

	t.Setenv("DSTASK_TEST_DATE", "2027-08-01")
	run("git", "status", "--porcelain")
	require.Equal(t, head, gitCmd("rev-parse", "HEAD"))
	out := run("_completions", "dstask", "add", "+inc")
	require.Contains(t, string(out), "+incoming")
	require.Equal(t, head, gitCmd("rev-parse", "HEAD"))

	run("undo")
	require.Equal(t, before, gitCmd("rev-parse", "HEAD^{tree}"))
	require.NoFileExists(t, filepath.Join(repo, ".dstask-version"))
	require.Contains(t, tasksBySummary(t, run("next")), "original")
	assertAllMarkdown(t, repo, 1)
}

func TestScheduledSyncMigration(t *testing.T) {
	t.Setenv("DSTASK_TEST_DATE", "2027-07-31")
	repo, clone, a, b := syncedPair(t, "shared")
	run(t, b, "add", "from clone")
	run(t, b, "sync")
	require.NoFileExists(t, filepath.Join(clone, ".dstask-version"))
	for _, p := range trackedTaskFiles(t, clone) {
		require.Equal(t, ".yml", filepath.Ext(p))
	}

	t.Setenv("DSTASK_TEST_DATE", "2027-08-01")
	run(t, a, "sync")
	assertAllMarkdown(t, repo, 2)

	// The migration must be a single commit on top of the incoming tasks.
	git(t, "-C", clone, "fetch", "origin")
	git(t, "-C", clone, "diff", "--exit-code", "HEAD", "@{u}^")
	git(t, "-C", clone, "pull", "--ff-only")
	assertAllMarkdown(t, clone, 2)
	require.Contains(t, tasksBySummary(t, run(t, b, "show-open")), "from clone")
}

func TestScheduledMigrationWithOfflineRemote(t *testing.T) {
	t.Setenv("DSTASK_TEST_DATE", "2027-07-31")
	repo, run, gitCmd := migrationRepo(t)
	gitCmd("remote", "add", "origin", filepath.Join(t.TempDir(), "offline"))
	run("add", "original")
	before := run("next")
	require.NoFileExists(t, filepath.Join(repo, ".dstask-version"))
	head := gitCmd("rev-parse", "HEAD")

	t.Setenv("DSTASK_TEST_DATE", "2027-08-01")
	_, _, ok := testCmd(repo)("sync")
	require.False(t, ok)
	require.Equal(t, head, gitCmd("rev-parse", "HEAD"))

	require.JSONEq(t, string(before), string(run("next")))
	assertAllMarkdown(t, repo, 1)
	require.Equal(t, head, gitCmd("rev-parse", "HEAD^"))
	run("add", "still offline")
	assertAllMarkdown(t, repo, 2)
}

func TestScheduledMigrationBlocked(t *testing.T) {
	for _, command := range []string{"next", "sync"} {
		for _, reason := range []string{"dirty", "unknown field"} {
			t.Run(command+"/"+reason, func(t *testing.T) {
				repo, run, gitCmd := migrationRepo(t)
				run("add", "legacy")
				if command == "sync" {
					remote := t.TempDir()
					git(t, "init", "-q", "--bare", remote)
					gitCmd("remote", "add", "origin", remote)
					gitCmd("push", "-u", "origin", "HEAD")
				}
				p := filepath.Join(repo, gitCmd("ls-files", "pending"))
				data, err := os.ReadFile(p)
				require.NoError(t, err)
				detail := "clean repository"
				if reason == "dirty" {
					data = append(data, "# manual edit\n"...)
				} else {
					data = append(data, "custom: keep\n"...)
					detail = "custom"
				}
				require.NoError(t, os.WriteFile(p, data, 0o600))
				if reason == "unknown field" {
					gitCmd("commit", "-am", "extra field")
				}
				head := gitCmd("rev-parse", "HEAD")
				status := gitCmd("status", "--porcelain")

				t.Setenv("DSTASK_TEST_DATE", "2027-08-02")
				out, warning := runWithDiagnostics(t, repo, command)
				require.Contains(t, warning, "Warning:")
				require.Contains(t, warning, detail)
				if command == "sync" {
					require.Equal(t, head, gitCmd("rev-parse", "@{u}"))
				} else {
					require.Contains(t, tasksBySummary(t, out), "legacy")
				}
				require.Equal(t, head, gitCmd("rev-parse", "HEAD"))
				require.Equal(t, status, gitCmd("status", "--porcelain"))
				require.NoFileExists(t, filepath.Join(repo, ".dstask-version"))
				got, err := os.ReadFile(p)
				require.NoError(t, err)
				require.Equal(t, data, got)

				_, exit, ok := testCmd(repo)("migrate")
				require.False(t, ok)
				require.Contains(t, string(exit.Stderr), detail)
			})
		}
	}
}

func TestMigrationRejectsSymlinks(t *testing.T) {
	for _, name := range []string{
		".dstask-version",
		"pending/47328210-3536-4d4e-b915-0f53a120e652.yml",
	} {
		t.Run(name, func(t *testing.T) {
			repo, run, gitCmd := migrationRepo(t)
			run("add", "original")
			target := filepath.Join(t.TempDir(), "external")
			require.NoError(t, os.WriteFile(target, []byte("2"), 0o600))
			if err := os.Symlink(target, filepath.Join(repo, name)); err != nil {
				t.Skipf("symlinks unavailable: %v", err)
			}
			gitCmd("add", name)
			gitCmd("commit", "-m", "symlink")
			_, exit, ok := testCmd(repo)("migrate")
			require.False(t, ok)
			require.Contains(t, string(exit.Stderr), "regular")
			got, err := os.ReadFile(target)
			require.NoError(t, err)
			require.Equal(t, "2", string(got))
		})
	}
}

func TestRemoveLegacyYAML(t *testing.T) {
	if time.Now().Before(time.Date(2028, time.February, 1, 0, 0, 0, 0, time.Local)) {
		t.Skip("keep YAML task compatibility until February 2028")
	}
	t.Fatal(`Remove legacy YAML task support:
- .yml discovery, encoding, decoding and format selection in codec.go, task.go and taskset.go
- scheduled and manual migration, the integration clock and the migrate command, help and completions
- YAML conversion and mixed-copy reconciliation in git.go and merge.go
- legacy fixtures, migration tests and rollout documentation, including this reminder
Keep YAML front matter and Markdown task support.`)
}

func TestMigrateRepository(t *testing.T) {
	repo, run, gitCmd := migrationRepo(t)
	gitCmd("config", "core.autocrlf", "true")
	run("add", "old")
	run("note", "1", "old\r\nnotes")
	run("done", "1")
	run("add", "current")
	run("note", "1", "# title\n\n---\nbody")
	before := unmarshalTaskArray(t, run("show-open"))
	require.Len(t, before, 1)
	require.Equal(t, 2, strings.Count(gitCmd("ls-files"), ".yml"))
	previous := gitCmd("rev-parse", "HEAD")
	run("migrate")
	require.Equal(t, previous, gitCmd("rev-parse", "HEAD^"))
	require.Equal(t, "2", gitCmd("show", "HEAD:.dstask-version"))
	require.NotContains(t, gitCmd("ls-files"), ".yml")
	require.Equal(t, 2, strings.Count(gitCmd("ls-files"), ".md"))
	require.Equal(t, before, unmarshalTaskArray(t, run("show-open")))
	require.Equal(t, "old\r\nnotes", tasksBySummary(t, run("show-resolved"))["old"].Notes)
	head := gitCmd("rev-parse", "HEAD")
	run("migrate")
	require.Equal(t, head, gitCmd("rev-parse", "HEAD"))
	run("start", "1")
	run("note", "1", "more")
	require.Equal(t, before[0].Notes+"\nmore", tasksBySummary(t, run("show-open"))["current"].Notes)
	run("add", "another")
	require.NotContains(t, gitCmd("ls-files"), ".yml")
	require.FileExists(t, filepath.Join(repo, "active", before[0].UUID+".md"))
	run("remove", "1")
	require.NoFileExists(t, filepath.Join(repo, "active", before[0].UUID+".md"))
	require.Empty(t, gitCmd("status", "--porcelain"))
}

func TestUndoMigration(t *testing.T) {
	repo, run, gitCmd := migrationRepo(t)
	run("add", "original")
	run("note", "1", "keep this")
	before := gitCmd("rev-parse", "HEAD^{tree}")
	run("migrate")
	assertAllMarkdown(t, repo, 1)
	run("undo")
	require.Equal(t, before, gitCmd("rev-parse", "HEAD^{tree}"))
	require.Empty(t, gitCmd("status", "--porcelain"))
	require.Equal(t, "keep this", tasksBySummary(t, run("show-open"))["original"].Notes)
	run("add", "after undo")
	require.Equal(t, 2, strings.Count(gitCmd("ls-files"), ".yml"))
}

func runWithDiagnostics(t *testing.T, repo string, args ...string) ([]byte, string) {
	t.Helper()
	cmd := exec.Command(binaryPath(), args...)
	cmd.Env = append(os.Environ(), "DSTASK_GIT_REPO="+repo)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	require.NoError(t, err, stderr.String())
	return out, stderr.String()
}

func TestMissingVersionMarker(t *testing.T) {
	repo, run, gitCmd := migrationRepo(t)
	run("add", "first")
	run("add", "second")
	_, stderr := runWithDiagnostics(t, repo, "show-open")
	require.NotContains(t, stderr, ".dstask-version")
	run("migrate")
	gitCmd("rm", ".dstask-version")
	gitCmd("commit", "-m", "lost marker")
	head := gitCmd("rev-parse", "HEAD")
	out, stderr := runWithDiagnostics(t, repo, "show-open")
	require.Len(t, unmarshalTaskArray(t, out), 2)
	require.Equal(t, 1, strings.Count(stderr, ".dstask-version"))
	require.Contains(t, stderr, "dstask migrate")
	require.Equal(t, head, gitCmd("rev-parse", "HEAD"))
	require.NoFileExists(t, filepath.Join(repo, ".dstask-version"))

	run("add", "new")
	require.Equal(t, 1, strings.Count(gitCmd("ls-files"), ".yml"))
	run("migrate")
	assertAllMarkdown(t, repo, 3)
	_, stderr = runWithDiagnostics(t, repo, "show-open")
	require.NotContains(t, stderr, ".dstask-version")
}

func TestMigrateRefusesUnsafeChanges(t *testing.T) {
	repo, run, gitCmd := migrationRepo(t)
	run("add", "original")
	fail := func(command string) {
		t.Helper()
		head := gitCmd("rev-parse", "HEAD")
		status := gitCmd("status", "--porcelain")
		_, exit, ok := testCmd(repo)(command)
		require.False(t, ok)
		require.NotNil(t, exit)
		require.Equal(t, head, gitCmd("rev-parse", "HEAD"))
		require.Equal(t, status, gitCmd("status", "--porcelain"))
	}
	require.NoError(t, os.WriteFile(filepath.Join(repo, "unrelated"), []byte("draft"), 0o600))
	fail("migrate")
	gitCmd("add", "unrelated")
	fail("migrate")
	gitCmd("commit", "-m", "unrelated")
	bad := filepath.Join(repo, "pending", "bca0bcab-b616-4a8e-83d0-aa7e5c09d323.yml")
	require.NoError(t, os.WriteFile(bad, []byte("notes: ["), 0o600))
	gitCmd("add", ".")
	gitCmd("commit", "-m", "malformed task")
	fail("migrate")
	require.NoFileExists(t, filepath.Join(repo, ".dstask-version"))
	require.NoError(t, os.WriteFile(bad, []byte("summary: fixed\n"), 0o600))
	gitCmd("commit", "-am", "fix task")
	run("migrate")
	require.NoError(t, os.WriteFile(filepath.Join(repo, ".dstask-version"), []byte("3\n"), 0o600))
	fail("show-open")
	fail("migrate")
}

func TestMigrateRejectedCommit(t *testing.T) {
	for _, empty := range []bool{false, true} {
		repo, run, gitCmd := migrationRepo(t)
		if !empty {
			run("add", "unchanged")
		}
		before := gitCmd("for-each-ref", "--format=%(objectname)", "refs/heads")
		hooks := t.TempDir()
		gitCmd("config", "core.hooksPath", hooks)
		hook := filepath.Join(hooks, "pre-commit")
		require.NoError(
			t,
			os.WriteFile(hook, []byte("#!/bin/sh\necho rejected >&2\nexit 1\n"), 0o700),
		)
		_, exit, ok := testCmd(repo)("migrate")
		require.False(t, ok)
		require.Contains(t, string(exit.Stderr), "rejected")
		require.NoFileExists(t, filepath.Join(repo, ".dstask-version"))
		require.Empty(t, gitCmd("status", "--porcelain"))
		require.Equal(t, before, gitCmd("for-each-ref", "--format=%(objectname)", "refs/heads"))
		require.NoError(t, os.Remove(hook))
		run("migrate")
	}
}

func TestMigrationOnlyRejectsUnknownYAMLOnConversion(t *testing.T) {
	repo, run, gitCmd := migrationRepo(t)
	run("add", "legacy")
	p := filepath.Join(repo, gitCmd("ls-files", "pending"))
	data, err := os.ReadFile(p)
	require.NoError(t, err)
	data = append(data, []byte("custom: keep\n")...)
	require.NoError(t, os.WriteFile(p, data, 0o600))
	gitCmd("commit", "-am", "custom field")
	_, exit, ok := testCmd(repo)("migrate")
	require.False(t, ok)
	require.Contains(t, string(exit.Stderr), "custom")
	require.Empty(t, gitCmd("status", "--porcelain"))
	run("note", "1", "ordinary edit")
	require.Equal(t, "ordinary edit", tasksBySummary(t, run("show-open"))["legacy"].Notes)
}

func TestMarkdownEditorRetry(t *testing.T) {
	editor := filepath.Join(t.TempDir(), "edit")
	require.NoError(t, os.WriteFile(editor, []byte(`#!/bin/sh
if grep -q 'my draft' "$1"; then
    sed '2s/.*/summary: corrected/' "$1" > "$1.fixed"
    mv "$1.fixed" "$1"
else
    printf '%s\n' '---' "$FIELD" 'priority: P2' '---' 'my draft' > "$1"
fi
`), 0o700))
	for _, tc := range []struct{ name, field string }{
		{"unknown field", "invalid: corrected"},
		{"missing summary", ""},
		{"empty summary", "summary:"},
		{"blank summary", `summary: "   "`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			repo, run, _ := migrationRepo(t)
			run("migrate")
			run("add", "original", "project:work", "+urgent", "due:2030-02-28")
			original := tasksBySummary(t, run("show-open"))["original"]

			cmd := exec.Command(binaryPath(), "edit", "1")
			cmd.Env = append(os.Environ(),
				"DSTASK_GIT_REPO="+repo, "EDITOR=sh "+editor, "FIELD="+tc.field,
			)
			cmd.Stdin = strings.NewReader("y\n")
			out, err := cmd.CombinedOutput()
			require.NoError(t, err, string(out))
			task := tasksBySummary(t, run("show-open"))["corrected"]
			require.Equal(t, "my draft\n", task.Notes)
			require.Equal(t, original.Created, task.Created)
			require.Empty(t, task.Project)
			require.Empty(t, task.Tags)
			require.True(t, task.Due.IsZero())
		})
	}
}

func TestMigrateLegacyCopies(t *testing.T) {
	repo, run, gitCmd := migrationRepo(t)
	run("add", "original")
	legacy := gitCmd("ls-files", "pending")
	data, err := os.ReadFile(filepath.Join(repo, legacy))
	require.NoError(t, err)
	run("migrate")
	md := strings.TrimSuffix(legacy, ".yml") + ".md"
	for _, tc := range []struct{ name, content string }{
		{"equivalent", string(data)},
		{"divergent", "summary: conflicting\n"},
		{"malformed", "notes: ["},
	} {
		t.Run(tc.name, func(t *testing.T) {
			require.NoError(t, os.WriteFile(filepath.Join(repo, legacy), []byte(tc.content), 0o600))
			gitCmd("add", legacy)
			gitCmd("commit", "-m", tc.name)
			out, warning := runWithDiagnostics(t, repo, "show-open")
			require.Contains(t, warning, "dstask sync")
			require.Contains(t, tasksBySummary(t, out), "original")
			require.FileExists(t, filepath.Join(repo, legacy))
			if tc.name == "equivalent" {
				run("migrate")
				require.NoFileExists(t, filepath.Join(repo, legacy))
				require.Contains(t, tasksBySummary(t, run("show-open")), "original")
			} else {
				_, _, ok := testCmd(repo)("migrate")
				require.False(t, ok)
				require.FileExists(t, filepath.Join(repo, legacy))
			}
			require.FileExists(t, filepath.Join(repo, md))
			require.Empty(t, gitCmd("status", "--porcelain"))
		})
	}
}

func TestMigrateRefusesDivergentCopiesAfterGitMerge(t *testing.T) {
	repo, run, gitCmd := migrationRepo(t)
	run("add", "original")
	legacy := gitCmd("ls-files", "pending")
	gitCmd("branch", "offline")
	run("migrate")
	run("note", "1", "Markdown edit")
	gitCmd("switch", "offline")
	run("modify", "1", "P1")
	gitCmd("switch", "-")
	// Simulate a merge committed by an older client that kept both paths.
	gitCmd("merge", "--no-commit", "-s", "ours", "offline")
	gitCmd("checkout", "offline", "--", legacy)
	gitCmd("commit", "-m", "keep both copies")
	head := gitCmd("rev-parse", "HEAD")
	_, exit, ok := testCmd(repo)("migrate")
	require.False(t, ok)
	diagnostic := filepath.ToSlash(string(exit.Stderr))
	require.Contains(t, diagnostic, legacy)
	require.Contains(t, diagnostic, strings.TrimSuffix(legacy, ".yml")+".md")
	require.Equal(t, head, gitCmd("rev-parse", "HEAD"))
	require.Empty(t, gitCmd("status", "--porcelain"))
}

func TestUnknownMarkdownMetadataRemainsVisibleAndProtected(t *testing.T) {
	repo, run, gitCmd := migrationRepo(t)
	run("migrate")
	run("add", "manual")
	p := filepath.Join(repo, gitCmd("ls-files", "pending"))
	data := []byte(
		"---\nsummary: manual\npriority: P1\naliases: [infra]\n---\n# Body\n---\nKeep me",
	)
	require.NoError(t, os.WriteFile(p, data, 0o600))
	gitCmd("commit", "-am", "add aliases")

	task := tasksBySummary(t, run("show-open"))["manual"]
	require.Equal(t, "P1", task.Priority)
	require.Equal(t, "# Body\n---\nKeep me", task.Notes)
	_, exit, ok := testCmd(repo)("note", "1", "change")
	require.False(t, ok)
	require.Contains(t, string(exit.Stderr), "aliases")
	// edit refuses before the editor opens, so nothing typed is lost
	opened := filepath.Join(t.TempDir(), "opened")
	t.Setenv("EDITOR", "touch "+opened)
	_, exit, ok = testCmd(repo)("edit", "1")
	require.False(t, ok)
	require.Contains(t, string(exit.Stderr), "aliases")
	require.NoFileExists(t, opened)
	got, err := os.ReadFile(p)
	require.NoError(t, err)
	require.Equal(t, data, got)
	require.Empty(t, gitCmd("status", "--porcelain"))
}

func TestMigrateReportsAllIncompatibleFiles(t *testing.T) {
	repo, run, gitCmd := migrationRepo(t)
	run("add", "valid")
	const first = "47328210-3536-4d4e-b915-0f53a120e652"
	const second = "cf3d9e76-d0a5-4340-b089-c9698f865e90"
	bad := map[string]string{
		filepath.Join("pending", first+".yml"):   "summary: first\ncustom: keep\n",
		filepath.Join("pending", first+".md"):    "---\nsummary: first\naliases: [keep]\n---\n",
		filepath.Join("resolved", second+".yml"): "summary: [",
	}
	require.NoError(t, os.MkdirAll(filepath.Join(repo, "resolved"), 0o700))
	for p, data := range bad {
		require.NoError(t, os.WriteFile(filepath.Join(repo, p), []byte(data), 0o600))
	}
	gitCmd("add", ".")
	gitCmd("commit", "-m", "incompatible files")
	head := gitCmd("rev-parse", "HEAD")

	_, exit, ok := testCmd(repo)("migrate")
	require.False(t, ok)
	for p := range bad {
		require.Contains(t, string(exit.Stderr), p)
	}
	require.Contains(t, string(exit.Stderr), "custom")
	require.Contains(t, string(exit.Stderr), "aliases")
	require.Equal(t, head, gitCmd("rev-parse", "HEAD"))
	require.Empty(t, gitCmd("status", "--porcelain"))
	require.NoFileExists(t, filepath.Join(repo, ".dstask-version"))

	require.NoError(t, os.Remove(filepath.Join(repo, "pending", first+".md")))
	for p := range bad {
		if filepath.Ext(p) == ".yml" {
			require.NoError(
				t,
				os.WriteFile(filepath.Join(repo, p), []byte("summary: fixed\n"), 0o600),
			)
		}
	}
	gitCmd("commit", "-am", "fix metadata")
	run("migrate")
	assertAllMarkdown(t, repo, 3)
}

func TestReadsAndEditsKeepIncomingYAML(t *testing.T) {
	repo, run, gitCmd := migrationRepo(t)
	run("add", "old", "+incoming")
	p := filepath.Join(repo, gitCmd("ls-files", "pending"))
	require.NoError(t, os.WriteFile(filepath.Join(repo, ".dstask-version"), []byte("2\n"), 0o600))
	gitCmd("add", ".dstask-version")
	gitCmd("commit", "-m", "Markdown repository with incoming YAML")
	head := gitCmd("rev-parse", "HEAD")

	out := run("_completions", "dstask", "add", "+inc")
	require.Contains(t, string(out), "+incoming")
	require.Contains(t, tasksBySummary(t, run("show-open")), "old")
	require.Equal(t, head, gitCmd("rev-parse", "HEAD"))
	require.Empty(t, gitCmd("status", "--porcelain"))

	run("note", "1", "legacy edit")
	run("add", "new")
	require.FileExists(t, p)
	require.Len(t, strings.Fields(gitCmd("ls-files", "pending/*.md")), 1)
	run("migrate")
	require.NoFileExists(t, p)
	assertAllMarkdown(t, repo, 2)
	require.Equal(t, "legacy edit", tasksBySummary(t, run("show-open"))["old"].Notes)
}

func TestMigrateEmptyRepository(t *testing.T) {
	_, run, gitCmd := migrationRepo(t)
	run("migrate")
	run("add", "first")
	require.True(t, strings.HasSuffix(gitCmd("ls-files", "pending"), ".md"))
}
