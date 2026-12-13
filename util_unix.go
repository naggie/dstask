//go:build !windows

package dstask

import (
	"errors"
	"os"

	"golang.org/x/sys/unix"
)

func GetTermSize() (int, int, error) {
	if FAKE_PTY {
		return 80, 24, nil
	}

	ws, err := unix.IoctlGetWinsize(int(os.Stdout.Fd()), unix.TIOCGWINSZ)
	if err != nil {
		return 0, 0, errors.New("not a TTY")
	}

	return int(ws.Col), int(ws.Row), nil
}
