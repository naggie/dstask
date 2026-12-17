package integration

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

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

func TestMigrateRejectsSymlinkMarker(t *testing.T) {
	repo, run, gitCmd := migrationRepo(t)
	run("add", "original")
	target := filepath.Join(t.TempDir(), "external")
	require.NoError(t, os.WriteFile(target, []byte("2"), 0o600))
	if err := os.Symlink(target, filepath.Join(repo, ".dstask-version")); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	gitCmd("add", ".dstask-version")
	gitCmd("commit", "-m", "symlink marker")
	_, exit, ok := testCmd(repo)("migrate")
	require.False(t, ok)
	require.Contains(t, string(exit.Stderr), "regular file")
	got, err := os.ReadFile(target)
	require.NoError(t, err)
	require.Equal(t, "2", string(got))
}

func TestMarkdownEditorRetry(t *testing.T) {
	repo, run, _ := migrationRepo(t)
	run("migrate")
	run("add", "original")
	editor := filepath.Join(t.TempDir(), "edit")
	require.NoError(t, os.WriteFile(editor, []byte(`#!/bin/sh
if grep -q 'my draft' "$1"; then
    sed 's/^invalid:/summary:/' "$1" > "$1.fixed"
    mv "$1.fixed" "$1"
else
    printf '%s\n' '---' 'invalid: corrected' 'priority: P2' '---' 'my draft' > "$1"
fi
`), 0o700))
	cmd := exec.Command(binaryPath(), "edit", "1")
	cmd.Env = append(os.Environ(), "DSTASK_GIT_REPO="+repo, "EDITOR=sh "+editor)
	cmd.Stdin = strings.NewReader("y\n")
	out, err := cmd.CombinedOutput()
	require.NoError(t, err, string(out))
	task := tasksBySummary(t, run("show-open"))["corrected"]
	require.Equal(t, "my draft\n", task.Notes)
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
			_, _, ok := testCmd(repo)("show-open")
			require.False(t, ok)
			require.FileExists(t, filepath.Join(repo, legacy))
			if tc.name == "equivalent" {
				run("migrate")
				require.NoFileExists(t, filepath.Join(repo, legacy))
				require.Contains(t, tasksBySummary(t, run("show-open")), "original")
			} else {
				_, _, ok = testCmd(repo)("migrate")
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
