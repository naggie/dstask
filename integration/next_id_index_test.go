package integration

import (
	"os"
	"path/filepath"
	"testing"

	"gotest.tools/assert"
)

func TestNextByIDIndex(t *testing.T) {
	repo, cleanup := makeDstaskRepo(t)
	defer cleanup()

	program := testCmd(repo)

	output, exiterr, success := program("add", "one")
	assertProgramResult(t, output, exiterr, success)

	output, exiterr, success = program("add", "two", "+two")
	assertProgramResult(t, output, exiterr, success)

	output, exiterr, success = program("1")
	assertProgramResult(t, output, exiterr, success)

	tasks := unmarshalTaskArray(t, output)
	assert.Equal(t, "one", tasks[0].Summary, "find task 1 by ID")
}

func TestNextByIDIndexOutsideContext(t *testing.T) {
	repo, cleanup := makeDstaskRepo(t)
	defer cleanup()

	program := testCmd(repo)

	output, exiterr, success := program("add", "one", "+one")
	assertProgramResult(t, output, exiterr, success)

	output, exiterr, success = program("add", "two", "+two")
	assertProgramResult(t, output, exiterr, success)

	output, exiterr, success = program("context", "+one")
	assertProgramResult(t, output, exiterr, success)

	output, exiterr, success = program("2")
	assertProgramResult(t, output, exiterr, success)

	tasks := unmarshalTaskArray(t, output)
	assert.Equal(
		t,
		"two",
		tasks[0].Summary,
		"find task 2 by ID (context ignored with ID based addressing)",
	)

	output, exiterr, success = program("next")
	assertProgramResult(t, output, exiterr, success)

	tasks = unmarshalTaskArray(t, output)
	assert.Equal(t, 1, tasks[0].ID, "1 is the only ID in our current context")
}

func TestIDsStayTheSameWhenATaskArrives(t *testing.T) {
	repo, cleanup := makeDstaskRepo(t)
	defer cleanup()

	program := testCmd(repo)

	output, exiterr, success := program("add", "one")
	assertProgramResult(t, output, exiterr, success)

	output, exiterr, success = program("add", "two")
	assertProgramResult(t, output, exiterr, success)

	// as if pulled from another machine; sorts before any random UUID
	pending := filepath.Join(repo, "pending")
	err := os.WriteFile(
		filepath.Join(pending, "00000000-0000-4000-8000-000000000001.yml"),
		[]byte("summary: synced\npriority: P2\ncreated: 2026-01-01T00:00:00Z\n"),
		0o600,
	)
	assert.NilError(t, err)

	output, exiterr, success = program("next")
	assertProgramResult(t, output, exiterr, success)

	ids := map[string]int{}
	for _, task := range unmarshalTaskArray(t, output) {
		ids[task.Summary] = task.ID
	}

	assert.DeepEqual(t, map[string]int{"one": 1, "two": 2, "synced": 3}, ids)
}
