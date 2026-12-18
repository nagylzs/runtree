package nodeview

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/nagylzs/runtree/internal/app"
	"github.com/nagylzs/runtree/internal/config"
	"github.com/nagylzs/runtree/internal/rt"
	"github.com/nagylzs/runtree/internal/runner"
)

// noTerminal is the terminal helper of the tests: they start no processes
type noTerminal struct{}

func (noTerminal) GetWinSize() runner.WinSize                  { return runner.WinSize{Cols: 80, Rows: 24} }
func (noTerminal) AfterPtyStarted(*rt.Node)                    {}
func (noTerminal) ProcStateChanged(*rt.Node, runner.ProcState) {}
func (noTerminal) OnNodeChanged(*rt.Node, rt.Status, bool)     {}
func (noTerminal) OnClientError(bool, *rt.Node, runner.Error)  {}
func (noTerminal) OnInternalError(string)                      {}

// loadTree loads a tree, its scheduler does not run
func loadTree(t *testing.T, source string) *rt.Tree {
	t.Helper()
	path := filepath.Join(t.TempDir(), "test.rt.yaml")
	if err := os.WriteFile(path, []byte(source), 0o600); err != nil {
		t.Fatal(err)
	}
	tree, _, _, err := app.LoadTree(path, config.RunArgs{MaxDepth: config.DefaultMaxDepth})
	if err != nil {
		t.Fatal(err)
	}
	tree.SetTerminalHelper(noTerminal{})
	return tree
}

const testTree = `
tree:
  id: deploy
  title: Deploy
  seq:
    - id: db
      title: Create the database
      args: ["true"]
      provides: [database]
    - id: web
      args: ["echo", "hello world"]
      requires: [database]
`

// node returns a node of the tree by its id
func node(t *testing.T, tree *rt.Tree, id string) *rt.Node {
	t.Helper()
	for _, n := range tree.Nodes {
		if n.Id == id {
			return n
		}
	}
	t.Fatalf("there is no node %s", id)
	return nil
}

func rowOf(n *rt.Node) (Row, string) {
	n.RLockTree("test")
	defer n.RUnlockTree()
	return NewRow(n), StatusText(n)
}

func TestNewRow(t *testing.T) {
	tree := loadTree(t, testTree)
	root, web := node(t, tree, "deploy"), node(t, tree, "web")

	row, _ := rowOf(root)
	if row.Title != "Deploy" || !row.HasChild || row.HasTerm || row.Elapsed != "" || row.Status != rt.StatusWaiting {
		t.Errorf("the root: %+v", row)
	}
	row, _ = rowOf(web)
	if !strings.HasPrefix(row.Title, "echo") || row.HasChild || row.StatusText == "" || row.Tooltip == "" {
		t.Errorf("a run node without a title: %+v", row)
	}

	if err := PerformOp(web, rt.OpFreeze, false, nil); err != nil {
		t.Fatal(err)
	}
	row, status := rowOf(web)
	if row.Status != rt.StatusFrozen || !strings.HasPrefix(row.StatusText, "Frozen") ||
		!strings.HasPrefix(status, "Frozen") {
		t.Errorf("a frozen node: %+v, %q", row, status)
	}
}

// The details of the status: in the row and in the header of the selected node
func TestStatusDetails(t *testing.T) {
	tree := loadTree(t, testTree)
	root, db := node(t, tree, "deploy"), node(t, tree, "db")
	root.Status, root.SchedulerMessage, root.NProc, root.MaxProc = rt.StatusRunning, "", 2, 3
	db.Status, db.TimedOut, db.SchedulerMessage = rt.StatusFailed, true, ""
	for _, tc := range []struct {
		node        *rt.Node
		row, header string
	}{
		{db, "Failed, timed out", "Failed, timed out"},
		{root, "Running (2/3), 1 failed", "Running, 1 failed"},
	} {
		row, header := rowOf(tc.node)
		if row.StatusText != tc.row || header != tc.header {
			t.Errorf("%s: %q, %q; want %q, %q", tc.node.Id, row.StatusText, header, tc.row, tc.header)
		}
	}
	root.MaxProc = -1
	if row, _ := rowOf(root); row.StatusText != "Running (2), 1 failed" {
		t.Errorf("without max_proc: %q", row.StatusText)
	}
}

// The log of a node shows the events of the node and of the nodes below it, the root the ones of the tree too
func TestLogShows(t *testing.T) {
	tree := loadTree(t, testTree)
	root, db, web := node(t, tree, "deploy"), node(t, tree, "db"), node(t, tree, "web")
	for _, tc := range []struct {
		name  string
		entry rt.LogEntry
		node  *rt.Node
		want  bool
	}{
		{"its own event", rt.LogEntry{Node: db}, db, true},
		{"of a node below", rt.LogEntry{Node: db}, root, true},
		{"of a sibling", rt.LogEntry{Node: db}, web, false},
		{"of the parent", rt.LogEntry{Node: root}, db, false},
		{"of the tree, in the root", rt.LogEntry{}, root, true},
		{"of the tree, in a node", rt.LogEntry{}, db, false},
	} {
		if got := LogShows(tc.entry, tc.node); got != tc.want {
			t.Errorf("%s: %v", tc.name, got)
		}
	}
}

func TestElapsedText(t *testing.T) {
	const s = time.Second
	for _, c := range []struct {
		elapsed, total time.Duration
		active         bool
		want           string
	}{
		{0, 0, true, ""},
		{68 * s, 67 * s, true, "01:08"}, // the total is a cycle behind
		{68 * s, 66900 * time.Millisecond, true, "01:08"},
		{68 * s, 136 * s, true, "01:08 tot=02:16  ×2.0"},
		{68 * s, 66 * s, false, "01:08 tot=01:06  ×1.0"}, // e.g. it waited for a lock
		{68 * s, 68 * s, false, "01:08"},
	} {
		if got := elapsedText(c.elapsed, c.total, c.active); got != c.want {
			t.Errorf("%v, %v, %v: %q, want %q", c.elapsed, c.total, c.active, got, c.want)
		}
	}
}
