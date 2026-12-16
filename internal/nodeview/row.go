// Package nodeview is what the frontends of runtree show about the nodes, without a GUI toolkit: the texts of the rows
// and the properties, the lists of the nodes by status, the search, and the manual operations with their messages.
package nodeview

import (
	"fmt"
	"time"

	"github.com/nagylzs/runtree/internal/rt"
)

// Row is what the row of a node shows in the tree and in the lists
type Row struct {
	Title      string
	Status     rt.Status
	StatusText string // the status with its details, e.g. "Running (2/3), 1 failed"
	Tooltip    string // explains the status
	TypeName   string
	Elapsed    string // empty: it was not started
	HasTerm    bool   // its process was started, it has a terminal
	HasChild   bool
	Expanded   bool
}

// NewRow returns the row of a node. It must be called with the tree locked.
func NewRow(node *rt.Node) Row {
	pid := 0
	if node.Client != nil {
		pid = node.Client.LastState().Pid
	}
	r := Row{
		Title:    node.DisplayLabel(),
		Status:   node.Status,
		Tooltip:  rt.StatusDescription(node.Status),
		TypeName: rt.TypeName(node.Type),
		HasTerm:  pid != 0,
		HasChild: node.HasChild(),
		Expanded: node.Expanded,
	}

	sn := rt.StatusName(node.Status)
	if node.TimedOut {
		sn += ", timed out"
	}
	if node.Type == rt.TypeRun && node.Starting(true) {
		sn += ", connecting"
	}
	if node.SchedulerMessage != "" {
		sn += ", " + node.SchedulerMessage
	}
	if pid > 0 {
		sn += fmt.Sprintf(" PID=%d", pid)
	} else if node.NProc > 0 {
		if node.MaxProc > 0 {
			sn += fmt.Sprintf(" (%d/%d)", node.NProc, node.MaxProc)
		} else {
			sn += fmt.Sprintf(" (%d)", node.NProc)
		}
	}
	r.StatusText = sn + problemsText(node)

	elapsed, total := node.CalcElapsed()
	if node.Type == rt.TypeRun {
		total = elapsed // it has one process
	}
	r.Elapsed = elapsedText(elapsed, total, rt.StatusActive(node.Status))
	return r
}

// elapsedText is the elapsed time of a node, and the total time of the processes below it when it is different. While
// the node is active, the total is up to a scheduler cycle (a second) behind: a difference that small is not shown, the
// total would appear and disappear every second.
func elapsedText(elapsed, total time.Duration, active bool) string {
	if elapsed == 0 {
		return ""
	}
	same := time.Second
	if active {
		same = 2 * time.Second
	}
	if (elapsed - total).Abs() < same {
		return FormatDuration(elapsed)
	}
	return fmt.Sprintf("%s tot=%s  ×%.1f", FormatDuration(elapsed), FormatDuration(total),
		float64(total)/float64(elapsed))
}

// StatusText is the status of the selected node with its details, e.g. "Failed, timed out". It must be called with the
// tree locked.
func StatusText(node *rt.Node) string {
	st := rt.StatusName(node.Status)
	if node.TimedOut {
		st += ", timed out"
	}
	if node.SchedulerMessage != "" {
		st += ", " + node.SchedulerMessage
	}
	return st + problemsText(node)
}

// problemsText tells why an unfinished seq or par node is stopped, or how many run nodes failed below it, e.g.
// ", 2 failed"; or it is ""
func problemsText(node *rt.Node) string {
	if !node.HasChild() || rt.StatusFinished(node.Status) {
		return ""
	}
	if stopped := node.Stopped(true); stopped != "" {
		return ", " + stopped // the paused nodes tell the failures
	}
	if failed := node.FailedRunNodes(true); failed > 0 {
		return fmt.Sprintf(", %d failed", failed)
	}
	return ""
}

// LogShows tells if the entry is shown in the log of the node: the events of the node and of the nodes below it,
// and for the root node the events of the tree too
func LogShows(e rt.LogEntry, node *rt.Node) bool {
	if e.Node == nil {
		return node.Parent == nil
	}
	return e.Node == node || node.ParentOf(e.Node)
}
