//go:build !windows

package tui

import (
	"errors"

	"golang.org/x/sys/unix"
)

// terminalClosed tells if the other end of a terminal is closed (it hung up): this is permanent. It does not read the
// terminal.
func terminalClosed(tty uintptr) bool {
	// Linux always reports a hangup, macOS only when it is asked for (or the input)
	fds := []unix.PollFd{{Fd: int32(tty), Events: unix.POLLHUP}}
	if _, err := unix.Poll(fds, 0); err == nil && fds[0].Revents&unix.POLLHUP != 0 {
		return true
	}
	_, err := unix.IoctlGetWinsize(int(tty), unix.TIOCGWINSZ)
	return errors.Is(err, unix.EIO) || errors.Is(err, unix.ENXIO)
}
