package tui

import (
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	tea "charm.land/bubbletea/v2"
	uv "github.com/charmbracelet/ultraviolet"
	"github.com/nagylzs/runtree/internal/app"
	"github.com/nagylzs/runtree/internal/nodeview"
	"github.com/nagylzs/runtree/internal/rt"
	"github.com/nagylzs/runtree/internal/vterm"
)

const (
	headerRows = 2 // above the terminal: the title and the status of the node
	footerRows = 1 // the status line

	// narrower windows show one thing at a time: the tree, or the terminal
	minSplitWidth = 60

	redrawInterval = 30 * time.Millisecond // at most, while the output is written
	messageTime    = 6 * time.Second
)

// The messages of the main loop
type (
	changedMsg struct{}           // something on the screen may have changed
	tickMsg    struct{}           // every second
	quitMsg    struct{}           // quit, with a confirmation when there are unfinished nodes
	stopMsg    struct{ code int } // quit without a confirmation
	stoppedMsg struct{}           // the processes have exited
)

// model is the state of the screen. It is used only by the main loop of Bubble Tea, except for the methods wake and
// show. The main loop waits for the tree lock, so nothing that holds the tree lock may wait for the main loop.
type model struct {
	tree     *rt.Tree
	terms    *terminals
	focusKey string

	exitOnFinish bool
	countdown    nodeview.Countdown
	exitIn       int // seconds until the exit with exitOnFinish, or -1

	w, h    int
	started bool // the tree runs, the size of the terminals is known

	sel    *rt.Node
	top    int // the first row of the tree on the screen
	inTerm bool
	zoom   bool // one thing at a time, see minSplitWidth
	dialog dialog

	stopping bool
	exitCode int

	changed  chan struct{}
	lastDraw time.Time

	messageLock  sync.Mutex
	message      string
	messageUntil time.Time
}

func newModel(tree *rt.Tree, focusKey string, exitOnFinish bool) *model {
	m := &model{tree: tree, focusKey: focusKey, exitOnFinish: exitOnFinish, exitIn: -1, sel: tree.Root,
		changed: make(chan struct{}, 1)}
	m.terms = newTerminals(m.wake, m.show)
	return m
}

// wake makes the main loop draw the screen again. It can be called from any goroutine, and it never blocks.
func (m *model) wake() {
	select {
	case m.changed <- struct{}{}:
	default:
	}
}

// show shows a message in the status line for some seconds. It can be called from any goroutine.
func (m *model) show(message string) {
	m.messageLock.Lock()
	m.message, m.messageUntil = oneLine(message), time.Now().Add(messageTime)
	m.messageLock.Unlock()
	m.wake()
}

func (m *model) currentMessage() string {
	m.messageLock.Lock()
	defer m.messageLock.Unlock()
	if time.Now().After(m.messageUntil) {
		return ""
	}
	return m.message
}

// waitChange waits for the next wake. A single change is drawn at once, many changes (e.g. a process that writes
// without a pause) are drawn every redrawInterval.
func (m *model) waitChange() tea.Msg {
	<-m.changed
	if d := redrawInterval - time.Since(m.lastDraw); d > 0 {
		time.Sleep(d)
	}
	m.lastDraw = time.Now()
	return changedMsg{}
}

func tick() tea.Cmd { return tea.Tick(time.Second, func(time.Time) tea.Msg { return tickMsg{} }) }

func (m *model) Init() tea.Cmd { return tea.Batch(m.waitChange, tick()) }

func (m *model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	var cmd tea.Cmd
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.w, m.h = msg.Width, msg.Height
		m.resizeTerminals()
		if !m.started {
			m.started = true // the first nodes start with the right size
			go m.tree.Run()
		}
	case changedMsg:
		cmd = m.waitChange
	case tickMsg:
		cmd = tea.Batch(tick(), m.tickExit())
	case quitMsg:
		cmd = m.quit()
	case stopMsg:
		cmd = m.stop(msg.code)
	case stoppedMsg:
		cmd = tea.Quit
	case tea.KeyPressMsg:
		cmd = m.key(msg)
	case tea.PasteMsg:
		if term := m.terms.get(m.sel); m.inTerm && m.dialog == nil && term != nil {
			term.ScrollToEnd()
			term.Paste(msg.Content)
		}
	}
	m.keepSelectionVisible()
	m.terms.shown.Store(m.terms.get(m.sel))
	return m, cmd
}

// key handles a key: it goes to the dialog, to the terminal, or it is a command of the tree
func (m *model) key(msg tea.KeyPressMsg) tea.Cmd {
	msg.Mod &^= uv.ModCapsLock | uv.ModNumLock | uv.ModScrollLock
	if ignoredKey(msg) {
		return nil
	}
	if m.exitIn >= 0 { // any key stops the countdown
		m.countdown.Stay, m.exitIn = true, -1
		return nil
	}
	m.show("") // the user has seen the last message
	k := msg.String()
	if m.dialog != nil {
		var cmd tea.Cmd
		m.dialog, cmd = m.dialog.key(m, k)
		return cmd
	}
	if k == m.focusKey {
		m.focusTerminal(!m.inTerm)
		return nil
	}
	if m.inTerm {
		m.terminalKey(msg, k)
		return nil
	}
	return m.treeKey(k)
}

func (m *model) terminalKey(msg tea.KeyPressMsg, k string) {
	term := m.terms.get(m.sel)
	if term == nil {
		return
	}
	if k = strings.TrimPrefix(k, "shift+"); k == "pgup" || k == "pgdown" {
		// without Shift too, when the process does not need it anymore
		if msg.Mod.Contains(tea.ModShift) || term.Closed() {
			m.scroll(k)
			return
		}
	}
	term.ScrollToEnd()
	term.SendKey(vterm.Key(msg))
}

// scroll scrolls the terminal of the selected node by half a page
func (m *model) scroll(k string) {
	if term := m.terms.get(m.sel); term != nil {
		_, h := m.terminalSize()
		if lines := max(h/2, 1); k == "pgup" {
			term.Scroll(lines)
		} else {
			term.Scroll(-lines)
		}
	}
}

func (m *model) treeKey(k string) tea.Cmd {
	switch k {
	case "up", "k":
		m.move(-1)
	case "down", "j":
		m.move(1)
	case "ctrl+b":
		m.move(-m.treeRows())
	case "ctrl+f":
		m.move(m.treeRows())
	case "home", "g":
		m.move(-len(m.tree.Nodes))
	case "end", "G":
		m.move(len(m.tree.Nodes))
	case "left", "h":
		if !m.expand(false) && m.sel.Parent != nil {
			m.sel = m.sel.Parent
		}
	case "right", "l":
		m.expand(true)
	case "enter":
		if m.terms.get(m.sel) != nil {
			m.focusTerminal(true)
		} else if !m.expand(true) {
			m.expand(false)
		}
	case "pgup", "pgdown":
		m.scroll(k)
	case "o", "space":
		if d := newOpMenu(m.sel); d != nil {
			m.dialog = d
		} else {
			m.show("There are no operations for this node now")
		}
	case "z":
		m.zoom = !m.zoom
		m.resizeTerminals()
	case "?", "f1":
		m.dialog = helpDialog{}
	case "q", "ctrl+c":
		return m.quit()
	}
	return nil
}

func (m *model) focusTerminal(on bool) {
	if on && m.terms.get(m.sel) == nil {
		m.show("This node has no terminal (yet)")
		return
	}
	m.inTerm = on
}

// expand expands or collapses the selected node, and tells if it has changed
func (m *model) expand(on bool) bool {
	m.sel.LockTree("tui expand")
	defer m.sel.UnLockTree()
	if !m.sel.HasChild() || m.sel.Expanded == on {
		return false
	}
	m.sel.Expanded = on
	return true
}

// treeLine is a visible node of the tree
type treeLine struct {
	node  *rt.Node
	depth int
}

// visibleLines returns the nodes whose parents are expanded. It must be called with the tree locked.
func (m *model) visibleLines() []treeLine {
	var lines []treeLine
	var walk func(n *rt.Node, depth int)
	walk = func(n *rt.Node, depth int) {
		lines = append(lines, treeLine{n, depth})
		if n.Expanded {
			for _, c := range n.Nodes {
				walk(c, depth+1)
			}
		}
	}
	walk(m.tree.Root, 0)
	return lines
}

// move moves the selection by a number of rows
func (m *model) move(rows int) {
	m.tree.RLock("tui move")
	defer m.tree.RUnlock()
	lines := m.visibleLines()
	i := slices.IndexFunc(lines, func(l treeLine) bool { return l.node == m.sel })
	m.sel = lines[max(min(i+rows, len(lines)-1), 0)].node
}

// keepSelectionVisible selects the collapsed parent when the selected node disappears (a node may be collapsed when it
// finishes), and scrolls the tree to the selected node. While the user types into the terminal, the node stays.
func (m *model) keepSelectionVisible() {
	m.tree.RLock("tui selection")
	defer m.tree.RUnlock()
	if !m.inTerm {
		for n := m.sel.Parent; n != nil; n = n.Parent {
			if !n.Expanded {
				m.sel = n
			}
		}
	}
	lines := m.visibleLines()
	rows := m.treeRows()
	if i := slices.IndexFunc(lines, func(l treeLine) bool { return l.node == m.sel }); i >= 0 {
		m.top = max(min(m.top, i), i-rows+1)
	}
	m.top = max(min(m.top, len(lines)-rows), 0)
}

func (m *model) treeRows() int { return max(m.h-footerRows, 1) }

// split tells if the tree and the terminal are next to each other
func (m *model) split() bool { return !m.zoom && m.w >= minSplitWidth }

// treeWidth is the width of the tree when it is next to the terminal
func (m *model) treeWidth() int { return max(min(m.w*35/100, 60), 24) }

func (m *model) terminalSize() (int, int) {
	w := m.w
	if m.split() {
		w -= m.treeWidth() + 1
	}
	return max(w, 1), max(m.h-headerRows-footerRows, 1)
}

func (m *model) resizeTerminals() {
	if m.w > 0 && m.h > 0 {
		m.terms.resize(m.terminalSize())
	}
}

// unfinished counts the run nodes that are not finished successfully
func (m *model) unfinished() map[rt.Status]int {
	m.tree.RLock("tui unfinished")
	defer m.tree.RUnlock()
	return m.tree.UnfinishedRunCounts(true)
}

// quit stops the tree, after a confirmation when there are unfinished nodes
func (m *model) quit() tea.Cmd {
	if m.stopping {
		return nil
	}
	if len(m.unfinished()) == 0 {
		return m.stop(0)
	}
	if _, ok := m.dialog.(*quitDialog); !ok {
		m.dialog = newQuitDialog()
	}
	return nil
}

// stop terminates the processes, and quits when they have exited. It takes a while when a process does not stop at the
// first signal: meanwhile the screen works, so that the user sees what it waits for, and can exit from it.
func (m *model) stop(code int) tea.Cmd {
	if m.stopping {
		return nil
	}
	m.stopping, m.exitCode, m.exitIn = true, code, -1
	return func() tea.Msg {
		app.StopRunning(m.tree)
		return stoppedMsg{}
	}
}

// tickExit counts the seconds until the exit with --exit-on-finish
func (m *model) tickExit() tea.Cmd {
	if !m.exitOnFinish || m.stopping || !m.started {
		return nil
	}
	m.tree.RLock("tui exit on finish")
	finished := rt.StatusFinished(m.tree.Root.Status)
	m.tree.RUnlock()
	left, exit := m.countdown.Tick(finished)
	m.exitIn = left
	if exit {
		return m.stop(0)
	}
	return nil
}

// running returns the labels of the nodes whose process runs. It must be called with the tree locked.
func (m *model) running() []string {
	var labels []string
	for _, n := range m.tree.Nodes {
		if n.Type == rt.TypeRun && rt.StatusActive(n.Status) {
			labels = append(labels, oneLine(n.DisplayLabel()))
		}
	}
	slices.Sort(labels)
	return labels
}

// keyLabel is the name of a key for the user, e.g. Ctrl+G
func keyLabel(k string) string {
	if c, ok := strings.CutPrefix(k, "ctrl+"); ok {
		return "Ctrl+" + strings.ToUpper(c)
	}
	return strings.ToUpper(k)
}

// CheckFocusKey checks the key of --focus-key, and returns it as Bubble Tea names it
func CheckFocusKey(k string) (string, error) {
	k = strings.ToLower(k)
	if c, ok := strings.CutPrefix(k, "ctrl+"); ok && len(c) == 1 && strings.Contains("abdefgklnopqrstuvwxyz]\\^_", c) {
		return k, nil
	}
	var n int
	if _, err := fmt.Sscanf(k, "f%d", &n); err == nil && n >= 1 && n <= 12 && k == fmt.Sprintf("f%d", n) {
		return k, nil
	}
	return "", fmt.Errorf("%q cannot be the focus key: it must be F1-F12, or Ctrl with a letter or ] \\ ^ _ "+
		"(not with C, H, I, J or M: they are Ctrl+C, Backspace, Tab and Enter)", k)
}
