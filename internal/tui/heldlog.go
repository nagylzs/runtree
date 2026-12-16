package tui

import (
	"bytes"
	"fmt"
	"io"
	"sync"
)

// maxHeldLog is how much of the log is kept for the end
const maxHeldLog = 64 << 10

// heldLog keeps the end of the log while the screen is used
type heldLog struct {
	lock sync.Mutex
	buf  []byte
	cut  bool
}

func (l *heldLog) Write(p []byte) (int, error) {
	l.lock.Lock()
	defer l.lock.Unlock()
	l.buf = append(l.buf, p...)
	if len(l.buf) > 2*maxHeldLog {
		rest := l.buf[len(l.buf)-maxHeldLog:]
		rest = rest[bytes.IndexByte(rest, '\n')+1:] // whole lines
		l.buf, l.cut = append([]byte(nil), rest...), true
	}
	return len(p), nil
}

func (l *heldLog) print(w io.Writer) {
	l.lock.Lock()
	defer l.lock.Unlock()
	if l.cut {
		_, _ = fmt.Fprintln(w, "(the beginning of the log is missing, redirect stderr to a file to keep all of it)")
	}
	_, _ = w.Write(l.buf)
	l.buf = nil
}
