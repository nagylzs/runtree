package tui

import (
	"fmt"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/nagylzs/runtree/internal/rt"
)

func click(m *model, x, y int) {
	m.Update(tea.MouseClickMsg{X: x, Y: y, Button: tea.MouseLeft})
	m.Update(tea.MouseReleaseMsg{X: x, Y: y, Button: tea.MouseLeft})
}

func wheel(m *model, x, y int, b tea.MouseButton) { m.Update(tea.MouseWheelMsg{X: x, Y: y, Button: b}) }

// find returns where a text is on the screen
func find(t *testing.T, m *model, text string) (int, int) {
	t.Helper()
	rows := screen(t, m)
	for y, r := range rows {
		if before, _, ok := strings.Cut(r, text); ok {
			return len([]rune(before)), y
		}
	}
	t.Fatalf("no %q on the screen:\n%s", text, strings.Join(rows, "\n"))
	return 0, 0
}

func TestMouseInTree(t *testing.T) {
	m := newTestModel(t, testTree, 100, 12)
	if m.View().MouseMode != tea.MouseModeCellMotion {
		t.Error("the mouse is not used")
	}
	x, y := find(t, m, "Web servers")
	click(m, x, y)
	if m.sel.Id != "web" || m.sel.Expanded {
		t.Errorf("%s is selected, expanded: %v", m.sel.Id, m.sel.Expanded)
	}
	x, y = find(t, m, "▸")
	click(m, x, y)
	if !m.sel.Expanded {
		t.Error("the arrow did not expand it")
	}
	click(m, x, y)
	if m.sel.Expanded {
		t.Error("the arrow did not collapse it")
	}
	click(m, 2, 10) // below the nodes
	if m.sel.Id != "web" {
		t.Errorf("%s is selected", m.sel.Id)
	}

	// a click on the tree leaves the terminal, a click on the terminal goes into it
	db := node(t, m, "db")
	typed := &typedInput{}
	addTerminal(m, db, "$ ").Attach(typed)
	x, y = find(t, m, "Database")
	click(m, x, y)
	click(m, 60, 6)
	if !m.inTerm {
		t.Error("the terminal has no focus")
	}
	click(m, x, y+1)
	if m.inTerm || m.sel.Id != "web" {
		t.Errorf("in the terminal: %v, %s is selected", m.inTerm, m.sel.Id)
	}

	press(t, m, "m")
	if m.View().MouseMode != tea.MouseModeNone {
		t.Error("the m key did not turn it off")
	}
	if click(m, x, y); m.sel.Id != "web" {
		t.Error("a click while the mouse is turned off")
	}
	press(t, m, "m")
	if m.View().MouseMode == tea.MouseModeNone {
		t.Error("the m key did not turn it on")
	}
}

// The wheel scrolls the tree without changing the selection
func TestWheelInTree(t *testing.T) {
	var sb strings.Builder
	sb.WriteString("tree:\n  title: Root\n  expanded: true\n  par:\n")
	for i := range 40 {
		_, _ = fmt.Fprintf(&sb, "    - {id: x%d, title: node%d, args: [\"true\"]}\n", i, i)
	}
	m := newTestModel(t, sb.String(), 100, 12)
	for range 5 {
		wheel(m, 3, 3, tea.MouseWheelDown)
	}
	if got := treeRows(t, m); m.sel != m.tree.Root || !strings.HasPrefix(got, "    · node14") {
		t.Errorf("%s is selected:\n%s", m.sel.Id, got)
	}
	click(m, 10, 1)
	if got := treeRows(t, m); m.sel.Id != "x15" || !strings.HasPrefix(got, "    · node14") {
		t.Errorf("%s is selected:\n%s", m.sel.Id, got)
	}
	for range 50 {
		wheel(m, 3, 3, tea.MouseWheelDown)
	}
	if got := treeRows(t, m); !strings.HasSuffix(got, "node39") {
		t.Errorf("the end:\n%s", got)
	}
	press(t, m, "down") // the selection is on the screen again
	if got := treeRows(t, m); m.sel.Id != "x16" || !strings.Contains(got, "node16") {
		t.Errorf("%s is selected:\n%s", m.sel.Id, got)
	}
}

func TestMouseInTerminal(t *testing.T) {
	m := newTestModel(t, testTree, 100, 12)
	typed := &typedInput{}
	term := addTerminal(m, node(t, m, "db"), strings.Repeat("line\r\n", 50))
	term.Attach(typed)
	press(t, m, "down")
	wheel(m, 60, 6, tea.MouseWheelUp)
	if term.Scrolled() != wheelRows {
		t.Errorf("scrolled by %d", term.Scrolled())
	}
	wheel(m, 60, 6, tea.MouseWheelDown)
	if term.Scrolled() != 0 || m.inTerm {
		t.Errorf("scrolled by %d, in the terminal: %v", term.Scrolled(), m.inTerm)
	}

	_, _ = term.Write([]byte("\x1b[?1002;1006h"))
	x := m.paneX()
	m.Update(tea.MouseClickMsg{X: x + 4, Y: headerRows + 1, Button: tea.MouseLeft})
	m.Update(tea.MouseMotionMsg{X: 0, Y: 0, Button: tea.MouseLeft}) // over the tree
	m.Update(tea.MouseReleaseMsg{X: 1, Y: 11, Button: tea.MouseLeft})
	m.Update(tea.MouseMotionMsg{X: x + 4, Y: 5, Button: tea.MouseLeft}) // the button is not held anymore
	wheel(m, x, headerRows, tea.MouseWheelUp)
	typed.wait(t, "\x1b[<0;5;2M\x1b[<32;1;1M\x1b[<0;1;9m\x1b[<64;1;1M")
	if !m.inTerm || m.sel.Id != "db" || term.Scrolled() != 0 {
		t.Errorf("in the terminal: %v, %s is selected, scrolled by %d", m.inTerm, m.sel.Id, term.Scrolled())
	}
}

func TestMouseInPane(t *testing.T) {
	m := newTestModel(t, testTree, 120, 20)
	press(t, m, "down", "o")
	x, y := find(t, m, "Freeze")
	click(m, x, y-1-len(m.dialog.(*menu).items)) // above the items
	if m.dialog == nil {
		t.Fatal("the menu is closed")
	}
	click(m, 2, 2) // the tree is below the dialog
	if m.dialog == nil || m.sel.Id != "db" {
		t.Fatal("a click on the tree while a dialog is open")
	}
	click(m, x, y)
	if n := node(t, m, "db"); m.dialog != nil || n.Status != rt.StatusFrozen {
		t.Errorf("the status is %s", rt.StatusName(n.Status))
	}

	press(t, m, "v")
	x, y = find(t, m, "[x] Only run nodes")
	click(m, x, y)
	if _, ok := m.dialog.(*menu); !ok || m.nav.onlyRun {
		t.Error("the check box")
	}
	was := m.dialog.(*menu).sel
	wheel(m, x, y, tea.MouseWheelUp)
	if got := m.dialog.(*menu).sel; got != was-1 {
		t.Errorf("the wheel went from %d to %d", was, got)
	}
	press(t, m, "o", "esc", "2")

	for _, c := range []struct {
		name string
		tab  tab
	}{{"Log", tabLog}, {"Vars", tabVars}, {"Envs", tabEnvs}, {"Properties", tabProperties}} {
		x, y = find(t, m, "  "+c.name)
		click(m, x+2, y)
		if m.detail.tab != c.tab {
			t.Errorf("%s is not shown, but tab %d", c.name, m.detail.tab)
		}
	}
	x, y = find(t, m, "Terminal")
	click(m, x, y)
	if m.detail.tab != tabTerminal {
		t.Errorf("tab %d is shown, not the terminal", m.detail.tab)
	}
}

// The numbers in the status line open their lists
func TestMouseInFooter(t *testing.T) {
	m := newTestModel(t, testTree, 100, 12)
	m.tree.Lock("test")
	node(t, m, "db").Status, node(t, m, "gate").Status = rt.StatusFailed, rt.StatusPaused
	m.tree.UnLock()
	for text, want := range map[string]string{"✗ 1 failed": "Failed", "! 1 paused": "Paused"} {
		x, y := find(t, m, text)
		click(m, x, y)
		if got := treeRows(t, m); !strings.HasPrefix(got, want) {
			t.Errorf("after a click on %q:\n%s", text, got)
		}
		click(m, x, y)
		if !m.nav.wholeTree() {
			t.Errorf("the second click on %q did not go back", text)
		}
	}
	click(m, 50, 11)
	if !m.nav.wholeTree() {
		t.Error("a click beside the numbers")
	}
}

// Narrow windows show one thing at a time
func TestMouseNarrow(t *testing.T) {
	m := newTestModel(t, testTree, 40, 10)
	addTerminal(m, node(t, m, "db"), "$ ")
	x, y := find(t, m, "Database")
	click(m, x, y)
	if m.sel.Id != "db" || m.inTerm {
		t.Errorf("%s is selected", m.sel.Id)
	}
	press(t, m, "enter")
	click(m, x, y)
	if m.sel.Id != "db" || !m.inTerm {
		t.Error("the click went to the tree behind the terminal")
	}
}
