package tui

import (
	"strings"
	"testing"

	"github.com/nagylzs/runtree/internal/rt"
)

// The menu of the status line shows as many items as there is room for, the first ones and the keys always
func TestBar(t *testing.T) {
	m := newTestModel(t, testTree, 130, 12)
	last := func() string { return screen(t, m)[m.h-1] }
	all := "Enter Terminal  o Operations  z Full screen  / Search  Tab Details  v Lists  q Quit  m Mouse  ? Keys"
	if got := last(); got != all {
		t.Errorf("%q, want %q", got, all)
	}
	for w := 10; w < 130; w++ {
		m.w = w
		got := last()
		if w >= 24 && (!strings.HasPrefix(got, "Enter Terminal") || !strings.HasSuffix(got, "? Keys")) {
			t.Errorf("%d columns: %q", w, got)
		}
		if strings.Contains(got, "…") {
			t.Errorf("an item is cut in %d columns: %q", w, got)
		}
	}
	m.w = 130

	press(t, m, "down", "2")
	if got := last(); !strings.HasPrefix(got, "Esc Back  Tab Next  a All  o Operations") {
		t.Errorf("in the properties: %q", got)
	}
	press(t, m, "esc", "!")
	if got := last(); !strings.HasPrefix(got, "Esc Tree  Enter Terminal") {
		t.Errorf("in a list: %q", got)
	}
}

func TestClickBar(t *testing.T) {
	m := newTestModel(t, testTree, 130, 12)
	addTerminal(m, node(t, m, "db"), "$ ")
	press(t, m, "down")
	on := func(text string) {
		t.Helper()
		row := []rune(screen(t, m)[m.h-1])
		i := strings.Index(string(row), text)
		if i < 0 {
			t.Fatalf("no %q in %q", text, string(row))
		}
		click(m, len([]rune(string(row)[:i])), m.h-1)
	}
	on("o Operations")
	if m.dialog == nil {
		t.Error("no operations")
	}
	press(t, m, "esc")
	on("Search")
	if !m.nav.searching {
		t.Error("no search")
	}
	press(t, m, "esc")

	// the keys that the menu shows in the terminal, while the process runs and after it has exited
	press(t, m, "enter")
	if got := screen(t, m)[m.h-1]; !strings.Contains(got, "TERMINAL  Ctrl+G Tree  Ctrl+G z Full screen") {
		t.Errorf("in the terminal: %q", got)
	}
	if press(t, m, "ctrl+g", "z"); !m.zoom || !m.inTerm {
		t.Errorf("Ctrl+G z: zoom %v, in the terminal %v", m.zoom, m.inTerm)
	}
	if press(t, m, "ctrl+g", "z"); m.zoom {
		t.Error("Ctrl+G z did not go back")
	}
	press(t, m, "enter")
	_ = m.terms.get(m.sel).Close()
	if got := screen(t, m)[m.h-1]; !strings.Contains(got, "EXITED  Esc Tree  s Save  Esc z Full screen") {
		t.Errorf("after the exit: %q", got)
	}
	if press(t, m, "esc", "z"); !m.zoom || !m.inTerm {
		t.Errorf("Esc z: zoom %v, in the terminal %v", m.zoom, m.inTerm)
	}
	press(t, m, "esc", "z")
	addTerminal(m, m.sel, "$ ")

	// full screen and back with the mouse
	on("Full screen")
	if !m.zoom || !m.inTerm || m.split() {
		t.Errorf("zoom %v, in the terminal %v", m.zoom, m.inTerm)
	}
	on("Split")
	if m.zoom || !m.inTerm || !m.split() {
		t.Errorf("after Split: zoom %v, in the terminal %v", m.zoom, m.inTerm)
	}
	on("Ctrl+G")
	if m.inTerm {
		t.Error("the focus is in the terminal")
	}

	// nothing can be clicked where a message is shown
	m.show(strings.Repeat("message ", 10))
	m.View()
	click(m, 16, m.h-1)
	if m.dialog != nil {
		t.Error("a hidden item was clicked")
	}
}

// In a narrow terminal, how to leave it is the last thing that is left out
func TestBarInNarrowTerminal(t *testing.T) {
	for w := 30; w < 100; w++ {
		m := newTestModel(t, testTree, w, 12)
		addTerminal(m, node(t, m, "db"), "$ ")
		m.tree.Lock("test")
		node(t, m, "gate").Status, node(t, m, "web").Status = rt.StatusFailed, rt.StatusPaused
		m.tree.UnLock()
		press(t, m, "down", "enter")
		if got := screen(t, m)[m.h-1]; !strings.Contains(got, "Ctrl+G Tree") {
			t.Errorf("%d columns: %q", w, got)
		}
	}
}
