package integration

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestInvalidTemplateID(t *testing.T) {
	repo, cleanup := makeDstaskRepo(t)
	defer cleanup()

	program := testCmd(repo)

	for _, arg := range []string{"template:abc", "template:0", "template:-1", "template:"} {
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
