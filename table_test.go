package dstask

import (
	"bytes"
	"fmt"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestAnsiStyle(t *testing.T) {
	assert.Equal(t, "\033[0m", ansiStyle(0, 0, 0))
	assert.Equal(t, "\033[4m", ansiStyle(MODE_HEADER, 0, 0))
	assert.Equal(t, "\033[0;38;5;160m", ansiStyle(0, FG_PRIORITY_CRITICAL, 0))
	assert.Equal(t, "\033[0;48;5;236m", ansiStyle(0, 0, BG_PAUSED))
	assert.Equal(t, "\033[0;38;5;233;48;5;250m", ansiStyle(0, FG_ACTIVE, BG_ACTIVE))
}

func TestTableRenderUsesTerminalDefaults(t *testing.T) {
	table := NewTable(80, "ID", "Summary")
	table.AddRow([]string{"1", "plain task / note"}, RowStyle{})
	table.AddRow([]string{"2", "high task / note"}, RowStyle{Fg: FG_PRIORITY_HIGH})
	table.AddRow([]string{"3", "active task"}, RowStyle{Fg: FG_ACTIVE, Bg: BG_ACTIVE})

	var buf bytes.Buffer
	table.render(&buf)

	lines := strings.Split(strings.TrimSuffix(buf.String(), "\n"), "\n")
	assert.Len(t, lines, 4)

	// Header and default rows omit hardcoded 256-colour fg/bg codes.
	assert.True(t, strings.HasPrefix(lines[0], "\033[4m"))
	assert.NotContains(t, lines[0], "48;5;")
	assert.True(t, strings.HasPrefix(lines[1], "\033[0m"))
	assert.NotContains(t, lines[1], "48;5;")
	assert.Contains(t, lines[1], fmt.Sprintf("\033[38;5;%dm note  \033[39m", FG_NOTE))

	// Explicit foreground rows reset note markup back to the row foreground.
	assert.True(t, strings.HasPrefix(lines[2], fmt.Sprintf("\033[0;38;5;%dm", FG_PRIORITY_HIGH)))
	assert.NotContains(t, lines[2], "48;5;")
	assert.Contains(
		t,
		lines[2],
		fmt.Sprintf("\033[38;5;%dm note   \033[38;5;%dm", FG_NOTE, FG_PRIORITY_HIGH),
	)

	// Explicit foreground + background rows retain both codes.
	assert.True(
		t,
		strings.HasPrefix(lines[3], fmt.Sprintf("\033[0;38;5;%d;48;5;%dm", FG_ACTIVE, BG_ACTIVE)),
	)
}

func TestTaskAndProjectStyleDefaults(t *testing.T) {
	assert.Equal(
		t,
		RowStyle{},
		(&Task{Status: STATUS_PENDING, Priority: PRIORITY_NORMAL}).Style(),
	)
	assert.Equal(
		t,
		RowStyle{},
		(&Task{Status: STATUS_RESOLVED, Priority: PRIORITY_NORMAL}).Style(),
	)
	assert.Equal(
		t,
		RowStyle{Fg: FG_ACTIVE, Bg: BG_ACTIVE},
		(&Task{Status: STATUS_ACTIVE, Priority: PRIORITY_NORMAL}).Style(),
	)
	assert.Equal(
		t,
		RowStyle{Fg: FG_DEFAULT, Bg: BG_PAUSED},
		(&Task{Status: STATUS_PAUSED, Priority: PRIORITY_NORMAL}).Style(),
	)
	assert.Equal(
		t,
		RowStyle{Fg: FG_PRIORITY_CRITICAL},
		(&Task{Status: STATUS_PENDING, Priority: PRIORITY_CRITICAL}).Style(),
	)
	assert.Equal(
		t,
		RowStyle{Fg: FG_PRIORITY_HIGH},
		(&Task{Status: STATUS_PENDING, Priority: PRIORITY_HIGH}).Style(),
	)
	assert.Equal(
		t,
		RowStyle{Fg: FG_PRIORITY_LOW},
		(&Task{Status: STATUS_PENDING, Priority: PRIORITY_LOW}).Style(),
	)
	assert.Equal(t, RowStyle{}, (&Project{Priority: PRIORITY_NORMAL}).Style())
}
