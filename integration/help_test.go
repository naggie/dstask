package integration

import (
	"os/exec"
	"testing"

	"github.com/naggie/dstask"
	"gotest.tools/assert"
)

// Regression test for https://github.com/naggie/dstask/issues/83
func TestEveryCommandHasHelp(t *testing.T) {
	helpOutput := func(args ...string) string {
		t.Helper()

		// help is written to stderr and needs no repository
		output, err := exec.Command(binaryPath(), append([]string{"help"}, args...)...).
			CombinedOutput()
		assert.NilError(t, err)

		return string(output)
	}

	generic := helpOutput()

	for _, cmd := range dstask.ALL_CMDS {
		// _completions is internal; "help help" showing the generic help is correct
		if cmd == dstask.CMD_COMPLETIONS || cmd == dstask.CMD_HELP {
			continue
		}

		if helpOutput(cmd) == generic {
			t.Errorf("no dedicated help for %q", cmd)
		}
	}
}
