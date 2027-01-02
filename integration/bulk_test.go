package integration

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

type bulkTestProgram func(...string) ([]byte, *exec.ExitError, bool)

func bulkTestRunner(t *testing.T) (func(...string) string, bulkTestProgram) {
	t.Helper()
	repo, cleanup := makeDstaskRepo(t)
	t.Cleanup(cleanup)
	program := testCmd(repo)
	run := func(args ...string) string {
		t.Helper()
		out, exiterr, success := program(args...)
		assertProgramResult(t, out, exiterr, success)
		return strings.TrimSpace(string(out))
	}
	return run, program
}

func TestBulkCommandsUndoWholeAction(t *testing.T) {
	for _, tc := range []struct {
		name  string
		setup [][]string
		args  []string
	}{
		{name: "done", args: []string{"done", "1", "2"}},
		{name: "start", args: []string{"start", "1", "2"}},
		{name: "stop", setup: [][]string{{"start", "1"}, {"start", "2"}}, args: []string{"stop", "1", "2"}},
		{name: "modify", args: []string{"modify", "1", "2", "+updated"}},
		{name: "modify context", setup: [][]string{{"context", "+group"}}, args: []string{"modify", "+updated"}},
		{name: "remove", args: []string{"remove", "1", "2"}},
		{name: "template", args: []string{"template", "1", "2"}},
		{name: "note", args: []string{"note", "1", "2", "a note"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			run, _ := bulkTestRunner(t)

			run("add", "one", "+group")
			run("add", "two", "+group")
			run("add", "untouched")
			for _, args := range tc.setup {
				run(args...)
			}
			before := run("git", "rev-parse", "HEAD")
			tree := run("git", "rev-parse", "HEAD^{tree}")

			run(tc.args...)
			require.Equal(t, "1", run("git", "rev-list", "--count", before+"..HEAD"))
			message := run("git", "log", "-1", "--format=%B")
			require.Contains(t, message, "one")
			require.Contains(t, message, "two")
			require.NotContains(t, message, "untouched")

			run("undo")
			require.Equal(t, tree, run("git", "rev-parse", "HEAD^{tree}"))
		})
	}
}

func TestBulkCommandsDoNotCommitInvalidSelection(t *testing.T) {
	for _, cmd := range [][]string{
		{"done", "1", "999"},
		{"modify", "1", "999", "+updated"},
		{"start", "1", "999"},
		{"stop", "1", "999"},
		{"template", "1", "999"},
		{"note", "1", "999", "a note"},
	} {
		t.Run(cmd[0], func(t *testing.T) {
			run, program := bulkTestRunner(t)
			run("add", "one", "+group")
			if cmd[0] == "stop" {
				run("start", "1")
			}
			head := run("git", "rev-parse", "HEAD")
			_, _, success := program(cmd...)
			require.False(t, success)
			require.Equal(t, head, run("git", "rev-parse", "HEAD"))
			require.Empty(t, run("git", "status", "--porcelain"))
		})
	}
}

func TestBulkEditUndoWholeAction(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("shell editor fixture requires sh")
	}
	script := filepath.Join(t.TempDir(), "edit.sh")
	const editor = `#!/bin/sh
sed 's/^summary: /summary: updated /' "$1" > "$1.new" && mv "$1.new" "$1"
`
	require.NoError(t, os.WriteFile(script, []byte(editor), 0o700))
	t.Setenv("EDITOR", "sh "+script)
	run, _ := bulkTestRunner(t)
	run("add", "one")
	run("add", "two")
	before := run("git", "rev-parse", "HEAD")
	tree := run("git", "rev-parse", "HEAD^{tree}")
	run("edit", "1", "2")
	require.Equal(t, "1", run("git", "rev-list", "--count", before+"..HEAD"))
	out := run("show-open")
	require.Contains(t, out, "updated one")
	require.Contains(t, out, "updated two")
	run("undo")
	require.Equal(t, tree, run("git", "rev-parse", "HEAD^{tree}"))
}

func TestBulkCommitListsOnlyChangedTasks(t *testing.T) {
	run, _ := bulkTestRunner(t)
	run("add", "one", "+group")
	run("add", "two")
	before := run("git", "rev-parse", "HEAD")
	run("modify", "1", "2", "+group")
	require.Equal(t, "1", run("git", "rev-list", "--count", before+"..HEAD"))
	require.Equal(t, "Modified 2: two", run("git", "log", "-1", "--format=%B"))
	head := run("git", "rev-parse", "HEAD")
	run("modify", "1", "2", "+group")
	require.Equal(t, head, run("git", "rev-parse", "HEAD"))

	// A status move touches two paths but still counts as one task.
	run("start", "1")
	run("start", "1", "2")
	require.Equal(t, "Started 2: two", run("git", "log", "-1", "--format=%B"))
}

func TestBulkCommitWithRepeatedID(t *testing.T) {
	for _, tc := range []struct {
		args    []string
		message string
	}{
		{[]string{"note", "1", "1", "note"}, "Edit note 1: one"},
		{[]string{"remove", "1", "1"}, "Removed: 1: one"},
	} {
		t.Run(tc.args[0], func(t *testing.T) {
			run, program := bulkTestRunner(t)
			run("add", "one")
			before := run("git", "rev-parse", "HEAD")
			tree := run("git", "rev-parse", "HEAD^{tree}")
			run(tc.args...)
			require.Equal(t, "1", run("git", "rev-list", "--count", before+"..HEAD"))
			require.Equal(t, tc.message, run("git", "log", "-1", "--format=%B"))
			if tc.args[0] == "note" {
				out, exiterr, success := program("show-open")
				assertProgramResult(t, out, exiterr, success)
				require.Equal(t, "note\nnote", unmarshalTaskArray(t, out)[0].Notes)
			}
			run("undo")
			require.Equal(t, tree, run("git", "rev-parse", "HEAD^{tree}"))
		})
	}
}
