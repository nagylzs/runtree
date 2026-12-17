package tui

import (
	"context"
	"io"
	"sync"
	"sync/atomic"

	"github.com/nagylzs/runtree/internal/rt"
	"github.com/nagylzs/runtree/internal/runner"
	"github.com/nagylzs/runtree/internal/vterm"
)

// terminals holds the terminal of the last start of every node. It is the output recorder of the tree (the terminals
// get the output of the nodes) and its terminal helper. The tree calls it with the tree locked, so it must not wait for
// the main loop: it only wakes it.
type terminals struct {
	wake func() // the screen has to be drawn again, it never blocks
	show func(message string)

	shown atomic.Pointer[vterm.Terminal] // the one on the screen: the output of the others does not draw it again

	lock   sync.Mutex
	size   runner.WinSize // of the terminal area
	byNode map[*rt.Node]*vterm.Terminal
	ended  map[*rt.Node]*vterm.Terminal // the process of this terminal has exited
}

func newTerminals(wake func(), show func(message string)) *terminals {
	return &terminals{wake: wake, show: show, size: runner.WinSize{Cols: 80, Rows: 24},
		byNode: make(map[*rt.Node]*vterm.Terminal), ended: make(map[*rt.Node]*vterm.Terminal)}
}

// get returns the terminal of a node, or nil when it was not started
func (t *terminals) get(n *rt.Node) *vterm.Terminal {
	t.lock.Lock()
	defer t.lock.Unlock()
	return t.byNode[n]
}

// exited tells if the process in the terminal of a node has exited. The terminal is closed only some seconds later, when
// the runner has sent the rest of the output.
func (t *terminals) exited(n *rt.Node) bool {
	t.lock.Lock()
	defer t.lock.Unlock()
	term := t.byNode[n]
	return term != nil && (t.ended[n] == term || term.Closed())
}

// resize changes the size of all the terminals, also of the ones that are not shown: the programs have the right size
// when they are selected
func (t *terminals) resize(w, h int) {
	t.lock.Lock()
	defer t.lock.Unlock()
	t.size = runner.WinSize{Cols: uint16(max(w, 1)), Rows: uint16(max(h, 1))}
	for _, term := range t.byNode {
		term.Resize(w, h)
	}
}

func (t *terminals) NodeOutput(n *rt.Node, _ int) io.Writer {
	initial := n.ClientArgs.InitialPtySize
	var term *vterm.Terminal
	term = vterm.New(int(initial.Cols), int(initial.Rows), func() {
		if t.shown.Load() == term {
			t.wake()
		}
	})
	t.lock.Lock()
	defer t.lock.Unlock()
	t.byNode[n] = term
	term.Resize(int(t.size.Cols), int(t.size.Rows)) // it may have changed since the node got the initial size
	return term
}

func (t *terminals) GetWinSize() runner.WinSize {
	t.lock.Lock()
	defer t.lock.Unlock()
	return t.size
}

func (t *terminals) AfterPtyStarted(n *rt.Node) {
	if term := t.get(n); term != nil {
		term.Attach(process{n.Client})
	}
	t.wake()
}

func (t *terminals) ProcStateChanged(n *rt.Node, ps runner.ProcState) {
	if !ps.Alive() {
		t.lock.Lock()
		t.ended[n] = t.byNode[n]
		t.lock.Unlock()
	}
	t.wake()
}

func (t *terminals) OnNodeChanged(*rt.Node, rt.Status, bool) { t.wake() }

func (t *terminals) OnClientError(_ bool, _ *rt.Node, e runner.Error) { t.show(e.Message) }
func (t *terminals) OnInternalError(message string)                   { t.show(message) }

// process sends the input and the size of a terminal to the process of a node
type process struct{ client *runner.Client }

func (p process) Type(input []byte) error { return p.client.Type(input) }

func (p process) Resize(w, h int) error {
	return p.client.SendSize(context.Background(), runner.WinSize{Cols: uint16(w), Rows: uint16(h)}, true)
}
