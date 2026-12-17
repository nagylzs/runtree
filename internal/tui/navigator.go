package tui

import (
	"fmt"
	"slices"
	"strings"
	"unicode"

	tea "charm.land/bubbletea/v2"
	"github.com/nagylzs/runtree/internal/nodeview"
	"github.com/nagylzs/runtree/internal/rt"
)

// navigator is which nodes the tree pane shows: the whole tree, the list of the nodes in a status, or what the search
// found in them (as in the GUI, see internal/nodeview)
type navigator struct {
	mode    nodeview.NavMode
	onlyRun bool // the lists have only run nodes

	search    string // the text of the search
	query     nodeview.Query
	searching bool // the search is being typed
	texts     map[*rt.Node]nodeview.Text

	row int // of the selected node; it stays when the node disappears from a list, e.g. because it was run again
	top int // the first row on the screen

	scrolled bool // with the wheel: the selected node may be off the screen until the next key
}

func newNavigator(tree *rt.Tree) navigator {
	tree.RLock("tui search texts")
	defer tree.RUnlock()
	nav := navigator{mode: nodeview.NavModeTree, onlyRun: true, texts: make(map[*rt.Node]nodeview.Text, len(tree.Nodes))}
	for _, n := range tree.Nodes {
		nav.texts[n] = nodeview.SearchText(n) // it does not change
	}
	return nav
}

// scroll scrolls the rows without changing the selection, keepSelectionVisible limits it
func (nav *navigator) scroll(rows int) {
	nav.top += rows
	nav.scrolled = true
}

// wholeTree tells if the tree is shown with the nodes that are expanded, not a list or the result of a search
func (nav *navigator) wholeTree() bool {
	return nav.mode == nodeview.NavModeTree && nav.query.Empty()
}

// treeLine is a row of the tree pane
type treeLine struct {
	node  *rt.Node
	depth int
	faded bool // a parent of a node that the search found, it does not match
}

// visibleLines returns the rows of the tree pane. It must be called with the tree locked.
func (m *model) visibleLines() []treeLine {
	var lines []treeLine
	nav := &m.nav
	var walk func(n *rt.Node, depth int, add func(n *rt.Node, depth int) (below bool))
	walk = func(n *rt.Node, depth int, add func(n *rt.Node, depth int) bool) {
		if add(n, depth) {
			for _, c := range n.Nodes {
				walk(c, depth+1, add)
			}
		}
	}
	switch {
	case nav.wholeTree():
		walk(m.tree.Root, 0, func(n *rt.Node, depth int) bool {
			lines = append(lines, treeLine{node: n, depth: depth})
			return n.Expanded
		})
	case nav.mode == nodeview.NavModeTree:
		shown := nodeview.SearchTree(m.tree.Nodes, func(n *rt.Node) bool { return nav.query.Matches(nav.texts[n]) })
		walk(m.tree.Root, 0, func(n *rt.Node, depth int) bool {
			matches, ok := shown[n]
			if ok {
				lines = append(lines, treeLine{node: n, depth: depth, faded: !matches})
			}
			return ok
		})
	default:
		walk(m.tree.Root, 0, func(n *rt.Node, _ int) bool {
			if nodeview.ListShows(nav.mode, n, nav.onlyRun) && nav.query.Matches(nav.texts[n]) {
				lines = append(lines, treeLine{node: n})
			}
			return true
		})
	}
	return lines
}

// found is the number of the nodes of a list or a search, without the faded ones
func found(lines []treeLine) int {
	n := 0
	for _, l := range lines {
		if !l.faded {
			n++
		}
	}
	return n
}

func lineOf(lines []treeLine, n *rt.Node) int {
	return slices.IndexFunc(lines, func(l treeLine) bool { return l.node == n })
}

// move moves the selection by a number of rows
func (m *model) move(rows int) {
	m.tree.RLock("tui move")
	defer m.tree.RUnlock()
	lines := m.visibleLines()
	if len(lines) == 0 {
		return
	}
	i := lineOf(lines, m.sel)
	if i < 0 { // it disappeared from the list, the next node is in its row now
		i = m.nav.row
		if rows > 0 {
			rows--
		}
	}
	m.sel = lines[max(min(i+rows, len(lines)-1), 0)].node
}

// keepSelectionVisible selects the collapsed parent when the selected node disappears from the tree (a node may be
// collapsed when it finishes), and scrolls to the selected node. While the user types into the terminal, the node stays.
// A node that disappears from a list stays selected too: its terminal is still interesting, e.g. after a Re-run.
func (m *model) keepSelectionVisible() {
	m.tree.RLock("tui selection")
	defer m.tree.RUnlock()
	if !m.inTerm && m.nav.wholeTree() {
		for n := m.sel.Parent; n != nil; n = n.Parent {
			if !n.Expanded {
				m.sel = n
			}
		}
	}
	lines := m.visibleLines()
	rows := m.treeRows()
	if i := lineOf(lines, m.sel); i >= 0 {
		m.nav.row = i
	}
	m.nav.row = max(min(m.nav.row, len(lines)-1), 0)
	if !m.nav.scrolled {
		m.nav.top = max(min(m.nav.top, m.nav.row), m.nav.row-rows+1)
	}
	m.nav.top = max(min(m.nav.top, len(lines)-rows), 0)
}

// setView changes what the tree pane shows. The selected node stays when it is there too, otherwise the first node that
// was found is selected; in the whole tree, the parents of the selected node are expanded.
func (m *model) setView(mode nodeview.NavMode, search string) {
	m.showTree()
	m.nav.scrolled = false
	m.nav.mode, m.nav.search, m.nav.query = mode, search, nodeview.ParseQuery(search)
	m.tree.Lock("tui view of the nodes")
	defer m.tree.UnLock()
	if m.nav.wholeTree() {
		for p := m.sel.Parent; p != nil; p = p.Parent {
			p.Expanded = true
		}
		return
	}
	lines := m.visibleLines()
	if i := lineOf(lines, m.sel); i >= 0 && !lines[i].faded {
		return
	}
	if i := slices.IndexFunc(lines, func(l treeLine) bool { return !l.faded }); i >= 0 {
		m.sel = lines[i].node
	}
}

// toggleList opens a list, or goes back to the tree from it
func (m *model) toggleList(mode nodeview.NavMode) {
	if m.nav.mode == mode {
		mode = nodeview.NavModeTree
	}
	m.setView(mode, m.nav.search)
}

// leaveView goes back one step: from the result of the search, then from the list to the whole tree
func (m *model) leaveView() {
	if m.nav.search != "" {
		m.setView(m.nav.mode, "")
	} else {
		m.setView(nodeview.NavModeTree, "")
	}
}

// searchKey handles a key while the search is typed
func (m *model) searchKey(msg tea.KeyPressMsg, k string) {
	switch k {
	case "enter":
		m.nav.searching = false
	case "esc", "ctrl+c":
		m.nav.searching = false
		m.setView(m.nav.mode, "")
	case "up", "shift+tab":
		m.move(-1)
	case "down", "tab":
		m.move(1)
	case "pgup", "pgdown":
		m.scroll(k)
	case "backspace":
		if r := []rune(m.nav.search); len(r) > 0 {
			m.setView(m.nav.mode, string(r[:len(r)-1]))
		}
	case "ctrl+u":
		m.setView(m.nav.mode, "")
	case "ctrl+w":
		s := strings.TrimRightFunc(m.nav.search, unicode.IsSpace)
		m.setView(m.nav.mode, s[:strings.LastIndexFunc(s, unicode.IsSpace)+1])
	default:
		if msg.Text != "" {
			m.setView(m.nav.mode, m.nav.search+oneLine(msg.Text))
		}
	}
}

// viewKeys are the keys of the views in their menu
var viewKeys = map[nodeview.NavMode]string{nodeview.NavModeTree: "t", nodeview.NavModeWaiting: "w",
	nodeview.NavModeBlocked: "b", nodeview.NavModeFrozen: "f", nodeview.NavModeRunning: "r",
	nodeview.NavModeSuccess: "s", nodeview.NavModeFailed: "x", nodeview.NavModeSkipped: "k", nodeview.NavModePaused: "!"}

// newViewMenu is the menu of the tree and the lists, with the numbers of their nodes
func (m *model) newViewMenu() dialog {
	m.tree.RLock("tui view menu")
	defer m.tree.RUnlock()
	counts := nodeview.NavModeCounts(m.tree.Nodes, m.nav.onlyRun)
	d := &menu{title: "View"}
	for _, mode := range append([]nodeview.NavMode{nodeview.NavModeTree}, nodeview.AllListNavModes...) {
		if mode == m.nav.mode {
			d.sel = len(d.items)
		}
		d.items = append(d.items, menuItem{key: viewKeys[mode],
			label: fmt.Sprintf("%s (%d)", nodeview.NavModeName(mode), counts[mode]), detail: nodeview.NavModeTooltip(mode),
			run: func(m *model) dialog {
				m.setView(mode, m.nav.search)
				return nil
			}})
	}
	d.items = append(d.items, menuItem{key: "o", label: "Only run nodes in the lists", checked: &m.nav.onlyRun,
		run: func(m *model) dialog { // the numbers are different
			d := m.newViewMenu().(*menu)
			d.sel = len(d.items) - 1
			return d
		}})
	return d
}

// navHeader is the row above a list or the result of a search, it is empty for the whole tree
func (m *model) navHeader(lines []treeLine, w int) string {
	if !m.hasNavHeader() {
		return ""
	}
	name := nodeview.NavModeName(m.nav.mode)
	if m.nav.mode != nodeview.NavModeTree {
		name = statusStyle(listStatus(m.nav.mode)).Render(name)
	}
	if m.nav.search != "" {
		name += " /" + m.nav.search
	}
	return split(styleTitle.Render(name), fmt.Sprintf("(%d)", found(lines)), w)
}

func (m *model) hasNavHeader() bool { return !m.nav.wholeTree() }

// listStatus is the status that gives the color of a list
func listStatus(mode nodeview.NavMode) rt.Status {
	if mode == nodeview.NavModeBlocked {
		return rt.StatusWaiting
	}
	return nodeview.NavModeToStatus(mode)
}
