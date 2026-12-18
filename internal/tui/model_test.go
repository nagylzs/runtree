package tui

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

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
	tree, _, _, err := app.LoadTree(path, config.RunArgs{MaxDepth: config.DefaultMaxDepth})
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
	"tab": {Code: tea.KeyTab}, "shift+tab": {Code: tea.KeyTab, Mod: tea.ModShift},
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
		"help": func() dialog { return &helpDialog{} },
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
	if !m.inTerm { // z goes into the terminal
		t.Error("the terminal has no focus")
	}
	press(t, m, "ctrl+g")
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
		for _, k := range []string{"q", "down", "o", "ctrl+c", "?", "z", "enter"} {
			press(t, m, k)
			if !m.inTerm || m.sel != db || m.dialog != nil || m.zoom || m.stopping {
				t.Fatalf("%s was a command", k)
			}
		}
		_ = term.Close()
	}
	if last := screen(t, m)[9]; !strings.Contains(last, "EXITED  Esc Tree") || strings.Contains(last, "TERMINAL") {
		t.Errorf("status line after the exit: %q", last)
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

// Esc goes to the process while it runs, then it leaves the terminal
func TestEscInTerminal(t *testing.T) {
	m := newTestModel(t, testTree, 100, 10)
	typed := &typedInput{}
	term := addTerminal(m, node(t, m, "db"), "$ ")
	term.Attach(typed)
	press(t, m, "down", "enter", "esc")
	typed.wait(t, "\x1b")
	if !m.inTerm {
		t.Fatal("Esc left the terminal of a running process")
	}
	// the terminal is closed only later
	m.terms.ProcStateChanged(m.sel, runner.ProcState{Pid: 1})
	if m.terms.exited(m.sel) {
		t.Error("the process runs")
	}
	m.terms.ProcStateChanged(m.sel, runner.ProcState{Pid: 1, Exited: true, ExitCode: 3})
	if last := screen(t, m)[9]; !strings.Contains(last, "EXITED") {
		t.Errorf("status line: %q", last)
	}
	if press(t, m, "esc"); m.inTerm || m.sel.Id != "db" {
		t.Errorf("after the exit: in the terminal %v, %s is selected", m.inTerm, m.sel.Id)
	}
	if addTerminal(m, m.sel, "$ "); m.terms.exited(m.sel) {
		t.Error("the new process has exited too")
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
	m.tree.Lock("test")
	node(t, m, "db").Status = rt.StatusRunning
	m.tree.UnLock()
	m.stopSince = time.Now().Add(-7*time.Second - spinInterval)
	last := screen(t, m)[9]
	if !strings.Contains(last, "Stopping (7 s), waiting for: Database") {
		t.Errorf("status line: %q", last)
	}
	m.stopSince = m.stopSince.Add(-spinInterval)
	if next := screen(t, m)[9]; next == last {
		t.Errorf("it does not move: %q", next)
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
	got := summary(m.tree, nil)
	stopped := summary(m.tree, []*rt.Node{node(t, m, "db"), node(t, m, "gate")})
	m.tree.RUnlock()
	if want := "Deploy: not finished (3 waiting, 1 frozen)"; got != want {
		t.Errorf("%q, want %q", got, want)
	}
	if want := "Deploy: not finished (2 waiting, 2 stopped by quitting)"; stopped != want {
		t.Errorf("%q, want %q", stopped, want)
	}
	root := m.tree.Root
	root.LockTree("test")
	defer root.UnLockTree()
	if _, err := root.PerformOp(rt.OpSkip, true, true, true, nil); err != nil {
		t.Fatal(err)
	}
	if got, want := summary(m.tree, m.tree.Nodes), "Deploy: "+rt.StatusName(root.Status); got != want {
		t.Errorf("%q, want %q", got, want)
	}
}

const listTree = `
tree:
  title: Upgrade
  par:
    - title: alpha
      seq:
        - {id: a1, title: backup, args: ["true"]}
        - {id: a2, title: upgrade, args: ["apt", "upgrade"]}
    - title: beta
      seq:
        - {id: b1, title: backup, args: ["true"]}
        - {id: b2, title: upgrade, args: ["apt", "upgrade"], status: frozen}
    - {id: last, title: Check, args: ["true"]}
`

func TestLists(t *testing.T) {
	m := newTestModel(t, listTree, 100, 14)
	press(t, m, "v", "w") // Waiting
	want := "Waiting                         (4)\n· backup  in alpha\n· upgrade  in alpha\n· backup  in beta\n· Check  in Upgrade"
	if got := treeRows(t, m); got != want {
		t.Errorf("the waiting nodes:\n%s\nwant\n%s", got, want)
	}
	if m.sel.Id != "a1" {
		t.Errorf("%s is selected, not the first one", m.sel.Id)
	}
	press(t, m, "down", "down")
	if m.sel.Id != "b1" {
		t.Errorf("%s is selected", m.sel.Id)
	}

	// the node leaves the list: it stays selected, and the next one is in its row
	m.startOp(m.sel, rt.OpSkip, false)
	m.Update(changedMsg{})
	if m.sel.Id != "b1" || strings.Contains(treeRows(t, m), "in beta") {
		t.Errorf("%s is selected in\n%s", m.sel.Id, treeRows(t, m))
	}
	press(t, m, "down")
	if m.sel.Id != "last" {
		t.Errorf("after down: %s", m.sel.Id)
	}

	// back to the tree, at the same node
	press(t, m, "up", "up", "esc")
	if !m.nav.wholeTree() || m.sel.Id != "a1" || !strings.Contains(treeRows(t, m), "  ▾ · alpha") {
		t.Errorf("%s is selected in the tree\n%s", m.sel.Id, treeRows(t, m))
	}

	// an empty list
	press(t, m, "!")
	if got := treeRows(t, m); !strings.HasPrefix(got, "Paused") || !strings.HasSuffix(got, "(0)") {
		t.Errorf("the paused nodes:\n%s", got)
	}
	press(t, m, "down", "up", "end", "home")
	if m.sel.Id != "a1" {
		t.Errorf("%s is selected from an empty list", m.sel.Id)
	}
	press(t, m, "!")
	if !m.nav.wholeTree() {
		t.Error("! did not go back to the tree")
	}

	// the lists with seq and par nodes too
	press(t, m, "v", "o", "w")
	if got := treeRows(t, m); m.nav.onlyRun || !strings.Contains(got, "alpha  in Upgrade") {
		t.Errorf("onlyRun is %v:\n%s", m.nav.onlyRun, got)
	}
}

func TestSearch(t *testing.T) {
	m := newTestModel(t, listTree, 100, 14)
	press(t, m, "/")
	for _, r := range "upgrade -alpha -q" { // q is not a command here
		press(t, m, string(r))
	}
	if m.stopping || m.dialog != nil || m.nav.search != "upgrade -alpha -q" {
		t.Fatalf("the search is %q", m.nav.search)
	}
	press(t, m, "backspace", "backspace")
	if got := treeRows(t, m); !strings.Contains(got, "upgrade") || strings.Contains(got, "backup") ||
		strings.Contains(got, "▸") {
		t.Errorf("found:\n%s", got)
	}
	if last := screen(t, m)[13]; !strings.HasPrefix(last, "/upgrade -alpha █") || !strings.Contains(last, "nodes found") {
		t.Errorf("status line: %q", last)
	}
	press(t, m, "enter", "end")
	if m.nav.searching || m.sel.Id != "b2" {
		t.Errorf("searching %v, %s is selected", m.nav.searching, m.sel.Id)
	}
	press(t, m, "esc")
	if got := treeRows(t, m); !m.nav.wholeTree() || m.sel.Id != "b2" || !strings.Contains(got, "* upgrade") {
		t.Errorf("after Esc, %s is selected:\n%s", m.sel.Id, got)
	}

	// in a list
	press(t, m, "v", "w", "/")
	for _, r := range "upgrade" {
		press(t, m, string(r))
	}
	if got := treeRows(t, m); !strings.Contains(got, "upgrade  in alpha") || strings.Contains(got, "backup") ||
		!strings.Contains(got, "(1)") && !strings.Contains(got, "(2)") {
		t.Errorf("found in the list:\n%s", got)
	}
	m.Update(tea.PasteMsg{Content: " nothing like this\nline 2"})
	if m.nav.search != "upgrade nothing like this" || !strings.Contains(screen(t, m)[13], "Not found") {
		t.Errorf("after pasting %q: %q", m.nav.search, screen(t, m)[13])
	}
	m.Update(tea.KeyPressMsg{Code: 'w', Mod: tea.ModCtrl})
	if m.nav.search != "upgrade nothing like " {
		t.Errorf("after Ctrl+W: %q", m.nav.search)
	}
	press(t, m, "esc") // only the search
	if m.nav.mode == 0 || m.nav.search != "" || m.nav.searching {
		t.Error("Esc left the list too")
	}
}

// The parents of the nodes that the search found are shown, but they are not found
func TestSearchParents(t *testing.T) {
	m := newTestModel(t, listTree, 100, 14)
	press(t, m, "/", "c", "h", "e", "c", "k")
	m.tree.RLock("test")
	lines := m.visibleLines()
	m.tree.RUnlock()
	if len(lines) != 2 || !lines[0].faded || lines[1].faded || found(lines) != 1 || m.sel.Id != "last" {
		t.Errorf("%+v, %s is selected", lines, m.sel.Id)
	}
	if v := m.View().Content; !strings.Contains(v, styleDim.Render("● Upgrade")) &&
		!strings.Contains(v, styleDim.Render("· Upgrade")) {
		t.Errorf("the parent is not gray: %q", v)
	}
	press(t, m, "up", "enter") // keep the search, on the parent
	press(t, m, "enter")       // shows a node without a terminal in the whole tree
	if !m.nav.wholeTree() {
		t.Error("the search is still there")
	}
}

// Text with line breaks is pasted after a confirmation, and Enter is not one
func TestPaste(t *testing.T) {
	m := newTestModel(t, testTree, 100, 12)
	db := node(t, m, "db")
	typed := &typedInput{}
	addTerminal(m, db, "$ ").Attach(typed)
	m.Update(tea.PasteMsg{Content: "in the tree"})
	press(t, m, "down", "enter")
	m.Update(tea.PasteMsg{Content: "one line"})
	if m.dialog != nil {
		t.Error("it asks for one line")
	}
	typed.wait(t, "one line")

	text := "echo \x1b[201~1\r\n\tsecond\n" + strings.Repeat("more\n", 30)
	m.Update(tea.PasteMsg{Content: text})
	got := strings.Join(screen(t, m), "\n")
	if !strings.Contains(got, "32 line(s)") || !strings.Contains(got, "  echo [201~1") || !strings.Contains(got, "more lines") {
		t.Errorf("the dialog:\n%s", got)
	}
	for _, size := range [][2]int{{45, 10}, {45, 7}, {30, 6}} { // the keys are always there
		m.Update(tea.WindowSizeMsg{Width: size[0], Height: size[1]})
		if got := strings.Join(screen(t, m), "\n"); !strings.Contains(got, "y paste   Esc cancel") ||
			!strings.Contains(got, "32 line(s)") || !strings.Contains(got, "more lines") {
			t.Errorf("the dialog in %v:\n%s", size, got)
		}
	}
	m.Update(tea.WindowSizeMsg{Width: 100, Height: 12})
	m.Update(tea.PasteMsg{Content: "another"})
	press(t, m, "enter", "q")
	if _, ok := m.dialog.(*pasteDialog); !ok {
		t.Fatal("the dialog is closed")
	}
	press(t, m, "esc")
	if m.dialog != nil || !m.inTerm {
		t.Error("Esc did not go back to the terminal")
	}
	m.Update(tea.PasteMsg{Content: "a\nb\n"})
	press(t, m, "Y")
	if m.dialog != nil {
		t.Error("the dialog is open")
	}
	typed.wait(t, "one linea\rb\r")

	_ = m.terms.get(db).Close()
	if m.Update(tea.PasteMsg{Content: "a\nb\n"}); m.dialog != nil {
		t.Error("it asks after the process has exited")
	}
}

// typedInput is a process that records its input
type typedInput struct {
	lock sync.Mutex
	text string
}

func (p *typedInput) Type(b []byte) error {
	p.lock.Lock()
	defer p.lock.Unlock()
	p.text += string(b)
	return nil
}

func (p *typedInput) Resize(int, int) error { return nil }

func (p *typedInput) wait(t *testing.T, want string) {
	t.Helper()
	got := ""
	for end := time.Now().Add(5 * time.Second); time.Now().Before(end); time.Sleep(time.Millisecond) {
		p.lock.Lock()
		got = p.text
		p.lock.Unlock()
		if got == want {
			return
		}
	}
	t.Errorf("the input is %q, want %q", got, want)
}

func TestHelp(t *testing.T) {
	for w := 60; w < 200; w++ { // the mark and the name of a status are not in two rows
		m := newTestModel(t, testTree, w, 80)
		press(t, m, "?")
		if got := strings.Join(screen(t, m), "\n"); !strings.Contains(got, "!\u00a0Paused") {
			t.Fatalf("%d columns:\n%s", w, got)
		}
	}
	m := newTestModel(t, testTree, 100, 10)
	press(t, m, "?")
	first := strings.Join(screen(t, m), "\n")
	press(t, m, "down", "down")
	if got := strings.Join(screen(t, m), "\n"); got == first || m.dialog == nil {
		t.Error("the help does not scroll")
	}
	press(t, m, "esc")
	if m.dialog != nil {
		t.Error("the help is open")
	}
}

// The question can be read and answered in a low window too
func TestQuitInSmallWindow(t *testing.T) {
	for h := 8; h < 24; h++ {
		m := newTestModel(t, testTree, 60, h)
		press(t, m, "q")
		got := strings.Join(screen(t, m), "\n")
		for _, want := range []string{"Quit", "how much is", "> █", "Esc stay"} {
			if !strings.Contains(got, want) {
				t.Errorf("%d rows, no %q:\n%s", h, want, got)
				break
			}
		}
	}
}
