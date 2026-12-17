package tui

import (
	"sync"
	"time"
)

// terminalCheckInterval is how often it is checked that the terminal still exists
const terminalCheckInterval = time.Second

// watchTerminal calls closed (once, from a goroutine) when the terminal tty is closed on its other end: the tmux session
// was killed, or the ssh connection is gone. stop ends the watching.
func watchTerminal(tty uintptr, interval time.Duration, closed func()) (stop func()) {
	// if it seems to be closed now, then the check does not work with this terminal
	if terminalClosed(tty) {
		return func() {}
	}
	done := make(chan struct{})
	go func() {
		t := time.NewTicker(interval)
		defer t.Stop()
		for {
			select {
			case <-done:
				return
			case <-t.C:
				if terminalClosed(tty) {
					closed()
					return
				}
			}
		}
	}()
	return sync.OnceFunc(func() { close(done) })
}
