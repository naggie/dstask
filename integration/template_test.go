package integration

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestInvalidTemplateID(t *testing.T) {
	repo, cleanup := makeDstaskRepo(t)
	defer cleanup()

	program := testCmd(repo)

	for _, arg := range []string{
		"template:abc", "template:0", "template:-1", "template:",
		"template:00000000-0000-4000-8000-000000000001",
	} {
		for _, cmd := range []string{"add", "start"} {
			_, _, success := program(cmd, arg, "My", "Task")
			assert.False(t, success, "%s %s", cmd, arg)
		}
	}

	output, exiterr, success := program("next")
	assertProgramResult(t, output, exiterr, success)
	assert.Empty(t, unmarshalTaskArray(t, output), "no task should be created")

	// a partly typed template must not break completion
	output, exiterr, success = program("_completions", "dstask", "add", "template:")
	assertProgramResult(t, output, exiterr, success)

	// arguments of git are not for dstask to validate
	output, exiterr, success = program("add", "one")
	assertProgramResult(t, output, exiterr, success)

	output, exiterr, success = program("git", "log", "--grep", "template:abc")
	assertProgramResult(t, output, exiterr, success)
}

func TestAddTemplateByUUID(t *testing.T) {
	first, cleanup := makeDstaskRepo(t)
	defer cleanup()
	second, cleanup := makeDstaskRepo(t)
	defer cleanup()

	// Each machine has assigned ID 1 to a different template.
	output, exiterr, success := testCmd(first)("template", "Release", "+work")
	assertProgramResult(t, output, exiterr, success)
	output, exiterr, success = testCmd(second)("template", "Other")
	assertProgramResult(t, output, exiterr, success)

	output, exiterr, success = testCmd(first)("show-templates")
	assertProgramResult(t, output, exiterr, success)
	templates := unmarshalTaskArray(t, output)
	require.Len(t, templates, 1)
	uuid := templates[0].UUID

	// Sync the template without the first machine's local ID cache.
	file := filepath.Join("template", uuid+".yml")
	data, err := os.ReadFile(filepath.Join(first, file))
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(filepath.Join(second, file), data, 0o600))

	for i, repo := range []string{first, second} {
		program := testCmd(repo)
		output, exiterr, success = program("show-templates", "+work")
		assertProgramResult(t, output, exiterr, success)
		local := unmarshalTaskArray(t, output)
		require.Len(t, local, 1)
		require.Equal(t, i+1, local[0].ID)
		require.Equal(t, uuid, local[0].UUID)

		output, exiterr, success = program("add", "template:"+uuid)
		assertProgramResult(t, output, exiterr, success)
		output, exiterr, success = program("next")
		assertProgramResult(t, output, exiterr, success)
		tasks := unmarshalTaskArray(t, output)
		require.Len(t, tasks, 1)
		assert.Equal(t, "Release", tasks[0].Summary)
		assert.Contains(t, tasks[0].Tags, "work")
		assert.NotEqual(t, uuid, tasks[0].UUID)
	}
}

func TestAddTemplateWithMixedCaseUUID(t *testing.T) {
	repo, cleanup := makeDstaskRepo(t)
	defer cleanup()
	program := testCmd(repo)

	const uuid = "aBcDeF01-0000-4000-8000-000000000001"
	dir := filepath.Join(repo, "template")
	require.NoError(t, os.MkdirAll(dir, 0o700))
	data := []byte("summary: Release\npriority: P2\ncreated: 2026-01-01T00:00:00Z\n")
	require.NoError(t, os.WriteFile(filepath.Join(dir, uuid+".yml"), data, 0o600))

	output, exiterr, success := program("show-templates")
	assertProgramResult(t, output, exiterr, success)
	templates := unmarshalTaskArray(t, output)
	require.Len(t, templates, 1)
	require.Equal(t, uuid, templates[0].UUID)

	output, exiterr, success = program("add", "template:"+templates[0].UUID)
	assertProgramResult(t, output, exiterr, success)
	output, exiterr, success = program("next")
	assertProgramResult(t, output, exiterr, success)
	tasks := unmarshalTaskArray(t, output)
	require.Len(t, tasks, 1)
	assert.Equal(t, "Release", tasks[0].Summary)
}
