package tui

import (
	"fmt"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/nagylzs/runtree/internal/nodeview"
	"github.com/nagylzs/runtree/internal/rt"
	"github.com/nagylzs/runtree/internal/vterm"
)

func (m *model) View() tea.View {
	var v tea.View
	v.AltScreen = true
	if !m.noMouse {
		v.MouseMode = tea.MouseModeCellMotion
	}
	if m.w <= 0 || m.h <= 0 {
		return v
	}
	m.tree.RLock("tui view")
	defer func() { m.tree.RUnlock() }()
	v.WindowTitle = "runtree: " + oneLine(m.tree.Root.DisplayLabel())

	h := max(m.h-footerRows, 1)
	var rows []string
	var cursor *vterm.Cursor
	var node []string
	x := 0
	if m.paneShown() {
		w, _ := m.terminalSize()
		node, cursor = m.nodeRows(w, h)
	}
	switch {
	case m.split():
		x = m.treeWidth() + 1
		rows = m.treeView(x-1, h)
		for i := range rows {
			rows[i] += "│" + node[i]
		}
	case node != nil:
		rows = node
	default:
		rows = m.treeView(m.w, h)
	}
	if m.h > footerRows {
		rows = append(rows, m.footer(m.w))
	}
	v.SetContent(strings.Join(rows, "\n"))
	if cursor != nil && x+cursor.X < m.w {
		v.Cursor = tea.NewCursor(x+cursor.X, headerRows+cursor.Y)
		v.Cursor.Shape, v.Cursor.Blink = tea.CursorShape(cursor.Shape), cursor.Blink
	}
	return v
}

// treeView returns h rows of the tree, of width w
func (m *model) treeView(w, h int) []string {
	lines := m.visibleLines()
	rows := make([]string, 0, h)
	if m.hasNavHeader() {
		rows = append(rows, m.navHeader(lines, w))
	}
	for i := m.nav.top; len(rows) < h; i++ {
		if i < len(lines) {
			rows = append(rows, m.treeRow(lines[i], w))
		} else {
			rows = append(rows, strings.Repeat(" ", w))
		}
	}
	return rows
}

// indent is the column of the arrow of a row, or of its mark
func (m *model) indent(l treeLine, w int) int { return min(l.depth*2, w/2) }

func (m *model) treeRow(l treeLine, w int) string {
	r := nodeview.NewRow(l.node)
	arrow := "  "
	if !m.nav.wholeTree() {
		arrow = "" // nothing is expanded or collapsed there
	} else if r.HasChild && r.Expanded {
		arrow = "▾ "
	} else if r.HasChild {
		arrow = "▸ "
	}
	indent := strings.Repeat(" ", m.indent(l, w)) + arrow
	mark, title, right := statusMarks[r.Status]+" ", oneLine(r.Title), r.Elapsed
	if strings.Contains(right, " ") && w < 2*minSplitWidth { // the total time is only in the header then
		right, _, _ = strings.Cut(right, " ")
	}
	st := statusStyle(r.Status)
	if w >= minSplitWidth { // there is room for the status too
		status := oneLine(r.StatusText)
		right = strings.TrimSpace(status + "  " + right)
		if l.node != m.sel {
			right = st.Render(status) + strings.TrimPrefix(right, status)
		}
	}
	parent := ""
	if m.nav.mode != nodeview.NavModeTree && l.node.Parent != nil { // the titles may be the same, e.g. on every host
		parent = "  in " + oneLine(l.node.Parent.DisplayLabel())
	}
	if l.node == m.sel {
		row := split(indent+mark+title+parent, right, w)
		if m.inTerm || m.dialog != nil {
			return styleOther.Render(row)
		}
		return styleSelected.Render(row)
	}
	if l.faded {
		return split(indent+styleDim.Render(mark+title), styleDim.Render(r.Elapsed), w)
	}
	return split(indent+st.Render(mark)+title+styleDim.Render(parent), right, w)
}

// nodeRows returns h rows of width w about the selected node: its title and status, and its terminal, or the dialog. The
// cursor is the one of the terminal, when the user types into it.
func (m *model) nodeRows(w, h int) ([]string, *vterm.Cursor) {
	n := m.sel
	r := nodeview.NewRow(n)
	term := m.terms.get(n)
	right := ""
	if term != nil && m.detail.tab == tabTerminal {
		if s := term.Scrolled(); s > 0 {
			right = styleMessage.Render(fmt.Sprintf("↑ %d lines back", s))
		}
	}
	status := statusStyle(n.Status).Render(statusMarks[n.Status] + " " + oneLine(r.StatusText))
	rows := []string{
		split(styleTitle.Render(oneLine(r.Title))+" "+styleDim.Render(r.TypeName), right, w),
		underline(split(status, r.Elapsed, w)), // the line between the header and the terminal
	}

	var content []string
	var cursor *vterm.Cursor
	room := max(h-headerRows, 1)
	switch {
	case m.dialog != nil:
		// the dialogs lock the tree when they need it
		m.tree.RUnlock()
		content = m.dialog.view(m, w, room)
		m.tree.RLock("tui view")
	case m.detail.tab != tabTerminal:
		content = m.detail.view(n, w, room)
	case term != nil && n.StartError == "":
		content, cursor = term.View(room)
		if !m.inTerm {
			cursor = nil
		}
	default:
		content = propertyRows(n, w, false)
	}
	for i := range room {
		row := ""
		if i < len(content) {
			row = content[i]
		}
		rows = append(rows, fit(row, w))
	}
	return rows[:min(len(rows), h)], cursor
}

// propertyRows shows the properties of a node, with showAll the details too
func propertyRows(n *rt.Node, w int, showAll bool) []string {
	nameWidth := 14
	if showAll {
		nameWidth = 18 // "Children on error"
	}
	var rows []string
	values := nodeview.PropertyValues(n, time.Now())
	for _, p := range nodeview.Properties {
		v := values[p.ID]
		if !p.Visible(v, showAll) {
			continue
		}
		rows = append(rows, named(styleDim.Render(p.Name), strings.ReplaceAll(v.Text, "\t", " "), nameWidth, w)...)
	}
	return rows
}

// footer is the status line: a message or the keys, and the number of the nodes that may need the user
func (m *model) footer(w int) string {
	var left string
	message := m.currentMessage()
	focus := keyLabel(m.focusKey)
	switch {
	case m.stopping:
		text := "Stopping, closing the connections" // the clients wait for the end of the output
		if running := m.running(); len(running) > 0 {
			text = "Stopping, waiting for: " + strings.Join(running, ", ")
		}
		left = styleMessage.Render(text)
	case m.exitIn >= 0:
		left = styleMessage.Render(fmt.Sprintf("The tree finished: %s. runtree-tui exits in %d seconds, press a key to stay",
			rt.StatusName(m.tree.Root.Status), m.exitIn))
	case message != "":
		left = styleMessage.Render(message)
	case m.dialog != nil:
	case m.nav.searching:
		left = "/" + m.nav.search + "█  " + styleDim.Render("Enter keep   Esc clear")
		if !m.nav.query.Empty() {
			left = "/" + m.nav.search + "█  " + nodeview.FoundText(found(m.visibleLines()))
		}
	case m.inTerm:
		left = styleSelected.Render(" TERMINAL ") + " " + focus + " back to the tree"
		if term := m.terms.get(m.sel); term != nil && term.Closed() {
			left = styleSelected.Render(" EXITED ") + " Esc back to the tree"
		}
	case m.detail.tab != tabTerminal:
		left = "Tab next   PgUp PgDn scroll   Esc back   o operations   ? keys"
		if m.detail.tab == tabProperties {
			left = "Tab next   a all properties   Esc back   o operations   ? keys"
		}
	default:
		left = "Enter terminal   Tab details   o operations   / search   v lists   ? keys   q quit"
		if !m.nav.wholeTree() {
			left = "Esc back to the tree   Enter terminal   Tab details   o operations   ? keys   q quit"
		}
	}

	var attention []string
	for _, c := range m.attention() {
		attention = append(attention, c.text)
	}
	return split(left, strings.Join(attention, attentionSpace), w)
}

// attention counts the failed and the paused nodes, see nodeview.AttentionModes. It must be called with the tree locked.
func (m *model) attention() []attentionCount {
	counts := nodeview.NavModeCounts(m.tree.Nodes, m.nav.onlyRun)
	var attention []attentionCount
	for _, mode := range nodeview.AttentionModes {
		if n := counts[mode]; n > 0 {
			st := nodeview.NavModeToStatus(mode)
			attention = append(attention, attentionCount{mode, statusStyle(st).Render(fmt.Sprintf("%s %d %s",
				statusMarks[st], n, strings.ToLower(nodeview.NavModeName(mode))))})
		}
	}
	return attention
}

// oneLine replaces the control characters of a text (e.g. line breaks) with spaces
func oneLine(s string) string {
	return strings.Map(func(r rune) rune {
		if r < ' ' || r == ansi.DEL {
			return ' '
		}
		return r
	}, s)
}
