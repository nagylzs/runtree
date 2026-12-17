package tui

import (
	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/nagylzs/runtree/internal/nodeview"
	"github.com/nagylzs/runtree/internal/vterm"
)

const wheelRows = 3 // a step of the wheel

// clicker is a dialog that can be used with the mouse. The wheel is the ↑ and ↓ keys in every dialog.
type clicker interface {
	// click handles a click into a row of the dialog, it returns what key does
	click(m *model, row int) dialog
}

// mouse handles a mouse event. A click into the terminal goes to the process when it uses the mouse.
func (m *model) mouse(msg tea.MouseMsg) tea.Cmd {
	if m.noMouse {
		return nil // it was on its way when the mouse was turned off
	}
	e := msg.Mouse()
	if m.drag != nil { // a button was pressed in a terminal: the process gets everything until it is released
		switch msg.(type) {
		case tea.MouseReleaseMsg:
			m.sendMouse(m.drag, msg)
			m.drag = nil
			return nil
		case tea.MouseMotionMsg:
			m.sendMouse(m.drag, msg)
			return nil
		}
	}
	_, isClick := msg.(tea.MouseClickMsg)
	_, isWheel := msg.(tea.MouseWheelMsg)
	if !isClick && !isWheel {
		return nil
	}
	if m.exitIn >= 0 { // it stops the countdown, as any key
		m.countdown.Stay, m.exitIn = true, -1
		return nil
	}
	if isClick {
		m.show("")
	}
	inTree := !m.paneShown() || m.split() && e.X < m.treeWidth()
	inPane := m.paneShown() && e.X >= m.paneX()
	switch {
	case m.dialog != nil:
		if isWheel {
			return m.wheelDialog(e.Button)
		}
		if d, ok := m.dialog.(clicker); ok && inPane && e.Button == tea.MouseLeft && e.Y < m.h-footerRows {
			m.dialog = d.click(m, e.Y-headerRows)
		}
	case e.Y >= m.h-footerRows && m.h > footerRows:
		if isClick && e.Button == tea.MouseLeft {
			return m.clickFooter(e.X)
		}
	case inTree && isWheel:
		m.nav.scroll(wheelDirection(e.Button) * wheelRows)
	case inTree && e.Button == tea.MouseLeft:
		m.clickTree(e.X, e.Y)
	case inPane && m.detail.tab != tabTerminal:
		if isWheel {
			m.detail.scroll(wheelDirection(e.Button) * wheelRows)
		} else if e.Y == headerRows && e.Button == tea.MouseLeft {
			m.detail.click(e.X - m.paneX())
		}
	case inPane:
		m.mouseInTerminal(msg)
	}
	return nil
}

func wheelDirection(b tea.MouseButton) int {
	switch b {
	case tea.MouseWheelUp:
		return -1
	case tea.MouseWheelDown:
		return 1
	}
	return 0
}

func (m *model) wheelDialog(b tea.MouseButton) tea.Cmd {
	var cmd tea.Cmd
	switch wheelDirection(b) {
	case -1:
		m.dialog, cmd = m.dialog.key(m, "up")
	case 1:
		m.dialog, cmd = m.dialog.key(m, "down")
	}
	return cmd
}

// clickTree selects the node of a row, or expands and collapses it with its arrow
func (m *model) clickTree(x, y int) {
	m.inTerm, m.nav.searching = false, false
	if m.hasNavHeader() {
		y--
	}
	m.tree.RLock("tui click")
	lines := m.visibleLines()
	m.tree.RUnlock()
	if i := m.nav.top + y; y >= 0 && i < len(lines) {
		l := lines[i]
		m.sel = l.node
		if arrow := m.indent(l, m.treePaneWidth()); m.nav.wholeTree() && x >= arrow && x < arrow+2 && !m.expand(true) {
			m.expand(false)
		}
	}
}

// clickFooter does what an item of the menu does, or opens the list of a number, e.g. of the failed nodes (the second
// click goes back to the tree)
func (m *model) clickFooter(x int) tea.Cmd {
	for _, it := range m.barShown {
		if x >= it.from && x < it.to {
			return it.run(m)
		}
	}
	m.tree.RLock("tui click")
	counts := m.attention()
	m.tree.RUnlock()
	start := m.w
	for _, c := range counts {
		start -= ansi.StringWidth(c.text)
	}
	start -= max(len(counts)-1, 0) * len(attentionSpace)
	for _, c := range counts {
		end := start + ansi.StringWidth(c.text)
		if x >= start && x < end {
			m.inTerm, m.nav.searching = false, false
			m.toggleList(c.mode)
			return nil
		}
		start = end + len(attentionSpace)
	}
	return nil
}

// mouseInTerminal handles a click or the wheel in the pane of the terminal
func (m *model) mouseInTerminal(msg tea.MouseMsg) {
	term := m.terms.get(m.sel)
	e := msg.Mouse()
	if term == nil {
		return
	}
	inside := e.Y >= headerRows
	if _, ok := msg.(tea.MouseWheelMsg); ok {
		if !inside || !m.sendMouse(term, msg) {
			term.Scroll(-wheelDirection(e.Button) * wheelRows)
		}
		return
	}
	if !inside {
		return
	}
	if e.Button == tea.MouseLeft {
		m.nav.searching = false
		m.focusTerminal(true)
	}
	if m.sendMouse(term, msg) {
		m.drag = term
	}
}

// sendMouse sends an event to the process of a terminal, and tells if the process uses the mouse
func (m *model) sendMouse(term *vterm.Terminal, msg tea.MouseMsg) bool {
	w, h := m.terminalSize()
	e := msg.Mouse()
	e.X = max(min(e.X-m.paneX(), w-1), 0) // a button may be released outside
	e.Y = max(min(e.Y-headerRows, h-1), 0)
	switch msg.(type) {
	case tea.MouseClickMsg:
		return term.SendMouse(vterm.MouseClick(e))
	case tea.MouseReleaseMsg:
		return term.SendMouse(vterm.MouseRelease(e))
	case tea.MouseMotionMsg:
		return term.SendMouse(vterm.MouseMotion(e))
	case tea.MouseWheelMsg:
		return term.SendMouse(vterm.MouseWheel(e))
	}
	return false
}

// paneShown tells if the pane of the selected node is shown: its terminal, its details, or a dialog
func (m *model) paneShown() bool {
	return m.split() || m.inTerm || m.dialog != nil || m.detail.tab != tabTerminal
}

// paneX is the first column of the pane of the selected node
func (m *model) paneX() int {
	if m.split() {
		return m.treeWidth() + 1
	}
	return 0
}

// treePaneWidth is the width of the tree, next to the terminal or in the whole window
func (m *model) treePaneWidth() int {
	if m.split() {
		return m.treeWidth()
	}
	return m.w
}

// toggleMouse gives the mouse back to the terminal that runtree-tui runs in, e.g. to select text with it
func (m *model) toggleMouse() {
	m.noMouse = !m.noMouse
	if m.noMouse {
		m.show("The mouse selects text now (in Windows Terminal: Alt+drag for a rectangle). m: use it here again")
	} else {
		m.show("The mouse works here. Shift+drag selects text (in Windows Terminal Shift+Alt+drag: a rectangle)")
	}
}

// attentionCount is the number of the nodes that may need the user, in the status line
type attentionCount struct {
	mode nodeview.NavMode
	text string
}

const attentionSpace = "  "
