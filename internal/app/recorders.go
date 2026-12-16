package app

import (
	"io"

	"github.com/nagylzs/runtree/internal/rt"
)

// Recorders sends the output to several recorders (e.g. the console and the log database)
type Recorders []rt.OutputRecorder

func (r Recorders) NodeOutput(n *rt.Node, start int) io.Writer {
	var ws multiWriter
	for _, rec := range r {
		if w := rec.NodeOutput(n, start); w != nil {
			ws = append(ws, w)
		}
	}
	return ws
}

// multiWriter writes to all the writers (their errors are ignored), and closes the ones that are io.Closers
type multiWriter []io.Writer

func (m multiWriter) Write(p []byte) (int, error) {
	for _, w := range m {
		_, _ = w.Write(p)
	}
	return len(p), nil
}

func (m multiWriter) Close() error {
	for _, w := range m {
		if c, ok := w.(io.Closer); ok {
			_ = c.Close()
		}
	}
	return nil
}
