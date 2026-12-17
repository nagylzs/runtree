package vterm

import (
	"io"
	"log/slog"
	"sync"
)

// maxQueued is the most input that waits for a process that does not read it
const maxQueued = 16 << 20

// inputQueue holds the input and the size of the process until they are sent. The emulator writes its input (the keys,
// and the replies to the questions of the process) into a pipe while the terminal is locked, so it must always be read:
// sending it directly would stop the whole terminal, when the process does not read its input.
type inputQueue struct {
	lock    sync.Mutex
	changed *sync.Cond
	data    []byte
	size    *[2]int // a size that was not sent yet
	ended   bool
	dropped bool
}

func newInputQueue() *inputQueue {
	q := &inputQueue{}
	q.changed = sync.NewCond(&q.lock)
	return q
}

// readFrom reads the input from the emulator until it is closed
func (q *inputQueue) readFrom(r io.Reader) {
	buf := make([]byte, 4096)
	for {
		n, err := r.Read(buf)
		q.add(buf[:n])
		q.lock.Lock()
		q.ended = q.ended || err != nil
		q.changed.Signal()
		ended := q.ended
		q.lock.Unlock()
		if ended {
			return
		}
	}
}

// add queues input for the process
func (q *inputQueue) add(input []byte) {
	q.lock.Lock()
	defer q.lock.Unlock()
	if len(q.data)+len(input) <= maxQueued {
		q.data = append(q.data, input...)
	} else if !q.dropped {
		q.dropped = true
		slog.Warn("the process does not read its input, the rest of it is dropped")
	}
	q.changed.Signal()
}

// resize queues the size of the terminal, only the last one is sent
func (q *inputQueue) resize(w, h int) {
	q.lock.Lock()
	defer q.lock.Unlock()
	q.size = &[2]int{w, h}
	q.changed.Signal()
}

// sendTo sends the input and the sizes to the process, until the terminal is closed or the process is gone
func (q *inputQueue) sendTo(p Process) {
	for {
		q.lock.Lock()
		for len(q.data) == 0 && q.size == nil && !q.ended {
			q.changed.Wait()
		}
		data, size, ended := q.data, q.size, q.ended
		q.data, q.size = nil, nil
		q.lock.Unlock()
		if ended {
			return
		}
		if size != nil {
			if err := p.Resize(size[0], size[1]); err != nil {
				slog.Debug("could not resize the terminal of a process", "error", err)
			}
		}
		if len(data) > 0 {
			if err := p.Type(data); err != nil {
				slog.Debug("could not send the input of a process", "error", err)
			}
		}
	}
}
