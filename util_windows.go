//go:build windows

package dstask

import (
	"errors"
	"os"

	"github.com/mattn/go-isatty"
	"golang.org/x/sys/windows"
)

func GetTermSize() (int, int, error) {
	if FAKE_PTY {
		return 80, 24, nil
	}

	fd := os.Stdout.Fd()

	// Fallback: if not a TTY, fail as before
	if !(isatty.IsTerminal(fd) || isatty.IsCygwinTerminal(fd)) {
		return 0, 0, errors.New("not a TTY")
	}

	var info windows.ConsoleScreenBufferInfo
	if err := windows.GetConsoleScreenBufferInfo(windows.Handle(fd), &info); err != nil {
		return 80, 24, nil
	}

	return int(info.Window.Right - info.Window.Left + 1), int(info.Window.Bottom - info.Window.Top + 1), nil
}
