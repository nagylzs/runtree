package rt

import (
	"context"
	"slices"
	"strings"
	"time"

	"github.com/nagylzs/runtree/internal/runner"
)

// updateStatusesDown updates the status for the node and all of its sub-nodes
// It is called periodically by the scheduler, it will never trigger a new schedule.
// It must be called in locked state.
// Also see https://gitlab.mess.hu/devops/runtree#node-states
func (n *Node) updateStatusesDown(locked bool) {
	if !locked {
		panic("must be called in locked state")
	}

	for _, c := range n.Nodes {
		c.updateStatusesDown(locked)
	}
	n.updateStatus(locked)
}

// UpdateStatusesUp updates the status for the node and all of its parents
// It must be called in locked state.
// It is called when the pty server sends a process state change event.
// If at least one node changes status, then it triggers a single new schedule.
func (n *Node) updateStatusesUp(locked bool) {
	if !locked {
		panic("must be called in locked state")
	}

	changed, t := false, n.Tree
	for n != nil {
		statusChanged, _ := n.updateStatus(locked)
		if statusChanged {
			changed = true
		}
		n = n.Parent
	}
	if changed {
		t.Awake()
	}
}

// updateStatus updates Node.Status to reflect its current state, returns true if the status was changed
// It **must** be called from updateStatusesDown **after** calling on its sub-nodes
// This method **must not** alter the statuses of its children.
// This method **may** perform operations on its siblings.
// This method **may** alter the Expanded property of the node.
func (n *Node) updateStatus(locked bool) (statusChanged bool, expandedChanged bool) {
	if !locked {
		panic("must be called in locked state")
	}
	prevStatus, prevExpanded := n.Status, n.Expanded
	var s Status
	var oe bool
	switch n.Type {
	case TypeRun:
		s, oe = n.calcRunStatus()
	case TypeSeq:
		s, oe = n.calcParSeqStatus()
	case TypePar:
		s, oe = n.calcParSeqStatus()
	default:
		panic("Node.UpdateStatus: unknown node type")
	}
	statusChanged = prevStatus != s
	n.Status = s
	if statusChanged {
		n.FileWait = nil // it has its lock files, or it does not wait for them anymore (e.g. it is skipped)
	}
	if n.Type == TypeRun && StatusActive(prevStatus) != StatusActive(s) {
		// a running node uses a process, also while it is starting
		if StatusActive(s) {
			n.IncProc(true)
		} else {
			n.DecProc(true)
		}
	}
	if statusChanged {
		// the exit of the process, unless it could not be started (that is logged already)
		if n.Type == TypeRun && StatusActive(prevStatus) && !StatusActive(s) && n.Client != nil &&
			n.StartError == "" {
			n.logExit(n.Client.LastState())
		}
		msg := StatusName(prevStatus) + " → " + StatusName(s)
		var why []string
		if oe && n.Type == TypeRun && n.TimedOut {
			why = append(why, "timed out after "+DurationText(n.Timeout))
		}
		if oe && s == StatusFailed && n.OnError.Status == StatusPaused {
			why = append(why, "on_error is paused, but nobody can decide: the tree runs unattended")
		}
		if len(why) > 0 {
			msg += " (" + strings.Join(why, "; ") + ")"
		}
		n.log().Log(context.Background(), statusLevel(s), msg, attrEvent, EventStatus, "from", StatusName(prevStatus),
			"to", StatusName(s))
		// The scheduler does not visit the sub-nodes of a finished node (see findRunnableHold), so the node that
		// finishes its parent would keep the message of its run.
		if StatusFinished(s) {
			n.SchedulerMessage = "finished"
		} else if StatusFinished(prevStatus) {
			n.SchedulerMessage = ""
		}
	}

	// After a manual node restart, we return to auto status updates. Manual success and failed are final decisions,
	// and waiting lasts until the node is started.
	if n.WantManualStatus && n.Status != StatusSuccess && n.Status != StatusFailed && n.Status != StatusWaiting {
		n.WantManualStatus = false
	}

	/*
		// e.g. when the process exits
		// if you leave "statusChanged &&" here then manually started nodes will always have WantManualStatus,
		// and their parents will never be completed.
		if n.WantManualStatus && n.Status == StatusRunning {
			n.WantManualStatus = false
		}
	*/

	// when the node transitions from not finished to finished, then it provides
	if !StatusFinished(prevStatus) && StatusFinished(s) && !StatusHasError(s) {
		n.registerProvided(true)
	}
	// when the node transitions from inactive to active or back, then it xlocks or xunlocks
	// (a node that is paused because it could not lock its lock files has no locks)
	newLocker := StatusHoldsLocks(s) && n.LockError == ""
	if !n.holdsLocks && newLocker {
		n.holdsLocks = true
		n.acquireLocks(true)
	}
	if n.holdsLocks && !newLocker {
		n.holdsLocks = false
		n.releaseLocks(true)
	}
	oldActive, newActive := StatusActive(prevStatus), StatusActive(s)
	if !oldActive && newActive {
		if n.ExpandOnActive && !n.Expanded {
			n.log().Debug("expanded")
			n.Expanded = true
			expandedChanged = true
			/*
				we do not need to traverse up, because the node is made active when pty/terminal says so,
				and it already calls updateStatusesUp()
			*/
		}
	}
	if !oldActive && newActive {
		// the elapsed time is the time of the last run (a re-run starts it again), like the timeout, and so is the
		// total time of the processes, so that their ratio (the speedup) is of the same run; the processes below a node
		// run only while it is active, so its total gets their whole time in that run
		n.Started = time.Now()
		n.elapsed = 0
		n.totalProcElapsed = 0
		n.totalProcCommitedTo = n.Started
		n.Finished = time.Time{}
	}
	if oldActive && !newActive {
		n.Finished = time.Now()
		n.elapsed = n.Finished.Sub(n.Started)
		if n.Type == TypeRun && !n.totalProcCommitedTo.IsZero() && !n.Finished.IsZero() {
			n.addTotalElapsed(n.Finished.Sub(n.totalProcCommitedTo))
			n.totalProcCommitedTo = n.Finished
		}
	}
	oldFinished, newFinished := StatusFinished(prevStatus), StatusFinished(s)
	if !oldFinished && newFinished {
		if n.CollapseOnFinished && n.Expanded && n.Parent != nil {
			n.log().Debug("collapsed")
			n.Expanded = false
			expandedChanged = true
		}
	}

	// If the new status is coming from OnError, then we process siblings
	if statusChanged && !StatusHasError(prevStatus) && oe && n.OnError.Siblings != OpNone && n.Parent != nil {
		n.performOnErrorSiblings(true)
	}

	// provided and blocked can also change here, but we dot not notify about those.
	if statusChanged || expandedChanged {
		if n.Tree.terminalHelper != nil {
			n.Tree.terminalHelper.OnNodeChanged(n, prevStatus, prevExpanded)
		}
	}

	return statusChanged, expandedChanged
}

// calcRunStatus calculates current status of a TypeRun node, and it tells if it comes from OnError
func (n *Node) calcRunStatus() (Status, bool) {
	if n.WantManualStatus {
		return n.ManualStatus, false
	}
	if n.starting {
		return StatusRunning, false
	}

	if n.Status == StatusSkipped || n.Status == StatusFrozen {
		return n.Status, false
	}

	// special case: there is no client, because the client could not be started
	// this results in failed status without a client "last state" being present
	if n.StartError != "" {
		return n.errorStatus()
	}
	c := n.Client
	if c == nil {
		return StatusWaiting, false
	}
	return n.procStatus(c.LastState())
}

// procStatus calculates the status of a started run node from the last state of its process, and it tells if it
// comes from OnError
func (n *Node) procStatus(ls runner.ProcState) (Status, bool) {
	if ls.Alive() {
		return StatusRunning, false
	}
	// a process that was stopped because of its timeout fails, also when it exits with a success code (e.g. Ctrl+C
	// interrupted a script that exits with 0 then)
	if n.ExitedSuccessfully(ls) && !n.TimedOut {
		return StatusSuccess, false
	}
	return n.errorStatus()
}

// errorStatus is the status of a run node that failed (or could not be started), and it tells if it comes from
// OnError
func (n *Node) errorStatus() (Status, bool) {
	// when the user manually restarts the Run node in Paused state, then it calls
	// updateStatus, and it calls calcRunStatus. But in that case, there is no error (because
	// restarting the node clears the error)...
	if n.Status == StatusPaused {
		// ...so here we already know that the node was not restarted, but the process was
		// finished with error, this is why it is paused, and it should remain so until it is
		// manually restarted
		return n.Status, false
	}
	return n.onErrorStatus(), true
}

// onErrorStatus is the status of the node when its process or a sub-node fails (see on_error). An unattended tree has
// nobody to decide what happens to a paused node, so it fails instead.
func (n *Node) onErrorStatus() Status {
	if n.OnError.Status == StatusPaused && n.Tree.unattended {
		return StatusFailed
	}
	return n.OnError.Status
}

// ExitedSuccessfully tells if the process exited normally (not by a signal), with one of the success exit codes.
// For a non-zero success exit code, the error message ("exit status N") is ignored.
func (n *Node) ExitedSuccessfully(ls runner.ProcState) bool {
	if !ls.Exited || !slices.Contains(n.SuccessExitCodes, ls.ExitCode) {
		return false
	}
	return ls.ExitCode != 0 || ls.Error == ""
}

// calcParStatus calculates current status of a TypePar or TypeSeq node, and it tells if it is coming from OnError
func (n *Node) calcParSeqStatus() (Status, bool) {
	/* ???
	if n.Status == StatusPaused {
		panic("internal error in Node.calcParSeqStatus: par and seq nodes cannot be paused, yet it is?")
	}
	*/
	// Set by fail/success on a paused node, it lasts until an operation is performed on this node or below it.
	if n.WantManualStatus {
		return n.ManualStatus, false
	}

	if n.held != StatusWaiting {
		return n.held, false
	}
	// it could not lock its lock files (lock_timeout), until it is reset
	if n.LockError != "" {
		return n.onErrorStatus(), true
	}

	hasActive, hasError, hasNotFinished, hasNotFrozen := false, false, false, false
	for _, c := range n.Nodes {
		if StatusActive(c.Status) {
			hasActive = true
		}
		if StatusHasError(c.Status) {
			hasError = true
		}
		if !StatusFinished(c.Status) {
			hasNotFinished = true
			if c.Status != StatusFrozen {
				hasNotFrozen = true
			}
		}
	}
	// A seq node stops at a failed sub-node: it gets its on_error status right away, so the scheduler does not start
	// the next sub-node. (A sub-node that is allowed to fail should have "on_error: success".)
	if n.Type == TypeSeq && hasError && !hasActive {
		return n.onErrorStatus(), true
	}
	// If the par node is already running, then it will stay that way until all sub-nodes are finished.
	// This ensures that the par node holds its acquired locks until its sub-nodes are all finished.
	if n.Status == StatusRunning {
		if hasNotFinished {
			return StatusRunning, false
		}
	}
	if hasActive {
		return StatusRunning, false
	}
	if hasError {
		return n.onErrorStatus(), true
	}
	if hasNotFinished {
		// a node that is not started yet, and whose unfinished sub-nodes are all frozen (e.g. by the on_error freeze
		// of a sibling): nothing below it is started until they are thawed
		if !hasNotFrozen {
			return StatusFrozen, false
		}
		return StatusWaiting, false
	}
	return StatusSuccess, false
}

// commit elapsed time to the total, called periodically by the scheduler
func (n *Node) commitTotalElapsed(locked bool) {
	if !locked {
		panic("must be called in locked state")
	}
	if n.Type != TypeRun || !StatusActive(n.Status) || n.Started.IsZero() {
		return
	}
	now := time.Now()
	elapsed := now.Sub(n.totalProcCommitedTo)
	n.addTotalElapsed(elapsed)
	n.totalProcCommitedTo = now
}

// FailedRunNodes returns the number of failed run nodes below the node. It is displayed for unfinished seq/par
// nodes, because they only get their final status later (e.g. a par node keeps running its other sub-nodes).
func (n *Node) FailedRunNodes(locked bool) int {
	if !locked {
		panic("must be called in locked state")
	}
	count := 0
	for _, c := range n.Nodes {
		if c.Type == TypeRun && StatusHasError(c.Status) {
			count++
		}
		count += c.FailedRunNodes(locked)
	}
	return count
}
