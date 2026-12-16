package tui

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/nagylzs/runtree/internal/app"
	"github.com/nagylzs/runtree/internal/config"
	"github.com/nagylzs/runtree/internal/rt"
	"github.com/nagylzs/runtree/internal/runner"
	"github.com/nagylzs/runtree/internal/vterm"
)

const testTree = `
tree:
  title: Deploy
  expanded: true
  par:
    - {id: db, title: Database, args: ["true"], provides: [database]}
    - id: web
      title: "Web\nservers"
      seq:
        - {id: web1, title: First, args: ["true"]}
        - {id: web2, title: Second, args: ["true"]}
    - {id: gate, title: Gate, args: ["true"], status: frozen}
`

// newTestModel loads a tree whose scheduler does not run
func newTestModel(t *testing.T, source string, w, h int) *model {
	t.Helper()
	path := filepath.Join(t.TempDir(), "test.rt.yaml")
	if err := os.WriteFile(path, []byte(source), 0o600); err != nil {
		t.Fatal(err)
	}
	tree, _, _, err := app.LoadTree(path, "", config.DefaultMaxDepth)
	if err != nil {
		t.Fatal(err)
	}
	m := newModel(tree, "ctrl+g", false)
	tree.SetTerminalHelper(m.terms)
	tree.SetOutputRecorder(m.terms)
	tree.SetNoTerminal()
	m.started = true
	m.Update(tea.WindowSizeMsg{Width: w, Height: h})
	return m
}

func node(t *testing.T, m *model, id string) *rt.Node {
	t.Helper()
	for _, n := range m.tree.Nodes {
		if n.Id == id {
			return n
		}
	}
	t.Fatalf("no node %s", id)
	return nil
}

var testKeys = map[string]tea.KeyPressMsg{
	"up": {Code: tea.KeyUp}, "down": {Code: tea.KeyDown}, "left": {Code: tea.KeyLeft}, "right": {Code: tea.KeyRight},
	"home": {Code: tea.KeyHome}, "end": {Code: tea.KeyEnd}, "enter": {Code: tea.KeyEnter}, "esc": {Code: tea.KeyEscape},
	"space": {Code: tea.KeySpace, Text: " "}, "pgup": {Code: tea.KeyPgUp}, "pgdown": {Code: tea.KeyPgDown},
	"shift+pgup": {Code: tea.KeyPgUp, Mod: tea.ModShift}, "backspace": {Code: tea.KeyBackspace},
	"ctrl+g": {Code: 'g', Mod: tea.ModCtrl}, "ctrl+c": {Code: 'c', Mod: tea.ModCtrl},
}

// press presses keys, and returns the command of the last one
func press(t *testing.T, m *model, keys ...string) (cmd tea.Cmd) {
	t.Helper()
	for _, k := range keys {
		msg, ok := testKeys[k]
		if !ok {
			msg = tea.KeyPressMsg{Code: []rune(k)[0], Text: k}
		}
		_, cmd = m.Update(msg)
	}
	return cmd
}

// screen returns the rows of the view without their styles, all of them must fit the window
func screen(t *testing.T, m *model) []string {
	t.Helper()
	rows := strings.Split(m.View().Content, "\n")
	if len(rows) != m.h {
		t.Errorf("%d rows in a window of %d", len(rows), m.h)
	}
	for i, r := range rows {
		if w := ansi.StringWidth(r); w != m.w {
			t.Errorf("row %d is %d wide in a window of %d: %q", i, w, m.w, r)
		}
		rows[i] = strings.TrimRight(ansi.Strip(r), " ")
	}
	return rows
}

// treeRows returns the rows of the tree, next to the terminal
func treeRows(t *testing.T, m *model) string {
	t.Helper()
	var rows []string
	for _, r := range screen(t, m)[:m.h-footerRows] {
		left, _, _ := strings.Cut(r, "│")
		if left = strings.TrimRight(left, " "); left != "" {
			rows = append(rows, left)
		}
	}
	return strings.Join(rows, "\n")
}

func TestTree(t *testing.T) {
	m := newTestModel(t, testTree, 100, 12)
	want := "▾ · Deploy\n    · Database\n  ▸ · Web servers\n    * Gate"
	if got := treeRows(t, m); got != want {
		t.Errorf("the tree is\n%s\nwant\n%s", got, want)
	}
	for _, c := range []struct{ keys, sel string }{
		{"down down", "web"},
		{"right down down", "web2"},
		{"left", "web"},   // to the parent
		{"left up", "db"}, // collapsed, then up
		{"end", "gate"},
		{"down", "gate"},
		{"home", m.tree.Root.Id},
		{"up", m.tree.Root.Id},
		{"j j enter j", "web1"}, // Enter expands a node without a terminal
		{"k enter j", "gate"},
	} {
		press(t, m, strings.Fields(c.keys)...)
		if m.sel.Id != c.sel {
			t.Errorf("%s: %s is selected, want %s", c.keys, m.sel.Id, c.sel)
		}
		screen(t, m)
	}
}

// The selected node is always on the screen, also when its parent is collapsed
func TestSelectionVisible(t *testing.T) {
	var b strings.Builder
	b.WriteString("tree:\n  expanded: true\n  seq:\n")
	for i := range 50 {
		fmt.Fprintf(&b, "    - {title: node%d, args: [\"true\"]}\n", i)
	}
	m := newTestModel(t, b.String(), 100, 12)
	press(t, m, "end")
	if got := treeRows(t, m); !strings.HasSuffix(got, "node49") || strings.Contains(got, "node38\n") {
		t.Errorf("the end of the tree:\n%s", got)
	}
	m.Update(tea.KeyPressMsg{Code: 'b', Mod: tea.ModCtrl})
	if m.sel.DisplayLabel() != "node38" || !strings.Contains(treeRows(t, m), "node38") {
		t.Errorf("a page up: %s", m.sel.DisplayLabel())
	}
	m.Update(tea.WindowSizeMsg{Width: 100, Height: 4})
	if got := treeRows(t, m); !strings.Contains(got, "node38") {
		t.Errorf("after a resize:\n%s", got)
	}
	m.tree.Lock("test")
	m.tree.Root.Expanded = false // as collapse_on_finished does it
	m.tree.UnLock()
	m.Update(changedMsg{})
	if m.sel != m.tree.Root {
		t.Errorf("%s is selected below a collapsed node", m.sel.DisplayLabel())
	}
}

// The view fits windows of any size, with the dialogs too
func TestWindowSizes(t *testing.T) {
	m := newTestModel(t, testTree, 100, 12)
	dialogs := map[string]func() dialog{
		"none": func() dialog { return nil },
		"help": func() dialog { return helpDialog{} },
		"quit": func() dialog { return newQuitDialog() },
		"ops":  func() dialog { return newOpMenu(node(t, m, "gate")) },
		"signals": func() dialog {
			return newSignalMenu(m.tree.Root, true)
		},
	}
	for name, d := range dialogs {
		m.dialog = d()
		for _, size := range [][2]int{{1, 1}, {1, 5}, {5, 2}, {20, 3}, {59, 10}, {60, 10}, {80, 24}, {300, 80}} {
			m.Update(tea.WindowSizeMsg{Width: size[0], Height: size[1]})
			for _, m.zoom = range []bool{true, false} {
				screen(t, m)
			}
		}
		if t.Failed() {
			t.Fatalf("dialog %s", name)
		}
	}
}

// A narrow window, or zoom, shows the tree or the terminal
func TestOneThingAtATime(t *testing.T) {
	m := newTestModel(t, testTree, 50, 10)
	addTerminal(m, node(t, m, "db"), "hello")
	if got := strings.Join(screen(t, m), "\n"); strings.Contains(got, "│") || !strings.Contains(got, "Gate") {
		t.Errorf("the tree:\n%s", got)
	}
	press(t, m, "down", "enter")
	if got := strings.Join(screen(t, m), "\n"); !strings.Contains(got, "hello") || strings.Contains(got, "Gate") {
		t.Errorf("the terminal:\n%s", got)
	}
	m.Update(tea.WindowSizeMsg{Width: 120, Height: 10})
	if got := strings.Join(screen(t, m), "\n"); !strings.Contains(got, "hello") || !strings.Contains(got, "Gate") {
		t.Errorf("both:\n%s", got)
	}
	press(t, m, "ctrl+g", "z")
	if w, h := m.terminalSize(); w != 120 || h != 7 {
		t.Errorf("the zoomed terminal is %dx%d", w, h)
	}
	if got := strings.Join(screen(t, m), "\n"); !strings.Contains(got, "Frozen") { // the status is in the rows too
		t.Errorf("the zoomed tree:\n%s", got)
	}
}

// addTerminal gives a terminal to a node without starting it
func addTerminal(m *model, n *rt.Node, output string) *vterm.Terminal {
	n.ClientArgs = &runner.CmdArgs{InitialPtySize: m.terms.GetWinSize()}
	term := m.terms.NodeOutput(n, 1).(*vterm.Terminal)
	_, _ = term.Write([]byte(output))
	m.Update(changedMsg{})
	return term
}

// While the user types into the terminal, no key is a command of the tree, also after the process has exited
func TestTerminalFocus(t *testing.T) {
	m := newTestModel(t, testTree, 100, 10)
	press(t, m, "ctrl+g")
	if m.inTerm {
		t.Error("a node without a terminal has the focus")
	}
	if last := screen(t, m)[9]; !strings.Contains(last, "no terminal") {
		t.Errorf("status line: %q", last)
	}
	db := node(t, m, "db")
	term := addTerminal(m, db, strings.Repeat("line\r\n", 30)+"$ ")
	press(t, m, "down", "enter")
	if c := m.View().Cursor; c == nil || c.X != m.treeWidth()+1+2 || c.Y != headerRows+6 {
		t.Errorf("cursor: %+v", c)
	}
	press(t, m, "shift+pgup")
	if term.Scrolled() == 0 || m.View().Cursor != nil {
		t.Error("Shift+PgUp did not scroll")
	}
	press(t, m, "a")
	if term.Scrolled() != 0 {
		t.Error("typing did not scroll to the end")
	}
	for range 2 {
		for _, k := range []string{"q", "down", "o", "ctrl+c", "?", "z"} {
			press(t, m, k)
			if !m.inTerm || m.sel != db || m.dialog != nil || m.zoom || m.stopping {
				t.Fatalf("%s was a command", k)
			}
		}
		_ = term.Close()
	}
	press(t, m, "pgup") // nothing else needs it now
	if term.Scrolled() == 0 {
		t.Error("PgUp did not scroll after the exit")
	}
	press(t, m, "ctrl+g", "down")
	if m.inTerm || m.sel == db {
		t.Error("the focus key did not leave the terminal")
	}
}

func TestOperations(t *testing.T) {
	m := newTestModel(t, testTree, 100, 14)
	gate := node(t, m, "gate")
	press(t, m, "end", "o")
	if got := strings.Join(screen(t, m), "\n"); !strings.Contains(got, "t Thaw") || strings.Contains(got, "Freeze") {
		t.Errorf("the operations of a frozen node:\n%s", got)
	}
	press(t, m, "esc")
	if m.dialog != nil || gate.Status != rt.StatusFrozen {
		t.Error("Esc did not cancel")
	}
	press(t, m, "o", "t")
	if m.dialog != nil || gate.Status != rt.StatusWaiting {
		t.Errorf("after Thaw: %s", rt.StatusName(gate.Status))
	}
	press(t, m, "home", "space", "F") // all the nodes below
	if gate.Status != rt.StatusFrozen || node(t, m, "web2").Status != rt.StatusFrozen {
		t.Error("Freeze all did not freeze the nodes")
	}
}

// Resetting a node that provides a resource asks what to unprovide, Enter cancels it
func TestUnprovide(t *testing.T) {
	m := newTestModel(t, testTree, 100, 20)
	db := node(t, m, "db")
	db.LockTree("test")
	_, err := db.PerformOp(rt.OpSkip, true, false, true, nil)
	db.UnLockTree()
	if err != nil {
		t.Fatal(err)
	}
	if m.dialog = m.startOp(db, rt.OpResetToWaiting, false); m.dialog == nil {
		t.Fatal("no question")
	}
	press(t, m, "enter")
	if m.dialog != nil || db.Status != rt.StatusSkipped {
		t.Error("Enter did not cancel")
	}
	m.dialog = m.startOp(db, rt.OpResetToWaiting, false)
	if got := strings.Join(screen(t, m), "\n"); !strings.Contains(got, "[x] database") {
		t.Errorf("the dialog:\n%s", got)
	}
	press(t, m, "home", "space")
	if got := strings.Join(screen(t, m), "\n"); !strings.Contains(got, "[ ] database") {
		t.Errorf("unchecked:\n%s", got)
	}
	press(t, m, "end", "enter")
	if m.dialog != nil || db.Status != rt.StatusWaiting {
		t.Errorf("not reset: %s", rt.StatusName(db.Status))
	}
}

// Quitting with unfinished nodes needs the answer of the addition
func TestQuit(t *testing.T) {
	m := newTestModel(t, testTree, 100, 20)
	press(t, m, "q")
	d, ok := m.dialog.(*quitDialog)
	if !ok {
		t.Fatal("no confirmation")
	}
	if got := strings.Join(screen(t, m), "\n"); !strings.Contains(got, fmt.Sprintf("%d + %d", d.a, d.b)) {
		t.Errorf("the dialog:\n%s", got)
	}
	if press(t, m, "q", "y", "enter"); m.stopping || m.dialog == nil {
		t.Error("stopped without the answer")
	}
	if press(t, m, "1", "enter"); m.stopping || !strings.Contains(strings.Join(screen(t, m), "\n"), "Wrong answer") {
		t.Error("a wrong answer is not told")
	}
	if press(t, m, "2"); strings.Contains(strings.Join(screen(t, m), "\n"), "Wrong answer") {
		t.Error("the next answer is told to be wrong")
	}
	m.Update(quitMsg{}) // e.g. SIGINT, the dialog stays
	if m.dialog != d {
		t.Error("another dialog")
	}
	press(t, m, "esc")
	if m.dialog != nil || m.stopping {
		t.Error("Esc did not cancel")
	}
	press(t, m, "ctrl+c")
	d = m.dialog.(*quitDialog)
	answer := strings.Split(fmt.Sprint(d.a+d.b), "")
	cmd := press(t, m, append([]string{"9", "backspace"}, append(answer, "enter")...)...)
	// the command is not run: it stops the local runner of the other tests too, TestRunInTerminal is about it
	if !m.stopping || cmd == nil {
		t.Error("the answer did not stop it")
	}
}

// SIGTERM does not ask
func TestStop(t *testing.T) {
	m := newTestModel(t, testTree, 100, 20)
	_, cmd := m.Update(stopMsg{143})
	if !m.stopping || m.exitCode != 143 || cmd == nil {
		t.Errorf("stopping %v, exit code %d", m.stopping, m.exitCode)
	}
	if _, cmd = m.Update(stopMsg{1}); m.exitCode != 143 {
		t.Error("stopped twice")
	}
}

func TestExitOnFinish(t *testing.T) {
	m := newTestModel(t, testTree, 120, 20)
	m.exitOnFinish = true
	m.tickExit()
	if m.exitIn != -1 {
		t.Error("a countdown before the end")
	}
	root := m.tree.Root
	root.LockTree("test")
	_, err := root.PerformOp(rt.OpSkip, true, true, true, nil)
	root.UnLockTree()
	if err != nil || !rt.StatusFinished(root.Status) {
		t.Fatalf("%s, %v", rt.StatusName(root.Status), err)
	}
	m.tickExit()
	if last := screen(t, m)[19]; !strings.Contains(last, "exits in 10 seconds") {
		t.Errorf("status line: %q", last)
	}
	press(t, m, "q") // only stops the countdown
	if m.exitIn != -1 || m.stopping {
		t.Error("the key did not stop the countdown")
	}
	m.countdown.Stay = false
	for range 11 {
		m.tickExit()
	}
	if !m.stopping {
		t.Error("it does not exit")
	}
}

func TestCheckFocusKey(t *testing.T) {
	for k, want := range map[string]string{"ctrl+g": "ctrl+g", "Ctrl+]": "ctrl+]", "F12": "f12", "f1": "f1",
		"": "", "g": "", "ctrl+c": "", "ctrl+m": "", "ctrl+": "", "f13": "", "f0": "", "f1x": "", "ctrl+gg": ""} {
		got, err := CheckFocusKey(k)
		if got != want || (err == nil) != (want != "") {
			t.Errorf("%q: %q, %v", k, got, err)
		}
	}
}

func TestHeldLog(t *testing.T) {
	var l heldLog
	var out bytes.Buffer
	_, _ = l.Write([]byte("one\ntwo\n"))
	l.print(&out)
	l.print(&out) // only once
	if out.String() != "one\ntwo\n" {
		t.Errorf("%q", out.String())
	}
	out.Reset()
	for i := range 100000 {
		_, _ = fmt.Fprintf(&l, "line %d\n", i)
	}
	l.print(&out)
	lines := strings.Split(strings.TrimSpace(out.String()), "\n")
	if out.Len() > 3*maxHeldLog || lines[len(lines)-1] != "line 99999" || !strings.HasPrefix(lines[0], "(") ||
		!strings.HasPrefix(lines[1], "line ") {
		t.Errorf("%d bytes, %q %q", out.Len(), lines[:2], lines[len(lines)-1])
	}
}

// The status line tells what quitting waits for, also when the processes have exited already
func TestStoppingText(t *testing.T) {
	m := newTestModel(t, testTree, 100, 10)
	m.stopping = true
	if last := screen(t, m)[9]; !strings.Contains(last, "closing the connections") {
		t.Errorf("status line: %q", last)
	}
}

// A message disappears at the next key
func TestMessage(t *testing.T) {
	m := newTestModel(t, testTree, 100, 10)
	m.show("a\nmessage")
	if last := screen(t, m)[9]; !strings.Contains(last, "a message") {
		t.Errorf("status line: %q", last)
	}
	press(t, m, "down")
	if last := screen(t, m)[9]; strings.Contains(last, "message") {
		t.Errorf("status line after a key: %q", last)
	}
}

// A description that does not fit is shown below the menu
func TestMenuDetail(t *testing.T) {
	m := newTestModel(t, testTree, 100, 20)
	long := strings.Repeat("word ", 30) + "end"
	m.dialog = &menu{title: "Menu", items: []menuItem{{label: "One", detail: long}, {label: "Two", detail: "short"}}}
	if got := strings.Join(screen(t, m), "\n"); !strings.Contains(got, "…") || !strings.Contains(got, "end") {
		t.Errorf("the long description:\n%s", got)
	}
	press(t, m, "down")
	if got := strings.Join(screen(t, m), "\n"); strings.Contains(got, "end") {
		t.Errorf("the short description:\n%s", got)
	}
}

func TestSummary(t *testing.T) {
	m := newTestModel(t, testTree, 100, 10)
	m.tree.RLock("test")
	got := summary(m.tree)
	m.tree.RUnlock()
	if want := "Deploy: not finished (3 waiting, 1 frozen)"; got != want {
		t.Errorf("%q, want %q", got, want)
	}
	root := m.tree.Root
	root.LockTree("test")
	defer root.UnLockTree()
	if _, err := root.PerformOp(rt.OpSkip, true, true, true, nil); err != nil {
		t.Fatal(err)
	}
	if got, want := summary(m.tree), "Deploy: "+rt.StatusName(root.Status); got != want {
		t.Errorf("%q, want %q", got, want)
	}
}
